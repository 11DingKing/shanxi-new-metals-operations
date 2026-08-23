package security_test

import (
	"strings"
	"testing"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/security"
)

func TestPasswordValidationClasses(t *testing.T) {
	for _, password := range []string{"short", "alllowercasepassword", "ALLUPPERCASEPASSWORD", "12345678901234"} {
		if err := security.ValidatePassword(password); err == nil {
			t.Fatalf("accepted weak password %q", password)
		}
	}
	if err := security.ValidatePassword("StrongPass!2026"); err != nil {
		t.Fatal(err)
	}
}

func TestHashCompareAndTokenHash(t *testing.T) {
	hash, err := security.HashPassword("StrongPass!2026")
	if err != nil {
		t.Fatal(err)
	}
	if err := security.ComparePassword(hash, "StrongPass!2026"); err != nil {
		t.Fatal(err)
	}
	if err := security.ComparePassword(hash, "WrongPass!2026"); err == nil {
		t.Fatal("wrong password accepted")
	}
	plain, tokenHash, err := security.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(plain) != 64 || len(tokenHash) != 64 || tokenHash != security.HashToken(plain) {
		t.Fatalf("invalid token output")
	}
	if strings.TrimSpace(security.HashToken(" x ")) != security.HashToken("x") {
		t.Fatal("token normalization should ignore transport whitespace")
	}
}
