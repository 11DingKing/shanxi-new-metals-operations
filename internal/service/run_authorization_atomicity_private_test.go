package service_test

import (
	"context"
	"errors"
	"fmt"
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

func TestAuthorizationAuditConflictLeavesRunPlannedAndRetryable(t *testing.T) {
	ctx := observability.WithRequestID(context.Background(), "req-authorize-atomicity")
	now := clock.NewFixed(time.Date(2026, 8, 24, 3, 0, 0, 0, time.UTC))
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "authorization.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.EnsureFacility(ctx, "facility-authorization", "SX-AUTH-01", "Authorization Smelter", "smelter", "Asia/Shanghai", now.Now()); err != nil {
		t.Fatal(err)
	}
	ids := &idgen.Sequence{}
	auth, err := service.NewAuth(store, ids, now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.Bootstrap(ctx, "operator-auth", "OperatorPass!2026", "Authorization Operator", domain.RoleOperator); err != nil {
		t.Fatal(err)
	}
	login, err := auth.Login(ctx, service.LoginInput{Username: "operator-auth", Password: "OperatorPass!2026"})
	if err != nil {
		t.Fatal(err)
	}
	lotService, err := service.NewLots(store, ids, now)
	if err != nil {
		t.Fatal(err)
	}
	lot, err := lotService.Register(ctx, login.Principal, service.RegisterLotInput{FacilityID: "facility-authorization", Code: "AUTH-LOT-01", MaterialType: "copper concentrate", QuantityMicrounits: 5000, PurityPPM: 930000})
	if err != nil {
		t.Fatal(err)
	}
	runs, err := service.NewRuns(store, ids, now, 3)
	if err != nil {
		t.Fatal(err)
	}
	run, err := runs.Plan(ctx, login.Principal, service.PlanRunInput{
		FacilityID:     "facility-authorization",
		Code:           "AUTH-RUN-01",
		ProcessKind:    "smelting",
		IdempotencyKey: "authorize-atomicity-01",
		Inputs:         []service.RunInput{{LotID: lot.ID, QuantityMicrounits: 1000}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "planned" || run.Version != 1 {
		t.Fatalf("planned run = %#v", run)
	}

	conflictID := fmt.Sprintf("aud_%08d", ids.Next+1)
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		return store.Append(ctx, tx, repository.AuditRecord{
			ID: conflictID, ActorID: login.Principal.UserID, Action: "test.conflict", ObjectType: "test", ObjectID: "authorization", Result: "seed", RequestID: "req-conflict", Detail: map[string]string{}, CreatedAt: now.Now(),
		})
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := runs.Transition(ctx, login.Principal, run.ID, "authorized"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("authorization error = %v, want conflict", err)
	}
	failed, err := loadRun(ctx, store, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if failed.Status != "planned" || failed.Version != 1 {
		t.Fatalf("failed authorization changed run: status=%q version=%d", failed.Status, failed.Version)
	}
	if events := transitionAudits(ctx, store, run.ID); len(events) != 0 {
		t.Fatalf("failed authorization wrote %d transition audits", len(events))
	}

	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM audit_events WHERE id=?`, conflictID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := runs.Transition(ctx, login.Principal, run.ID, "authorized"); err != nil {
		t.Fatalf("retry authorization: %v", err)
	}
	authorized, err := loadRun(ctx, store, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if authorized.Status != "authorized" || authorized.Version != 2 {
		t.Fatalf("authorized run = status %q version %d", authorized.Status, authorized.Version)
	}
	if events := transitionAudits(ctx, store, run.ID); len(events) != 1 || events[0].Action != "process_run.transition" {
		t.Fatalf("retry transition audits = %#v", events)
	}
	if _, err := runs.Transition(ctx, login.Principal, run.ID, "running"); err != nil {
		t.Fatalf("start authorized run: %v", err)
	}
	started, err := loadRun(ctx, store, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if started.Status != "running" || started.Version != 3 {
		t.Fatalf("started run = status %q version %d", started.Status, started.Version)
	}
	if events := transitionAudits(ctx, store, run.ID); len(events) != 2 {
		t.Fatalf("complete transition audits = %#v", events)
	}
}

func loadRun(ctx context.Context, store *sqlite.Store, id string) (domain.ProcessRun, error) {
	var run domain.ProcessRun
	err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		var err error
		run, err = store.GetRun(ctx, tx, id)
		return err
	})
	return run, err
}

func transitionAudits(ctx context.Context, store *sqlite.Store, runID string) []repository.AuditRecord {
	var records []repository.AuditRecord
	_ = store.ReadOnly(ctx, func(tx repository.Tx) error {
		all, err := store.ListForObject(ctx, tx, "process_run", runID, 20)
		if err != nil {
			return err
		}
		for _, record := range all {
			if record.Action == "process_run.transition" {
				records = append(records, record)
			}
		}
		return nil
	})
	return records
}
