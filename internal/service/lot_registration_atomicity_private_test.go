package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/clock"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/idgen"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/observability"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/storage/sqlite"
)

func TestRegistrationAuditConflictRollsBackLotAndAllowsRetry(t *testing.T) {
	ctx := observability.WithRequestID(context.Background(), "req-lot-registration")
	now := time.Date(2026, 8, 24, 2, 0, 0, 0, time.UTC)
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "registration.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.EnsureFacility(ctx, "fac-1", "SX-FAC-1", "Intake", "intake", "Asia/Shanghai", now); err != nil {
		t.Fatal(err)
	}
	principal := domain.Principal{UserID: "operator-1", Username: "operator", DisplayName: "Operator", Role: domain.RoleOperator}
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		return store.Create(ctx, tx, domain.User{ID: principal.UserID, Username: principal.Username, PasswordHash: "hash", DisplayName: principal.DisplayName, Role: principal.Role, Active: true, CreatedAt: now, UpdatedAt: now})
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		return store.Append(ctx, tx, repository.AuditRecord{ID: "aud_00000002", ActorID: principal.UserID, Action: "seed.conflict", ObjectType: "test", ObjectID: "seed", Result: "success", RequestID: "seed-request", Detail: map[string]string{}, CreatedAt: now})
	}); err != nil {
		t.Fatal(err)
	}

	service, err := NewLots(store, &idgen.Sequence{}, clock.NewFixed(now))
	if err != nil {
		t.Fatal(err)
	}
	input := RegisterLotInput{FacilityID: "fac-1", Code: "RAW-MAG-001", MaterialType: "magnesium", QuantityMicrounits: 2500, PurityPPM: 930000, Metadata: map[string]string{"source": "mine-7"}}
	lot, err := service.Register(ctx, principal, input)
	var conflict *domain.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("registration error = %v, want audit conflict", err)
	}
	var notFound *domain.NotFoundError
	if _, err := lookupLotByCode(ctx, store, "fac-1", input.Code); !errors.As(err, &notFound) {
		t.Fatalf("failed registration left lot behind: lookup error = %v", err)
	}
	if records, err := auditForLot(ctx, store, lot.ID); err != nil {
		t.Fatal(err)
	} else if len(records) != 0 {
		t.Fatalf("failed registration wrote %d audit records for lot %s", len(records), lot.ID)
	}

	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM audit_events WHERE id=?`, "aud_00000002")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	retried, err := service.Register(ctx, principal, input)
	if err != nil {
		t.Fatalf("retry registration failed: %v", err)
	}
	if retried.Code != input.Code || retried.FacilityID != input.FacilityID {
		t.Fatalf("retry returned lot %+v for input %+v", retried, input)
	}
	if _, err := lookupLotByCode(ctx, store, input.FacilityID, input.Code); err != nil {
		t.Fatalf("retry lot not queryable: %v", err)
	}
	records, err := auditForLot(ctx, store, retried.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Action != "material_lot.register" || records[0].ObjectID != retried.ID {
		t.Fatalf("retry audit records = %+v", records)
	}
	page, err := listLots(ctx, store, input.FacilityID)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("lot catalog after retry = total %d items %d", page.Total, len(page.Items))
	}
}

func lookupLotByCode(ctx context.Context, store *sqlite.Store, facilityID, code string) (domain.MaterialLot, error) {
	var lot domain.MaterialLot
	err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		var err error
		lot, err = store.GetLotByCode(ctx, tx, facilityID, code)
		return err
	})
	return lot, err
}

func auditForLot(ctx context.Context, store *sqlite.Store, lotID string) ([]repository.AuditRecord, error) {
	var records []repository.AuditRecord
	err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		var err error
		records, err = store.ListForObject(ctx, tx, "material_lot", lotID, 20)
		return err
	})
	return records, err
}

func listLots(ctx context.Context, store *sqlite.Store, facilityID string) (sqlite.LotPage, error) {
	var page sqlite.LotPage
	err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		var err error
		page, err = store.ListLots(ctx, tx, sqlite.LotFilter{FacilityID: facilityID})
		return err
	})
	return page, err
}
