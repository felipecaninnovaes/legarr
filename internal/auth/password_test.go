package auth

import (
	"strings"
	"testing"
)

func TestHash(t *testing.T) {
	// The real cost, which other tests lower.
	if iterations < 600_000 {
		t.Fatalf("iterations = %d, want at least 600000", iterations)
	}
	a, err := hashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	b, err := hashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Error("two hashes of a password are equal: no salt")
	}
	if !strings.HasPrefix(a, "$pbkdf2-sha256$i=600000$") || strings.Contains(a, "horse") {
		t.Errorf("hash = %q", a)
	}
	for password, want := range map[string]bool{"correct horse": true, "Correct horse": false, "": false} {
		if ok, err := checkPassword(a, password); ok != want || err != nil {
			t.Errorf("check %q = %v, %v; want %v", password, ok, err, want)
		}
	}
}

// The cost is read from the hash, so raising it keeps old accounts working.
func TestHashKeepsItsCost(t *testing.T) {
	defer lowerCost(1000)()
	old, err := hashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	iterations = 2000
	if ok, err := checkPassword(old, "correct horse"); !ok || err != nil {
		t.Errorf("check = %v, %v", ok, err)
	}
}

// A hash that cannot be read is an error, never a match.
func TestDamagedHash(t *testing.T) {
	for _, h := range []string{
		"", "x", "$argon2id$i=1$c2FsdA$aGFzaA", "$pbkdf2-sha256$i=0$c2FsdA$aGFzaA", "$pbkdf2-sha256$i=x$c2FsdA$aGFzaA",
		"$pbkdf2-sha256$i=1$!$aGFzaA", "$pbkdf2-sha256$i=1$c2FsdA$!", "$pbkdf2-sha256$i=1$c2FsdA$", "$pbkdf2-sha256$i=1$c2FsdA",
	} {
		if ok, err := checkPassword(h, ""); ok || err == nil {
			t.Errorf("check with hash %q = %v, %v", h, ok, err)
		}
	}
}

func lowerCost(n int) (restore func()) {
	old := iterations
	iterations = n
	return func() { iterations = old }
}
