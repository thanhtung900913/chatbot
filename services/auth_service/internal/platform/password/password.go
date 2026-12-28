package password

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	MaxPasswordLength = 1024

	argon2Memory      uint32 = 19 * 1024
	argon2Iterations  uint32 = 2
	argon2Parallelism uint8  = 1
	argon2SaltLength         = 16
	argon2KeyLength          = 32
)

var (
	ErrInvalidPasswordHash = errors.New("invalid password hash")
	ErrPasswordTooLong     = errors.New("password exceeds maximum length")
)

func HashPassword(password string) (string, error) {
	if len(password) > MaxPasswordLength {
		return "", ErrPasswordTooLong
	}

	salt := make([]byte, argon2SaltLength)

	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}

	hash := argon2.IDKey(
		[]byte(password),
		salt,
		argon2Iterations,
		argon2Memory,
		argon2Parallelism,
		argon2KeyLength,
	)

	b64Salt := base64.RawStdEncoding.EncodeToString(salt)
	b64Hash := base64.RawStdEncoding.EncodeToString(hash)

	encoded := fmt.Sprintf(
		"$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		argon2Memory,
		argon2Iterations,
		argon2Parallelism,
		b64Salt,
		b64Hash,
	)

	return encoded, nil
}

func VerifyPassword(password, encodedHash string) (bool, error) {
	if len(password) > MaxPasswordLength {
		return false, ErrPasswordTooLong
	}

	parts := strings.Split(encodedHash, "$")
	if len(parts) != 6 ||
		parts[0] != "" ||
		parts[1] != "argon2id" ||
		parts[2] != "v=19" {
		return false, ErrInvalidPasswordHash
	}

	params := strings.Split(parts[3], ",")
	if len(params) != 3 {
		return false, ErrInvalidPasswordHash
	}

	memory, err := parseParameter(params[0], "m")
	if err != nil {
		return false, err
	}

	iterations, err := parseParameter(params[1], "t")
	if err != nil {
		return false, err
	}

	parallelism, err := parseParameter(params[2], "p")
	if err != nil {
		return false, err
	}

	if memory < 19*1024 || memory > 64*1024 ||
		iterations < 2 || iterations > 10 ||
		parallelism < 1 || parallelism > 4 {
		return false, ErrInvalidPasswordHash
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) != argon2SaltLength {
		return false, ErrInvalidPasswordHash
	}

	expectedHash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expectedHash) != argon2KeyLength {
		return false, ErrInvalidPasswordHash
	}

	actualHash := argon2.IDKey(
		[]byte(password),
		salt,
		uint32(iterations),
		uint32(memory),
		uint8(parallelism),
		uint32(len(expectedHash)),
	)

	match := subtle.ConstantTimeCompare(expectedHash, actualHash)

	return match == 1, nil
}

func parseParameter(value, expectedKey string) (int, error) {
	keyValue := strings.Split(value, "=")

	if len(keyValue) != 2 || keyValue[0] != expectedKey {
		return 0, ErrInvalidPasswordHash
	}

	result, err := strconv.Atoi(keyValue[1])
	if err != nil || result <= 0 {
		return 0, ErrInvalidPasswordHash
	}

	return result, nil
}
