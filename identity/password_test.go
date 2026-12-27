// +----------------------------------------------------------------------
// | darkerjoe [ TheNightGaveMeBlackEyes,ButIUseThemToSearchForLight ]
// +----------------------------------------------------------------------
// | Copyright (c) 2026 darkerjoe
// +----------------------------------------------------------------------
// | Licensed ( MIT )
// +----------------------------------------------------------------------
// | Author: darkerjoe <xujoehall@gmail.com> | <gzxuchao@163.com>
// +----------------------------------------------------------------------
// | Description: identity/password_test
// +----------------------------------------------------------------------
package identity

import (
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"testing"
)

func TestDummyPasswordHashIsWellFormed(t *testing.T) {
	iterations, salt, key, err := parsePasswordHash(dummyPasswordHash)
	if err != nil {
		t.Fatalf("dummyPasswordHash: %v", err)
	}
	if iterations != defaultPasswordIterations {
		t.Fatalf("dummy iterations = %d, want %d", iterations, defaultPasswordIterations)
	}
	if len(salt) != passwordSaltLength || len(key) != passwordKeyLength {
		t.Fatalf("dummy salt/key lengths = %d/%d", len(salt), len(key))
	}
}

func TestHashPasswordDefaultFormatAndVerify(t *testing.T) {
	const password = "correct horse battery staple"
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !strings.HasPrefix(hash, "pbkdf2-sha256$600000$") {
		t.Fatalf("hash does not use the default parameters: %q", hash)
	}
	parts := strings.Split(hash, "$")
	if len(parts) != 4 {
		t.Fatalf("hash has %d parts, want 4", len(parts))
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(salt) != passwordSaltLength {
		t.Fatalf("invalid salt: len=%d err=%v", len(salt), err)
	}
	key, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(key) != passwordKeyLength {
		t.Fatalf("invalid key: len=%d err=%v", len(key), err)
	}

	ok, err := VerifyPassword(hash, password)
	if err != nil {
		t.Fatalf("VerifyPassword: %v", err)
	}
	if !ok {
		t.Fatal("VerifyPassword rejected the correct password")
	}
}

func TestHashPasswordIsSalted(t *testing.T) {
	first, err := hashPassword("same password", 1000)
	if err != nil {
		t.Fatalf("first hashPassword: %v", err)
	}
	second, err := hashPassword("same password", 1000)
	if err != nil {
		t.Fatalf("second hashPassword: %v", err)
	}
	if first == second {
		t.Fatal("two hashes of the same password are identical")
	}
	for _, hash := range []string{first, second} {
		ok, err := VerifyPassword(hash, "same password")
		if err != nil || !ok {
			t.Fatalf("VerifyPassword(%q) = %v, %v; want true, nil", hash, ok, err)
		}
	}
}

func TestVerifyPasswordWrongPassword(t *testing.T) {
	hash, err := hashPassword("correct password", 1000)
	if err != nil {
		t.Fatalf("hashPassword: %v", err)
	}
	ok, err := VerifyPassword(hash, "wrong password")
	if err != nil {
		t.Fatalf("VerifyPassword: %v", err)
	}
	if ok {
		t.Fatal("VerifyPassword accepted a wrong password")
	}
}

func TestVerifyPasswordEmptyPassword(t *testing.T) {
	hash, err := hashPassword("password", 1000)
	if err != nil {
		t.Fatalf("hashPassword: %v", err)
	}
	ok, err := VerifyPassword(hash, "")
	if err != nil {
		t.Fatalf("VerifyPassword: %v", err)
	}
	if ok {
		t.Fatal("VerifyPassword accepted an empty password")
	}
}

func TestHashPasswordRejectsInvalidParameters(t *testing.T) {
	if _, err := HashPassword(""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("HashPassword(empty) error = %v, want ErrInvalidInput", err)
	}
	if _, err := hashPassword("password", 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("hashPassword(0 iterations) error = %v, want ErrInvalidInput", err)
	}
	if _, err := hashPassword("password", maxPasswordIterations+1); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("hashPassword(too many iterations) error = %v, want ErrInvalidInput", err)
	}
}

func TestVerifyPasswordRejectsMalformedHashes(t *testing.T) {
	valid, err := hashPassword("password", 1000)
	if err != nil {
		t.Fatalf("hashPassword: %v", err)
	}
	parts := strings.Split(valid, "$")
	if len(parts) != 4 {
		t.Fatalf("unexpected fixture: %q", valid)
	}
	withPart := func(index int, value string) string {
		copied := append([]string(nil), parts...)
		copied[index] = value
		return strings.Join(copied, "$")
	}
	shortSalt := base64.RawStdEncoding.EncodeToString([]byte("short"))
	shortKey := base64.RawStdEncoding.EncodeToString([]byte("short"))

	tests := []struct {
		name string
		hash string
	}{
		{"empty", ""},
		{"missing parts", strings.Join(parts[:3], "$")},
		{"unknown algorithm", withPart(0, "md5")},
		{"non-numeric iterations", withPart(1, "many")},
		{"zero iterations", withPart(1, "0")},
		{"too many iterations", withPart(1, strconv.Itoa(maxPasswordIterations+1))},
		{"invalid salt encoding", withPart(2, "!!!")},
		{"wrong salt length", withPart(2, shortSalt)},
		{"invalid key encoding", withPart(3, "!!!")},
		{"wrong key length", withPart(3, shortKey)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ok, err := VerifyPassword(tc.hash, "password")
			if ok {
				t.Fatal("VerifyPassword accepted a malformed hash")
			}
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("error = %v, want ErrInvalidInput", err)
			}
		})
	}
}
