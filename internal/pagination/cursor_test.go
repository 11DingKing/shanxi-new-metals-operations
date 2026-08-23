package pagination_test

import (
	"errors"
	"testing"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/pagination"
)

func TestCursorRoundTripAndMalformedInputs(t *testing.T) {
	now := time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC)
	encoded, err := pagination.Encode(pagination.Cursor{ID: "lot-1", Time: now, Version: 3})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := pagination.Decode(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.ID != "lot-1" || !decoded.Time.Equal(now) || decoded.Version != 3 {
		t.Fatalf("cursor mismatch: %+v", decoded)
	}
	for _, value := range []string{"!", "bad", "e30"} {
		if _, err := pagination.Decode(value); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("cursor %q err=%v", value, err)
		}
	}
}

func TestPaginationLimitsAndSortAllowList(t *testing.T) {
	if _, err := (pagination.Request{Limit: 201, Sort: "created_at"}).Normalize("created_at"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal("oversized page accepted")
	}
	if _, err := (pagination.Request{Limit: 10, Sort: "secret"}).Normalize("created_at"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal("unsupported sort accepted")
	}
	normalized, err := (pagination.Request{}).Normalize("created_at")
	if err != nil || normalized.Limit != pagination.DefaultLimit || normalized.Sort != "created_at" {
		t.Fatalf("defaults: %+v %v", normalized, err)
	}
}
