// Package auth decides who may use legarr: one account with a password, its
// sessions and an API key for scripts (ADR 0009).
package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// iterations is the cost of new password hashes (ADR 0009). Lowered in tests.
var iterations = 600_000

const (
	hashScheme = "pbkdf2-sha256"
	saltSize   = 16
)

var errDamagedHash = errors.New("damaged password hash")

// hashPassword returns $pbkdf2-sha256$i=<iterations>$<salt>$<hash>.
func hashPassword(password string) (string, error) {
	salt := make([]byte, saltSize)
	_, _ = rand.Read(salt) // never fails
	key, err := pbkdf2.Key(sha256.New, password, salt, iterations, sha256.Size)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$%s$i=%d$%s$%s", hashScheme, iterations, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// checkPassword reports whether password is the one behind hash, with the
// cost recorded in it.
func checkPassword(hash, password string) (bool, error) {
	parts := strings.Split(hash, "$")
	if len(parts) != 5 || parts[0] != "" || parts[1] != hashScheme {
		return false, errDamagedHash
	}
	n, err := strconv.Atoi(strings.TrimPrefix(parts[2], "i="))
	if err != nil || n < 1 {
		return false, errDamagedHash
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil {
		return false, errDamagedHash
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(want) != sha256.Size {
		return false, errDamagedHash
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, n, sha256.Size)
	if err != nil {
		return false, fmt.Errorf("check password: %w", err)
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}
