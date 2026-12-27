// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: identity/password
// +----------------------------------------------------------------------
package identity

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
)

const (
	passwordHashAlgorithm     = "pbkdf2-sha256" // #nosec G101 -- algorithm identifier, not a credential
	defaultPasswordIterations = 600_000
	maxPasswordIterations     = 10_000_000
	passwordSaltLength        = 16
	passwordKeyLength         = 32
)

// HashPassword derives an encoded password hash using PBKDF2-HMAC-SHA256 and a
// random salt. The encoded form is:
//
//	pbkdf2-sha256$<iterations>$<base64(salt)>$<base64(key)>
//
// The algorithm prefix allows a future migration (for example to Argon2id)
// without invalidating existing records. Empty passwords are rejected.
func HashPassword(password string) (string, error) {
	return hashPassword(password, defaultPasswordIterations)
}

func hashPassword(password string, iterations int) (string, error) {
	if password == "" {
		return "", fmt.Errorf("%w: password must not be empty", ErrInvalidInput)
	}
	if iterations <= 0 || iterations > maxPasswordIterations {
		return "", fmt.Errorf("%w: password iteration count out of range", ErrInvalidInput)
	}

	salt := make([]byte, passwordSaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("identity: generate password salt: %w", err)
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, iterations, passwordKeyLength)
	if err != nil {
		return "", fmt.Errorf("identity: derive password hash: %w", err)
	}
	return fmt.Sprintf(
		"%s$%d$%s$%s",
		passwordHashAlgorithm,
		iterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}

// VerifyPassword reports whether password matches encodedHash. It uses a
// constant-time comparison of the derived key. A malformed or unsupported hash
// returns an error wrapping ErrInvalidInput; an empty password never matches.
func VerifyPassword(encodedHash, password string) (bool, error) {
	if password == "" {
		return false, nil
	}
	iterations, salt, key, err := parsePasswordHash(encodedHash)
	if err != nil {
		return false, err
	}
	actual, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(key))
	if err != nil {
		return false, fmt.Errorf("identity: derive password hash: %w", err)
	}
	return subtle.ConstantTimeCompare(actual, key) == 1, nil
}

func parsePasswordHash(encoded string) (iterations int, salt, key []byte, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 {
		return 0, nil, nil, fmt.Errorf("%w: invalid password hash format", ErrInvalidInput)
	}
	if parts[0] != passwordHashAlgorithm {
		return 0, nil, nil, fmt.Errorf("%w: unsupported password hash algorithm", ErrInvalidInput)
	}
	iterations, err = strconv.Atoi(parts[1])
	if err != nil || iterations <= 0 || iterations > maxPasswordIterations {
		return 0, nil, nil, fmt.Errorf("%w: invalid password hash iterations", ErrInvalidInput)
	}
	salt, err = base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(salt) != passwordSaltLength {
		return 0, nil, nil, fmt.Errorf("%w: invalid password hash salt", ErrInvalidInput)
	}
	key, err = base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(key) != passwordKeyLength {
		return 0, nil, nil, fmt.Errorf("%w: invalid password hash key", ErrInvalidInput)
	}
	return iterations, salt, key, nil
}
