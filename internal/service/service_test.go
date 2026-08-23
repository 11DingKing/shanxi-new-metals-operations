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

func TestAuthLoginRotationAndLogout(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := clock.NewFixed(time.Date(2026, 8, 23, 10, 0, 0, 0, time.UTC))
	auth, err := service.NewAuth(store, &idgen.Sequence{}, now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.Bootstrap(ctx, "quality", "QualityPass!2026", "Quality", domain.RoleQualityEngineer); err != nil {
		t.Fatal(err)
	}
	login, err := auth.Login(ctx, service.LoginInput{Username: "quality", Password: "QualityPass!2026"})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := auth.Authenticate(ctx, login.Token)
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := auth.Rotate(ctx, login.Token)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Authenticate(ctx, login.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("old token accepted: %v", err)
	}
	if err := auth.Logout(ctx, rotated.Principal); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Authenticate(ctx, rotated.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("logged out token accepted: %v", err)
	}
	if principal.UserID == "" {
		t.Fatal("principal missing")
	}
}
func TestDomainMassBalanceAndTransitionErrors(t *testing.T) {
	now := time.Now().UTC()
	lot, err := domain.NewMaterialLot("lot", "f", "LOT", "magnesium", 100, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := lot.Transition("consumed", now.Add(time.Minute)); err == nil {
		t.Fatal("illegal transition accepted")
	}
	if err := (domain.MassBalance{InputMicrounits: 100, OutputMicrounits: 95, LossMicrounits: 1, ToleranceMicrounits: 2}).Validate(); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("mass balance err=%v", err)
	}
}
