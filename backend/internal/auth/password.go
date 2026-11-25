package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	passwordMemory      = 19 * 1024
	passwordIterations  = 2
	passwordParallelism = 1
	passwordSaltBytes   = 16
	passwordKeyBytes    = 32
)

func hashPassword(password string) (string, error) {
	salt := make([]byte, passwordSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, passwordIterations, passwordMemory, passwordParallelism, passwordKeyBytes)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, passwordMemory, passwordIterations, passwordParallelism,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

func verifyPassword(password, encoded string) bool {
	salt, key, memory, iterations, parallelism := parsePasswordHash(encoded)
	if key == nil {
		return false
	}
	return comparePassword(password, salt, key, memory, iterations, parallelism)
}

func comparePassword(password string, salt, key []byte, memory, iterations uint32, parallelism uint8) bool {
	derived := argon2.IDKey([]byte(password), salt, iterations, memory, parallelism, passwordKeyBytes)
	return subtle.ConstantTimeCompare(derived, key) == 1
}

func parsePasswordHash(encoded string) (salt, key []byte, memory, iterations uint32, parallelism uint8) {
	if len(encoded) > 128 {
		return nil, nil, 0, 0, 0
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return nil, nil, 0, 0, 0
	}
	n, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &parallelism)
	if err != nil || n != 3 || parts[3] != fmt.Sprintf("m=%d,t=%d,p=%d", memory, iterations, parallelism) ||
		memory < passwordMemory || memory > 32*1024 || iterations < passwordIterations || iterations > 3 ||
		parallelism < passwordParallelism || parallelism > 2 {
		return nil, nil, 0, 0, 0
	}
	encoding := base64.RawStdEncoding.Strict()
	if len(parts[4]) != encoding.EncodedLen(passwordSaltBytes) || len(parts[5]) != encoding.EncodedLen(passwordKeyBytes) {
		return nil, nil, 0, 0, 0
	}
	salt, saltErr := encoding.DecodeString(parts[4])
	key, keyErr := encoding.DecodeString(parts[5])
	if saltErr != nil || keyErr != nil {
		return nil, nil, 0, 0, 0
	}
	return salt, key, memory, iterations, parallelism
}
