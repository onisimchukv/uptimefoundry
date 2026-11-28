// SPDX-License-Identifier: MIT

package postgres

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// hashPassword hashes a plain-text password using bcrypt.
func hashPassword(password string) string {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		panic("failed to hash password: " + err.Error())
	}
	return string(bytes)
}

// verifyPassword compares a plain-text password with a bcrypt hash.
func verifyPassword(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

// generateRandomString generates a cryptographically secure random string.
func generateRandomString(length int) (string, error) {
	bytes := make([]byte, length)
	_, err := rand.Read(bytes)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

// generateUserID generates a unique user ID.
func generateUserID() (string, error) {
	return generateRandomString(24)
}

// generateToken generates a secure token.
func generateToken() (string, error) {
	return generateRandomString(64)
}
