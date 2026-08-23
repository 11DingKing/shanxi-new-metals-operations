package service_test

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
	"github.com/11DingKing/shanxi-new-metals-operations/internal/service"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/storage/sqlite"
)

func TestPlanAuditConflictRollsBackRunAndReservations(t *testing.T) {
	ctx := observability.WithRequestID(context.Background(), "request-plan-atomicity")
	now := time.Date(2026, 8, 24, 0, 0, 0, 0, time.UTC)
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "plan.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.EnsureFacility(ctx, "facility-1", "FAC-1", "Primary", "smelter", "UTC", now); err != nil {
		t.Fatal(err)
	}
	lot, err := domain.NewMaterialLot("lot-1", "facility-1", "ORE-1", "nickel", 100, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		return store.CreateLot(ctx, tx, lot)
	}); err != nil {
		t.Fatal(err)
	}
	// Sequence allocates run_00000001 first and aud_00000002 second.
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		return store.Append(ctx, tx, repository.AuditRecord{
			ID: "aud_00000002", ActorID: "operator-1", Action: "seed.conflict", ObjectType: "process_run", ObjectID: "reserved-audit-id", Result: "success", RequestID: "seed-request", Detail: map[string]string{}, CreatedAt: now,
		})
	}); err != nil {
		t.Fatal(err)
	}
	runs, err := service.NewRuns(store, &idgen.Sequence{}, clock.NewFixed(now), 3)
	if err != nil {
		t.Fatal(err)
	}
	principal := domain.Principal{UserID: "operator-1", Username: "operator", Role: domain.RoleOperator}
	input := service.PlanRunInput{FacilityID: "facility-1", Code: "RUN-1", ProcessKind: "nickel", IdempotencyKey: "plan-key-1", Inputs: []service.RunInput{{LotID: "lot-1", QuantityMicrounits: 40}}}

	_, planErr := runs.Plan(ctx, principal, input)
	if !errors.Is(planErr, domain.ErrConflict) {
		t.Fatalf("audit conflict error = %v", err)
	}
	if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		if _, err := store.GetRunByIdempotencyKey(ctx, tx, input.IdempotencyKey); !errors.Is(err, domain.ErrNotFound) {
			return errors.New("failed plan left a process run")
		}
		got, err := store.GetLot(ctx, tx, lot.ID)
		if err != nil {
			return err
		}
		if got.Status != "registered" || got.QuantityMicrounits != lot.QuantityMicrounits || got.Version != lot.Version {
			return errors.New("failed plan changed the input lot")
		}
		inputs, err := store.ListRunInputs(ctx, tx, "run_00000001")
		if err != nil {
			return err
		}
		if len(inputs) != 0 {
			return errors.New("failed plan left a lot reservation")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM audit_events WHERE id=?`, "aud_00000002")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	planned, err := runs.Plan(ctx, principal, input)
	if err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if planned.ID != "run_00000003" {
		t.Fatalf("unexpected retry run id %q", planned.ID)
	}
	replayed, err := runs.Plan(ctx, principal, input)
	if err != nil || replayed.ID != planned.ID {
		t.Fatalf("idempotent replay = %v, %v", replayed, err)
	}
	if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		got, err := store.GetLot(ctx, tx, lot.ID)
		if err != nil {
			return err
		}
		if got.Status != "reserved" || got.QuantityMicrounits != lot.QuantityMicrounits || got.Version != lot.Version+1 {
			return errors.New("successful plan did not reserve the original lot")
		}
		inputs, err := store.ListRunInputs(ctx, tx, planned.ID)
		if err != nil {
			return err
		}
		if len(inputs) != 1 || inputs[0].QuantityMicrounits != 40 {
			return errors.New("successful plan has incorrect reservations")
		}
		audits, err := store.ListForObject(ctx, tx, "process_run", planned.ID, 10)
		if err != nil {
			return err
		}
		if len(audits) != 1 || audits[0].Action != "process_run.plan" {
			return errors.New("successful plan is missing its audit event")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
