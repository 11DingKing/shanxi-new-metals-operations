package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/clock"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/idgen"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/observability"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/service"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/storage/sqlite"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/worker"
)

func TestFinalizeConflictLeavesSampleRetryableAndLotReleasable(t *testing.T) {
	ctx := observability.WithRequestID(context.Background(), "req-quality-atomicity")
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Date(2026, 8, 23, 10, 0, 0, 0, time.UTC)
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO facilities(id,code,name,kind,timezone,status,version,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`, "facility-1", "FAC-1", "Test Facility", "laboratory", "UTC", "active", 1, now.UnixMilli(), now.UnixMilli()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO users(id,username,password_hash,display_name,role,active,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`, "usr-quality", "quality", "test-hash", "Quality Engineer", "quality_engineer", 1, now.UnixMilli(), now.UnixMilli())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	clockSource := clock.NewFixed(now)
	ids := &idgen.Sequence{}
	principal := domain.Principal{UserID: "usr-quality", Role: domain.RoleQualityEngineer}
	lots, err := service.NewLots(store, ids, clockSource)
	if err != nil {
		t.Fatal(err)
	}
	quality, err := service.NewQuality(store, ids, clockSource, 3)
	if err != nil {
		t.Fatal(err)
	}
	lot, err := lots.Register(ctx, principal, service.RegisterLotInput{FacilityID: "facility-1", Code: "LOT-ATOMIC", MaterialType: "magnesium", QuantityMicrounits: 100, PurityPPM: 990000})
	if err != nil {
		t.Fatal(err)
	}
	sample, err := quality.Collect(ctx, principal, lot.ID, "SAMPLE-ATOMIC", "MG-SPEC")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := quality.RecordResult(ctx, principal, sample.ID, "purity", 990000, ptrInt64(980000), ptrInt64(1000000)); err != nil {
		t.Fatal(err)
	}
	conflictID := "job_00000005"
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		return store.Enqueue(ctx, tx, repository.Job{ID: conflictID, Kind: "quality.release", AggregateID: lot.ID, Payload: `{}`, MaxAttempts: 3, AvailableAt: now, CreatedAt: now, UpdatedAt: now})
	}); err != nil {
		t.Fatal(err)
	}
	if err := quality.Finalize(ctx, principal, sample.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("finalize conflict = %v, want conflict", err)
	}
	var afterFailure repository.QualitySample
	if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		var err error
		afterFailure, err = store.GetSample(ctx, tx, sample.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if afterFailure.Status != "testing" {
		t.Fatalf("sample status after publish failure = %q, want testing", afterFailure.Status)
	}
	var afterLot domain.MaterialLot
	if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		var err error
		afterLot, err = store.GetLot(ctx, tx, lot.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if afterLot.Status != "registered" {
		t.Fatalf("lot status after publish failure = %q, want registered", afterLot.Status)
	}
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM outbox_jobs WHERE id=?`, conflictID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := quality.Finalize(ctx, principal, sample.ID); err != nil {
		t.Fatalf("retry finalize: %v", err)
	}
	job, err := store.Claim(ctx, "quality-test-worker", []string{"quality.release"}, now.Add(time.Minute), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.QualityReleaseHandler(store)(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		var err error
		afterFailure, err = store.GetSample(ctx, tx, sample.ID)
		if err != nil {
			return err
		}
		afterLot, err = store.GetLot(ctx, tx, lot.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if afterFailure.Status != "passed" || afterLot.Status != "released" {
		t.Fatalf("successful retry states: sample=%q lot=%q, want passed/released", afterFailure.Status, afterLot.Status)
	}
}

func ptrInt64(value int64) *int64 { return &value }
