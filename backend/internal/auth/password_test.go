package auth

import (
	"strings"
	"testing"
)

func TestPasswordHash(t *testing.T) {
	password := strings.Repeat(" 茶🔑 ", 20)
	first, err := hashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	second, err := hashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if first == second || !strings.HasPrefix(first, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatal("expected independently salted Argon2id hashes at the configured cost")
	}
	for _, hash := range []string{first, second} {
		if !verifyPassword(password, hash) || verifyPassword(strings.TrimSpace(password), hash) {
			t.Fatal("password comparison must preserve whitespace and Unicode")
		}
	}
}

func TestRejectMalformedPasswordHashes(t *testing.T) {
	hash, err := hashPassword("one printable passphrase")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(hash, "$")
	for _, malformed := range []string{
		"", "bogus", hash + "$more", strings.Replace(hash, "argon2id", "argon2i", 1),
		strings.Replace(hash, "v=19", "v=16", 1),
		strings.Replace(hash, "m=19456", "m=4294967295", 1),
		strings.Replace(hash, "t=2", "t=0", 1),
		strings.Replace(hash, "p=1", "p=256", 1),
		strings.Replace(hash, ",p=1", ",p=1extra", 1),
		strings.Replace(hash, parts[4], "AA", 1),
		strings.Replace(hash, parts[5], "invalid!", 1),
	} {
		if verifyPassword("one printable passphrase", malformed) {
			t.Fatal("malformed hash was accepted")
		}
	}
}
