package security

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

const passwordCost = 12

func HashPassword(password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), passwordCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

func ComparePassword(hash, password string) error {
	if hash == "" || password == "" {
		return fmt.Errorf("credentials are required")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return fmt.Errorf("credentials do not match: %w", err)
	}
	return nil
}

func ValidatePassword(password string) error {
	if len(password) < 12 {
		return fmt.Errorf("password must contain at least 12 characters")
	}
	if len(password) > 200 {
		return fmt.Errorf("password exceeds maximum length")
	}
	classes := [4]bool{}
	for _, char := range password {
		switch {
		case char >= 'a' && char <= 'z':
			classes[0] = true
		case char >= 'A' && char <= 'Z':
			classes[1] = true
		case char >= '0' && char <= '9':
			classes[2] = true
		default:
			classes[3] = true
		}
	}
	count := 0
	for _, present := range classes {
		if present {
			count++
		}
	}
	if count < 3 {
		return fmt.Errorf("password must use at least three character classes")
	}
	return nil
}

func NewToken() (plain, hash string, err error) {
	payload := make([]byte, 32)
	if _, err = rand.Read(payload); err != nil {
		return "", "", fmt.Errorf("generate token: %w", err)
	}
	plain = hex.EncodeToString(payload)
	return plain, HashToken(plain), nil
}

func HashToken(token string) string {
	digest := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(digest[:])
}
