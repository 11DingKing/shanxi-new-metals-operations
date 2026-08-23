package idgen

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"sync"
)

type Generator interface{ New(string) (string, error) }

type Random struct{ Reader io.Reader }

func (r Random) New(prefix string) (string, error) {
	prefix = strings.TrimSpace(strings.ToLower(prefix))
	if prefix == "" {
		return "", fmt.Errorf("prefix is required")
	}
	for _, char := range prefix {
		if (char < 'a' || char > 'z') && char != '_' {
			return "", fmt.Errorf("invalid prefix %q", prefix)
		}
	}
	reader := r.Reader
	if reader == nil {
		reader = rand.Reader
	}
	payload := make([]byte, 16)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return "", fmt.Errorf("generate %s id: %w", prefix, err)
	}
	return prefix + "_" + hex.EncodeToString(payload), nil
}

type Sequence struct {
	mu   sync.Mutex
	Next int64
}

func (s *Sequence) New(prefix string) (string, error) {
	if strings.TrimSpace(prefix) == "" {
		return "", fmt.Errorf("prefix is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Next++
	return fmt.Sprintf("%s_%08d", strings.ToLower(prefix), s.Next), nil
}
