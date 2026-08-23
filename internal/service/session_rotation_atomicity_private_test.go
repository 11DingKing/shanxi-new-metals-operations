package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/clock"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/idgen"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/service"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/storage/sqlite"
)

func TestFailedSessionRotationKeepsCurrentTokenActive(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	clockNow := clock.NewFixed(time.Date(2026, 8, 23, 10, 0, 0, 0, time.UTC))
	ids := &idgen.Sequence{}
	auth, err := service.NewAuth(store, ids, clockNow, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.Bootstrap(ctx, "quality", "QualityPass!2026", "Quality", domain.RoleQualityEngineer); err != nil {
		t.Fatal(err)
	}
	current, err := auth.Login(ctx, service.LoginInput{Username: "quality", Password: "QualityPass!2026"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Login(ctx, service.LoginInput{Username: "quality", Password: "QualityPass!2026"}); err != nil {
		t.Fatal(err)
	}

	// Force the next replacement ID to collide with the second login session.
	ids.Next = 2
	if _, err := auth.Rotate(ctx, current.Token); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("rotation error = %v, want conflict", err)
	}
	if _, err := auth.Authenticate(ctx, current.Token); err != nil {
		t.Fatalf("current token rejected after failed rotation: %v", err)
	}

	// A later rotation with a free ID must still revoke the old token atomically.
	ids.Next = 3
	replacement, err := auth.Rotate(ctx, current.Token)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Authenticate(ctx, current.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("old token accepted after successful rotation: %v", err)
	}
	if _, err := auth.Authenticate(ctx, replacement.Token); err != nil {
		t.Fatalf("replacement token rejected: %v", err)
	}
}
