// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
)

// EnrollmentToken defines a scoped, single-use or rate-limited bootstrap credential.
type EnrollmentToken struct {
	Token         string
	EnvironmentID string
	MaxUses       int
	UsedCount     int
	ExpiresAt     time.Time
}

// CA manages agent certificate issuance and enrollment verification.
type CA struct {
	cert        *x509.Certificate
	key         *ecdsa.PrivateKey
	certPEM     []byte
	store       CAStore
	tokens      map[string]*EnrollmentToken
	enrolled    map[string]string // agent_id -> host_fingerprint (clone detection)
	activeCerts map[string]string // serial -> agent_id
	revoked     map[string]time.Time
	mu          sync.Mutex
}

// SetStore attaches a persistent CAStore (PostgreSQL) for tokens, enrolled fingerprints, certs, and revocations.
func (ca *CA) SetStore(store CAStore) {
	ca.mu.Lock()
	defer ca.mu.Unlock()
	ca.store = store
}

// LoadOrCreateCA loads a persistent ECDSA Root CA from certPath/keyPath, or generates and saves a new pair.
func LoadOrCreateCA(certPath, keyPath string) (*CA, error) {
	if certPath == "" || keyPath == "" {
		return NewCA()
	}

	certPEM, certErr := os.ReadFile(certPath) //nolint:gosec // G304: CA paths are operator-configured control-plane files
	keyPEM, keyErr := os.ReadFile(keyPath)    //nolint:gosec // G304: CA paths are operator-configured control-plane files
	if certErr == nil && keyErr == nil {
		certBlock, _ := pem.Decode(certPEM)
		if certBlock == nil || certBlock.Type != "CERTIFICATE" {
			return nil, fmt.Errorf("invalid CA certificate PEM in %s", certPath)
		}
		cert, err := x509.ParseCertificate(certBlock.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse CA certificate: %w", err)
		}
		keyBlock, _ := pem.Decode(keyPEM)
		if keyBlock == nil {
			return nil, fmt.Errorf("invalid CA private key PEM in %s", keyPath)
		}
		key, err := x509.ParseECPrivateKey(keyBlock.Bytes)
		if err != nil {
			parsed, pkcs8Err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
			if pkcs8Err != nil {
				return nil, fmt.Errorf("parse CA private key: %w", err)
			}
			var ok bool
			key, ok = parsed.(*ecdsa.PrivateKey)
			if !ok {
				return nil, errors.New("CA private key must be ECDSA")
			}
		}
		return &CA{
			cert:        cert,
			key:         key,
			certPEM:     certPEM,
			tokens:      make(map[string]*EnrollmentToken),
			enrolled:    make(map[string]string),
			activeCerts: make(map[string]string),
			revoked:     make(map[string]time.Time),
		}, nil
	}

	ca, err := NewCA()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(certPath), 0700); err != nil {
		return nil, fmt.Errorf("create CA cert dir: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0700); err != nil {
		return nil, fmt.Errorf("create CA key dir: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(ca.key)
	if err != nil {
		return nil, fmt.Errorf("marshal CA key: %w", err)
	}
	keyOut := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if err := os.WriteFile(certPath, ca.certPEM, 0600); err != nil {
		return nil, fmt.Errorf("write CA cert: %w", err)
	}
	if err := os.WriteFile(keyPath, keyOut, 0600); err != nil {
		return nil, fmt.Errorf("write CA key: %w", err)
	}
	return ca, nil
}

// NewCA creates or initializes a control-plane Certificate Authority.
func NewCA() (*CA, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ca key: %w", err)
	}

	serialNumber, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}

	template := x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			CommonName:   "UptimeFoundry Control Plane Root CA",
			Organization: []string{"UptimeFoundry"},
		},
		NotBefore:             time.Now().Add(-10 * time.Minute),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour), // 10 years
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("create ca cert: %w", err)
	}

	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}

	certPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "CERTIFICATE",
		Bytes: der,
	})

	return &CA{
		cert:        cert,
		key:         key,
		certPEM:     certPEM,
		tokens:      make(map[string]*EnrollmentToken),
		enrolled:    make(map[string]string),
		activeCerts: make(map[string]string),
		revoked:     make(map[string]time.Time),
	}, nil
}

// CreateBootstrapToken generates a scoped token for host agent enrollment.
func (ca *CA) CreateBootstrapToken(envID string, maxUses int, duration time.Duration) string {
	token, _ := ca.CreateBootstrapTokenContext(context.Background(), envID, maxUses, duration)
	return token
}

// CreateBootstrapTokenContext generates and persists a scoped bootstrap token.
func (ca *CA) CreateBootstrapTokenContext(ctx context.Context, envID string, maxUses int, duration time.Duration) (string, error) {
	ca.mu.Lock()
	defer ca.mu.Unlock()

	randBytes := make([]byte, 24)
	if _, err := rand.Read(randBytes); err != nil {
		return "", fmt.Errorf("generate bootstrap token: %w", err)
	}
	token := hex.EncodeToString(randBytes)
	expiresAt := time.Now().UTC().Add(duration)

	if ca.store != nil {
		if err := ca.store.SaveToken(ctx, HashEnrollmentToken(token), envID, maxUses, expiresAt); err != nil {
			return "", err
		}
		return token, nil
	}

	ca.tokens[token] = &EnrollmentToken{
		Token:         token,
		EnvironmentID: envID,
		MaxUses:       maxUses,
		UsedCount:     0,
		ExpiresAt:     expiresAt,
	}

	return token, nil
}

// Enroll validates an enrollment token and signs a short-lived client certificate for the agent.
func (ca *CA) Enroll(token, hostFingerprint string, csrPEM []byte) (string, []byte, time.Time, error) {
	return ca.EnrollContext(context.Background(), token, hostFingerprint, csrPEM)
}

// EnrollContext validates an enrollment token (persisted when a CAStore is attached) and signs a client cert.
func (ca *CA) EnrollContext(ctx context.Context, token, hostFingerprint string, csrPEM []byte) (string, []byte, time.Time, error) {
	ca.mu.Lock()
	defer ca.mu.Unlock()

	var envID string
	if ca.store != nil {
		var err error
		envID, err = ca.store.ConsumeToken(ctx, HashEnrollmentToken(token), time.Now().UTC())
		if err != nil {
			return "", nil, time.Time{}, err
		}
	} else {
		// 1. Validate Token (in-memory fallback)
		tok, ok := ca.tokens[token]
		if !ok {
			return "", nil, time.Time{}, errors.New("invalid enrollment token")
		}
		if time.Now().After(tok.ExpiresAt) {
			return "", nil, time.Time{}, errors.New("enrollment token expired")
		}
		if tok.MaxUses > 0 && tok.UsedCount >= tok.MaxUses {
			return "", nil, time.Time{}, errors.New("enrollment token usage exceeded")
		}
		tok.UsedCount++
		envID = tok.EnvironmentID
	}

	// 2. Generate Agent ID (UUIDv7)
	agentID, err := uuid.NewV7()
	if err != nil {
		agentID = uuid.New()
	}
	agentIDStr := agentID.String()

	// 3. Register Fingerprint (Clone Detection). Enrollment without a host
	// fingerprint is rejected: later certificate renewal relies on the stored
	// fingerprint to prove the renewing host is the original one.
	if hostFingerprint == "" {
		return "", nil, time.Time{}, errors.New("host fingerprint required for enrollment")
	}
	ca.enrolled[agentIDStr] = hostFingerprint
	if ca.store != nil {
		if err := ca.store.RegisterEnrolledAgent(ctx, agentIDStr, hostFingerprint, envID); err != nil {
			return "", nil, time.Time{}, fmt.Errorf("persist enrolled agent: %w", err)
		}
	}

	// 4. Sign CSR (90-day validity per Spec §4.3)
	certPEM, serial, expiresAt, err := ca.signCSR(csrPEM, agentIDStr, 90*24*time.Hour)
	if err != nil {
		return "", nil, time.Time{}, fmt.Errorf("sign agent csr: %w", err)
	}
	if ca.store != nil {
		if err := ca.store.RecordCertificate(ctx, serial, agentIDStr, expiresAt); err != nil {
			return "", nil, time.Time{}, fmt.Errorf("persist issued certificate: %w", err)
		}
	}

	return agentIDStr, certPEM, expiresAt, nil
}

// RenewCertificate signs a renewed certificate over an authenticated mTLS session.
func (ca *CA) RenewCertificate(agentID, hostFingerprint string, csrPEM []byte) ([]byte, time.Time, error) {
	return ca.RenewCertificateContext(context.Background(), agentID, hostFingerprint, csrPEM)
}

// ErrUnenrolledAgent is returned when a message references an agent that has
// never completed bootstrap enrollment with a valid enrollment token.
var ErrUnenrolledAgent = errors.New("agent is not enrolled")

// IsEnrolled reports whether the given agent ID completed bootstrap enrollment.
// It checks the persistent store when attached and falls back to the in-memory
// enrollment registry.
func (ca *CA) IsEnrolled(ctx context.Context, agentID string) (bool, error) {
	if agentID == "" {
		return false, nil
	}
	ca.mu.Lock()
	defer ca.mu.Unlock()
	if ca.store != nil {
		_, found, err := ca.store.GetAgentFingerprint(ctx, agentID)
		if err != nil {
			return false, fmt.Errorf("lookup enrolled agent: %w", err)
		}
		return found, nil
	}
	_, ok := ca.enrolled[agentID]
	return ok, nil
}

// EnrolledFingerprint returns the host fingerprint recorded at enrollment for
// the given agent, or an empty string when the agent is unknown.
func (ca *CA) EnrolledFingerprint(ctx context.Context, agentID string) (string, error) {
	ca.mu.Lock()
	defer ca.mu.Unlock()
	if ca.store != nil {
		fp, _, err := ca.store.GetAgentFingerprint(ctx, agentID)
		if err != nil {
			return "", fmt.Errorf("lookup enrolled agent: %w", err)
		}
		return fp, nil
	}
	return ca.enrolled[agentID], nil
}

// RenewCertificateContext signs a renewed certificate while checking persisted clone-detection state.
func (ca *CA) RenewCertificateContext(ctx context.Context, agentID, hostFingerprint string, csrPEM []byte) ([]byte, time.Time, error) {
	ca.mu.Lock()
	defer ca.mu.Unlock()

	// Fail closed: renewal is only allowed for enrolled agents presenting their
	// original host fingerprint. An empty fingerprint or an unknown agent must
	// never receive a certificate, otherwise any unauthenticated caller could
	// mint a client cert for an arbitrary agent ID.
	if agentID == "" {
		return nil, time.Time{}, errors.New("agent id required for certificate renewal")
	}
	if hostFingerprint == "" {
		return nil, time.Time{}, fmt.Errorf("host fingerprint required for certificate renewal of agent %s", agentID)
	}
	if ca.store != nil {
		existingFP, found, err := ca.store.GetAgentFingerprint(ctx, agentID)
		if err != nil {
			return nil, time.Time{}, fmt.Errorf("lookup agent fingerprint: %w", err)
		}
		if !found {
			return nil, time.Time{}, fmt.Errorf("%w: %s", ErrUnenrolledAgent, agentID)
		}
		if existingFP != hostFingerprint {
			return nil, time.Time{}, fmt.Errorf("clone detected: fingerprint mismatch for agent %s", agentID)
		}
	} else {
		existingFP, ok := ca.enrolled[agentID]
		if !ok {
			return nil, time.Time{}, fmt.Errorf("%w: %s", ErrUnenrolledAgent, agentID)
		}
		if existingFP != hostFingerprint {
			return nil, time.Time{}, fmt.Errorf("clone detected: fingerprint mismatch for agent %s", agentID)
		}
	}

	certPEM, serial, expiresAt, err := ca.signCSR(csrPEM, agentID, 90*24*time.Hour)
	if err != nil {
		return nil, time.Time{}, err
	}
	if ca.store != nil {
		if err := ca.store.RecordCertificate(ctx, serial, agentID, expiresAt); err != nil {
			return nil, time.Time{}, fmt.Errorf("persist renewed certificate: %w", err)
		}
	}
	return certPEM, expiresAt, nil
}

// RevokeCertificate revokes a certificate serial number in memory and persistent storage.
func (ca *CA) RevokeCertificate(ctx context.Context, serial string) error {
	ca.mu.Lock()
	defer ca.mu.Unlock()
	now := time.Now().UTC()
	ca.revoked[serial] = now
	if ca.store != nil {
		return ca.store.RevokeCertificate(ctx, serial, now)
	}
	return nil
}

// IsCertificateRevoked reports whether the given certificate serial has been revoked.
func (ca *CA) IsCertificateRevoked(ctx context.Context, serial string) (bool, error) {
	ca.mu.Lock()
	defer ca.mu.Unlock()
	if ca.store != nil {
		return ca.store.IsCertificateRevoked(ctx, serial)
	}
	_, ok := ca.revoked[serial]
	return ok, nil
}

func (ca *CA) signCSR(csrPEM []byte, agentID string, validity time.Duration) ([]byte, string, time.Time, error) {
	block, _ := pem.Decode(csrPEM)
	if block == nil || block.Type != "CERTIFICATE REQUEST" {
		return nil, "", time.Time{}, errors.New("invalid pem csr")
	}

	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return nil, "", time.Time{}, fmt.Errorf("parse csr: %w", err)
	}

	if err := csr.CheckSignature(); err != nil {
		return nil, "", time.Time{}, fmt.Errorf("invalid csr signature: %w", err)
	}

	serialNumber, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, "", time.Time{}, err
	}

	now := time.Now()
	expiresAt := now.Add(validity)

	template := x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			CommonName:   agentID, // Section 4.2: agent_id only in subject
			Organization: []string{"UptimeFoundry Agent"},
		},
		NotBefore:   now.Add(-5 * time.Minute),
		NotAfter:    expiresAt,
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}

	certDER, err := x509.CreateCertificate(rand.Reader, &template, ca.cert, csr.PublicKey, ca.key)
	if err != nil {
		return nil, "", time.Time{}, fmt.Errorf("create client cert: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "CERTIFICATE",
		Bytes: certDER,
	})

	serialStr := serialNumber.String()
	ca.activeCerts[serialStr] = agentID

	return certPEM, serialStr, expiresAt, nil
}

// CACertificatePEM returns the Root CA certificate for client validation.
func (ca *CA) CACertificatePEM() []byte {
	return ca.certPEM
}
