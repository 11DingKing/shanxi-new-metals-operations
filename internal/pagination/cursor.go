package pagination

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
)

const DefaultLimit = 50
const MaxLimit = 200

type Request struct {
	Cursor     string
	Limit      int
	Sort       string
	Descending bool
}

func (r Request) Normalize(allowedSorts ...string) (Request, error) {
	if r.Limit == 0 {
		r.Limit = DefaultLimit
	}
	if r.Limit < 1 || r.Limit > MaxLimit {
		return Request{}, fmt.Errorf("%w: limit must be between 1 and %d", domain.ErrInvalid, MaxLimit)
	}
	if r.Sort == "" && len(allowedSorts) > 0 {
		r.Sort = allowedSorts[0]
	}
	if len(allowedSorts) > 0 {
		allowed := false
		for _, field := range allowedSorts {
			if r.Sort == field {
				allowed = true
				break
			}
		}
		if !allowed {
			return Request{}, fmt.Errorf("%w: unsupported sort field %q", domain.ErrInvalid, r.Sort)
		}
	}
	if _, err := Decode(r.Cursor); err != nil {
		return Request{}, err
	}
	return r, nil
}

type Cursor struct {
	ID      string    `json:"id"`
	Time    time.Time `json:"time"`
	Version int64     `json:"version"`
}

func Encode(cursor Cursor) (string, error) {
	if strings.TrimSpace(cursor.ID) == "" {
		return "", fmt.Errorf("%w: cursor id is required", domain.ErrInvalid)
	}
	if cursor.Time.IsZero() {
		return "", fmt.Errorf("%w: cursor time is required", domain.ErrInvalid)
	}
	payload, err := json.Marshal(cursor)
	if err != nil {
		return "", fmt.Errorf("encode cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(payload), nil
}

func Decode(encoded string) (Cursor, error) {
	if encoded == "" {
		return Cursor{}, nil
	}
	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return Cursor{}, fmt.Errorf("%w: malformed cursor: %v", domain.ErrInvalid, err)
	}
	var cursor Cursor
	if err := json.Unmarshal(payload, &cursor); err != nil {
		return Cursor{}, fmt.Errorf("%w: malformed cursor payload: %v", domain.ErrInvalid, err)
	}
	if cursor.ID == "" || cursor.Time.IsZero() {
		return Cursor{}, fmt.Errorf("%w: incomplete cursor", domain.ErrInvalid)
	}
	return cursor, nil
}
