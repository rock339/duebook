package auth

import (
	"strings"
	"testing"
)

func TestPasswordHashRoundTrip(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if !strings.HasPrefix(hash, "pbkdf2-sha256$") {
		t.Fatalf("unexpected hash format: %s", hash)
	}
	if !VerifyPassword(hash, "correct horse battery staple") {
		t.Fatal("valid password rejected")
	}
	if VerifyPassword(hash, "wrong password") {
		t.Fatal("wrong password accepted")
	}
	if VerifyPassword("garbage", "anything") {
		t.Fatal("malformed hash accepted")
	}
}

func TestHashesAreSalted(t *testing.T) {
	first, err := HashPassword("same-password")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	second, err := HashPassword("same-password")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if first == second {
		t.Fatal("two hashes of the same password should differ")
	}
}

func TestSessionTokens(t *testing.T) {
	token, hash, err := NewToken("fs_sess_")
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	if !strings.HasPrefix(token, "fs_sess_") {
		t.Fatalf("token prefix = %q", token)
	}
	if HashToken(token) != hash {
		t.Fatal("token hash mismatch")
	}
	other, otherHash, err := NewToken("fs_sess_")
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	if token == other || hash == otherHash {
		t.Fatal("tokens must be unique")
	}
}

func TestTemporaryPassword(t *testing.T) {
	password, err := TemporaryPassword()
	if err != nil {
		t.Fatalf("temporary password: %v", err)
	}
	if len(password) < 8 {
		t.Fatalf("temporary password too short: %q", password)
	}
	if err := ValidatePassword(password); err != nil {
		t.Fatalf("temporary password invalid: %v", err)
	}
}

func TestEmailAndPasswordValidation(t *testing.T) {
	if err := ValidateEmail(NormalizeEmail(" Admin@Example.COM ")); err != nil {
		t.Fatalf("valid email rejected: %v", err)
	}
	if got := NormalizeEmail(" Admin@Example.COM "); got != "admin@example.com" {
		t.Fatalf("normalized email = %q", got)
	}
	for _, email := range []string{"", "no-at-sign", "two@@example.com", "a@b.com extra"} {
		if err := ValidateEmail(email); err == nil {
			t.Fatalf("email %q should be rejected", email)
		}
	}
	if err := ValidatePassword("short"); err == nil {
		t.Fatal("short password accepted")
	}
	if err := ValidatePassword(strings.Repeat("a", 129)); err == nil {
		t.Fatal("overlong password accepted")
	}
	if err := ValidatePassword("longenough"); err != nil {
		t.Fatalf("valid password rejected: %v", err)
	}
}
