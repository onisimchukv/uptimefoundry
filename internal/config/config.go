// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config represents the complete UptimeFoundry operational configuration.
type Config struct {
	Server    ServerConfig    `yaml:"server"`
	Database  DatabaseConfig  `yaml:"database"`
	Discovery DiscoveryConfig `yaml:"discovery"`
	EBPF      EBPFConfig      `yaml:"ebpf"`
	Telemetry TelemetryConfig `yaml:"telemetry"`
	RAG       RAGConfig       `yaml:"rag"`
	MCP       MCPConfig       `yaml:"mcp"`
	AI        AIConfig        `yaml:"ai"`
	Security  SecurityConfig  `yaml:"security"`
	WebSocket WebSocketConfig `yaml:"websocket"`
}

type ServerConfig struct {
	ListenAddress string    `yaml:"listen_address"`
	TLS           TLSConfig `yaml:"tls"`
}

type TLSConfig struct {
	Enabled  bool   `yaml:"enabled"`
	CertFile string `yaml:"cert_file"`
	KeyFile  string `yaml:"key_file"`
}

type DatabaseConfig struct {
	DSN                 string           `yaml:"dsn"`
	DSNSecretRef        string           `yaml:"dsn_secret_ref"`
	MaxOpenConnections  int              `yaml:"max_open_connections"`
	MaxIdleConnections  int              `yaml:"max_idle_connections"`
	ConnMaxLifetime     time.Duration    `yaml:"conn_max_lifetime"`
	Extensions          ExtensionsConfig `yaml:"extensions"`
}

type ExtensionsConfig struct {
	AGE    AGEExtensionConfig    `yaml:"age"`
	Vector VectorExtensionConfig `yaml:"vector"`
}

type AGEExtensionConfig struct {
	Enabled   bool   `yaml:"enabled"`
	GraphName string `yaml:"graph_name"`
}

type VectorExtensionConfig struct {
	Enabled            bool `yaml:"enabled"`
	EmbeddingDimension int  `yaml:"embedding_dimension"`
}

type DiscoveryConfig struct {
	Interval time.Duration           `yaml:"interval"`
	Adapters DiscoveryAdaptersConfig `yaml:"adapters"`
}

type DiscoveryAdaptersConfig struct {
	Host        AdapterSwitch      `yaml:"host"`
	Kubernetes  K8sAdapter         `yaml:"kubernetes"`
	DockerSwarm DockerSwarmAdapter `yaml:"docker_swarm"`
}

type DockerSwarmAdapter struct {
	Enabled    bool   `yaml:"enabled"`
	Host       string `yaml:"host"`
	APIVersion string `yaml:"api_version"`
}

type AdapterSwitch struct {
	Enabled bool `yaml:"enabled"`
}

type K8sAdapter struct {
	Enabled    bool `yaml:"enabled"`
	InCluster  bool `yaml:"in_cluster"`
	Kubeconfig string `yaml:"kubeconfig"`
}

type EBPFConfig struct {
	Enabled             bool   `yaml:"enabled"`
	ExportMetrics       bool   `yaml:"export_metrics"`
	OTLPMetricsEndpoint string `yaml:"otlp_metrics_endpoint"`
	MonitorTLS          bool   `yaml:"monitor_tls"`
	CaptureSQL          bool   `yaml:"capture_sql"`
	RingBufferPages     int    `yaml:"ring_buffer_pages"`
}

type TelemetryConfig struct {
	Metrics MetricsTelemetryConfig `yaml:"metrics"`
	Logs    LogsTelemetryConfig    `yaml:"logs"`
	Traces  TracesTelemetryConfig  `yaml:"traces"`
}

type MetricsTelemetryConfig struct {
	Provider        string          `yaml:"provider"` // "victoriametrics" or "prometheus"
	VictoriaMetrics VMConfig        `yaml:"victoriametrics"`
	Prometheus      PrometheusConfig `yaml:"prometheus"`
}

type VMConfig struct {
	QueryEndpoint string        `yaml:"query_endpoint"`
	QueryTimeout  time.Duration `yaml:"query_timeout"`
	MaxSeries     int           `yaml:"max_series"`
}

type PrometheusConfig struct {
	QueryEndpoint string        `yaml:"query_endpoint"`
	QueryTimeout  time.Duration `yaml:"query_timeout"`
}

type LogsTelemetryConfig struct {
	Provider string     `yaml:"provider"` // "loki"
	Loki     LokiConfig `yaml:"loki"`
}

type LokiConfig struct {
	QueryEndpoint string        `yaml:"query_endpoint"`
	QueryTimeout  time.Duration `yaml:"query_timeout"`
}

type TracesTelemetryConfig struct {
	Provider string     `yaml:"provider"` // "otel"
	OTel     OTelConfig `yaml:"otel"`
}

type OTelConfig struct {
	Endpoint string `yaml:"endpoint"`
}

type RAGConfig struct {
	Enabled             bool              `yaml:"enabled"`
	EmbeddingProvider   string            `yaml:"embedding_provider"` // "local_tei", "ollama", "openai"
	EmbeddingEndpoint   string            `yaml:"embedding_endpoint"`
	TopK                int               `yaml:"top_k"`
	SimilarityThreshold float64           `yaml:"similarity_threshold"`
	Sources             []RAGSourceConfig `yaml:"sources"`
}

type RAGSourceConfig struct {
	Path string `yaml:"path"`
	Type string `yaml:"type"` // "runbook", "postmortem"
}

type MCPConfig struct {
	Server MCPServerConfig `yaml:"server"`
	Client MCPClientConfig `yaml:"client"`
}

type MCPServerConfig struct {
	Enabled    bool               `yaml:"enabled"`
	Transports MCPTransportConfig `yaml:"transports"`
}

type MCPTransportConfig struct {
	Stdio bool           `yaml:"stdio"`
	SSE   MCPSSEConfig   `yaml:"sse"`
}

type MCPSSEConfig struct {
	Enabled            bool   `yaml:"enabled"`
	Port               int    `yaml:"port"`
	AuthTokenSecretRef string `yaml:"auth_token_secret_ref"`
}

type MCPClientConfig struct {
	Enabled bool              `yaml:"enabled"`
	Servers []MCPServerTarget `yaml:"servers"`
}

type MCPServerTarget struct {
	Name    string            `yaml:"name"`
	Command string            `yaml:"command"`
	Args    []string          `yaml:"args"`
	Env     map[string]string `yaml:"env"`
}

type AIConfig struct {
	Enabled           bool          `yaml:"enabled"`
	Provider          string        `yaml:"provider"`
	Endpoint          string        `yaml:"endpoint"`
	Model             string        `yaml:"model"`
	RequestTimeout    time.Duration `yaml:"request_timeout"`
	MaxContextTokens  int           `yaml:"max_context_tokens"`
}

type SecurityConfig struct {
	AuthToken   string                    `yaml:"auth_token"`
	JWT         JWTConfig                 `yaml:"jwt"`
	Remediation RemediationSecurityConfig `yaml:"remediation"`
}

// JWTConfig configures persistent RS256 signing keys and token lifetimes.
type JWTConfig struct {
	PrivateKeyPath  string        `yaml:"private_key_path"`
	AccessTokenTTL  time.Duration `yaml:"access_token_ttl"`
	RefreshTokenTTL time.Duration `yaml:"refresh_token_ttl"`
}

type RemediationSecurityConfig struct {
	Enabled                  bool   `yaml:"enabled"`
	RequireTwoPersonApproval bool   `yaml:"require_two_person_approval"`
	SecretKey                string `yaml:"secret_key"`
}

// DefaultConfig returns safe operational defaults.
func DefaultConfig() *Config {
	return &Config{
		Server: ServerConfig{
			ListenAddress: "127.0.0.1:8080",
			TLS: TLSConfig{
				Enabled: false,
			},
		},
		Database: DatabaseConfig{
			DSN:                "",
			MaxOpenConnections: 25,
			MaxIdleConnections: 5,
			ConnMaxLifetime:    15 * time.Minute,
			Extensions: ExtensionsConfig{
				AGE: AGEExtensionConfig{
					Enabled:   true,
					GraphName: "opsfoundry_graph",
				},
				Vector: VectorExtensionConfig{
					Enabled:            true,
					EmbeddingDimension: 768,
				},
			},
		},
		Discovery: DiscoveryConfig{
			Interval: 5 * time.Minute,
			Adapters: DiscoveryAdaptersConfig{
				Host: AdapterSwitch{Enabled: true},
				Kubernetes: K8sAdapter{
					Enabled:   true,
					InCluster: false,
				},
				DockerSwarm: DockerSwarmAdapter{Enabled: false, Host: "unix:///var/run/docker.sock", APIVersion: "v1.43"},
			},
		},
		EBPF: EBPFConfig{
			Enabled:             false, // Off by default on non-Linux, enabled via agent
			ExportMetrics:       true,
			OTLPMetricsEndpoint: "http://127.0.0.1:8428/opentelemetry/v1/metrics",
			MonitorTLS:          true,
			CaptureSQL:          true,
			RingBufferPages:     64,
		},
		Telemetry: TelemetryConfig{
			Metrics: MetricsTelemetryConfig{
				Provider: "victoriametrics",
				VictoriaMetrics: VMConfig{
					QueryEndpoint: "http://localhost:8428",
					QueryTimeout:  15 * time.Second,
					MaxSeries:     2000,
				},
			},
			Logs: LogsTelemetryConfig{
				Provider: "loki",
				Loki: LokiConfig{
					QueryEndpoint: "http://localhost:3100",
					QueryTimeout:  15 * time.Second,
				},
			},
			Traces: TracesTelemetryConfig{
				Provider: "none",
			},
		},
		RAG: RAGConfig{
			Enabled:             false,
			EmbeddingProvider:   "local_tei",
			EmbeddingEndpoint:   "http://localhost:8081/embed",
			TopK:                4,
			SimilarityThreshold: 0.72,
		},
		MCP: MCPConfig{
			Server: MCPServerConfig{
				Enabled: true,
				Transports: MCPTransportConfig{
					Stdio: false,
					SSE: MCPSSEConfig{
						Enabled: true,
						Port:    8082,
					},
				},
			},
			Client: MCPClientConfig{
				Enabled: false,
			},
		},
		AI: AIConfig{
			Enabled:          false,
			Provider:         "local_openai_compatible",
			Endpoint:         "http://localhost:11434/v1",
			Model:            "qwen2.5-coder:14b",
			RequestTimeout:   60 * time.Second,
			MaxContextTokens: 16384,
		},
		Security: SecurityConfig{
			JWT: JWTConfig{
				AccessTokenTTL:  15 * time.Minute,
				RefreshTokenTTL: 7 * 24 * time.Hour,
			},
			Remediation: RemediationSecurityConfig{
				Enabled:                  false,
				RequireTwoPersonApproval: true,
			},
		},
		WebSocket: WebSocketConfig{
			Enabled:   false,
			Port:      8083,
			Heartbeat: 30,
			AllowedOrigins: []string{
				"http://localhost:8080",
				"https://localhost:8080",
				"http://127.0.0.1:8080",
				"https://127.0.0.1:8080",
				"http://localhost:3000",
				"http://127.0.0.1:3000",
			},
		},
	}
}

// Load reads a YAML configuration file from disk and applies defaults for unset values.
func Load(path string) (*Config, error) {
	cfg := DefaultConfig()

	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("read config file: %w", err)
		}
		if err == nil {
			if err := yaml.Unmarshal(data, cfg); err != nil {
				return nil, fmt.Errorf("unmarshal config yaml: %w", err)
			}
		}
	}

	// These overrides let containers receive secrets and bind addresses from
	// their runtime environment without baking either into the image.
	if value, ok := os.LookupEnv("UPTIMEFOUNDRY_SERVER_LISTEN_ADDRESS"); ok {
		cfg.Server.ListenAddress = value
	}
	if value, ok := os.LookupEnv("UPTIMEFOUNDRY_DATABASE_DSN"); ok {
		cfg.Database.DSN = value
	}
	if value, ok := os.LookupEnv("UPTIMEFOUNDRY_METRICS_VICTORIAMETRICS_ENDPOINT"); ok {
		cfg.Telemetry.Metrics.VictoriaMetrics.QueryEndpoint = value
	}
	if value, ok := os.LookupEnv("UPTIMEFOUNDRY_LOGS_LOKI_ENDPOINT"); ok {
		cfg.Telemetry.Logs.Loki.QueryEndpoint = value
	}
	if value, ok := os.LookupEnv("UPTIMEFOUNDRY_AUTH_TOKEN"); ok {
		cfg.Security.AuthToken = value
	}
	if value, ok := os.LookupEnv("UPTIMEFOUNDRY_JWT_PRIVATE_KEY_PATH"); ok {
		cfg.Security.JWT.PrivateKeyPath = value
	}
	if value, ok := os.LookupEnv("UPTIMEFOUNDRY_WS_ALLOWED_ORIGINS"); ok {
		var origins []string
		for _, o := range strings.Split(value, ",") {
			if trimmed := strings.TrimSpace(o); trimmed != "" {
				origins = append(origins, trimmed)
			}
		}
		cfg.WebSocket.AllowedOrigins = origins
	}
	if value, ok := os.LookupEnv("UPTIMEFOUNDRY_REMEDIATION_SECRET_KEY"); ok {
		cfg.Security.Remediation.SecretKey = value
	}
	if value, ok := os.LookupEnv("UPTIMEFOUNDRY_DOCKER_HOST"); ok {
		cfg.Discovery.Adapters.DockerSwarm.Host = value
	} else if value, ok := os.LookupEnv("DOCKER_HOST"); ok {
		cfg.Discovery.Adapters.DockerSwarm.Host = value
	}

	return cfg, nil
}

// WebSocketConfig configures the WebSocket server
type WebSocketConfig struct {
	Enabled        bool     `yaml:"enabled"`
	Port           int      `yaml:"port"`
	Heartbeat      int      `yaml:"heartbeat"` // seconds
	AllowedOrigins []string `yaml:"allowed_origins"`
}


