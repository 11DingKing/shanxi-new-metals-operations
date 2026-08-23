package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/clock"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/idgen"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/observability"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/storage/sqlite"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/worker"
)

type completionTestIDs struct{ next map[string]int }

func (g *completionTestIDs) New(prefix string) (string, error) {
	if g.next == nil {
		g.next = make(map[string]int)
	}
	g.next[prefix]++
	return fmt.Sprintf("%s-%d", prefix, g.next[prefix]), nil
}

var _ idgen.Generator = (*completionTestIDs)(nil)

func TestCompletionConflictLeavesRunRetryableAndGenealogyPublishable(t *testing.T) {
	ctx := observability.WithRequestID(context.Background(), "request-1")
	now := time.Date(2026, 8, 23, 10, 0, 0, 0, time.UTC)
	clockNow := clock.NewFixed(now)
	store, err := sqlite.Open(ctx, t.TempDir()+"/operations.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.EnsureFacility(ctx, "facility-1", "SX-1", "Smelter", "smelter", "Asia/Shanghai", now); err != nil {
		t.Fatal(err)
	}
	input, err := domain.NewMaterialLot("input-1", "facility-1", "INPUT-1", "steel", 100, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		return store.CreateLot(ctx, tx, input)
	}); err != nil {
		t.Fatal(err)
	}

	runs, err := NewRuns(store, &completionTestIDs{}, clockNow, 3)
	if err != nil {
		t.Fatal(err)
	}
	operator := domain.Principal{UserID: "operator-1", Role: domain.RoleOperator}
	run, err := runs.Plan(ctx, operator, PlanRunInput{
		FacilityID: "facility-1", Code: "RUN-1", ProcessKind: "steel", IdempotencyKey: "plan-1",
		Inputs: []RunInput{{LotID: input.ID, QuantityMicrounits: 100}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if run, err = runs.Transition(ctx, operator, run.ID, "authorized"); err != nil {
		t.Fatal(err)
	}
	if run, err = runs.Transition(ctx, operator, run.ID, "running"); err != nil {
		t.Fatal(err)
	}
	if run, err = runs.Transition(ctx, operator, run.ID, "quality_hold"); err != nil {
		t.Fatal(err)
	}
	// The running workflow has already handed the reserved input to the process;
	// the lot is released back to its normal consumable state before completion.
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE material_lots SET status='released',version=version+1,updated_at=? WHERE id=?`, now.UnixMilli(), input.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		return store.Enqueue(ctx, tx, repository.Job{ID: "job-1", Kind: "genealogy.project", AggregateID: "fixture", Payload: `{}`, MaxAttempts: 3, AvailableAt: now, CreatedAt: now, UpdatedAt: now})
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := runs.Complete(ctx, operator, run.ID, CompleteRunInput{OutputCode: "OUT-1", OutputMaterialType: "steel", OutputQuantityMicrounits: 90, LossMicrounits: 10}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("completion error = %v, want outbox conflict", err)
	}
	var afterFailure domain.ProcessRun
	if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		var err error
		afterFailure, err = store.GetRun(ctx, tx, run.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if afterFailure.Status != "quality_hold" {
		t.Fatalf("run status after failed publication = %s, want quality_hold", afterFailure.Status)
	}
	var afterFailureLot domain.MaterialLot
	if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		var err error
		afterFailureLot, err = store.GetLot(ctx, tx, input.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if afterFailureLot.Status != "released" || afterFailureLot.QuantityMicrounits != 100 {
		t.Fatalf("input lot after failed publication = status %s quantity %d, want released/100", afterFailureLot.Status, afterFailureLot.QuantityMicrounits)
	}
	if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		if _, err := store.GetLot(ctx, tx, "lot-1"); !errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("output lot after failed publication = %v, want not found", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	counts, err := store.Counts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if counts["outbox_jobs"] != 1 {
		t.Fatalf("outbox jobs after failed publication = %d, want conflicting fixture only", counts["outbox_jobs"])
	}

	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM outbox_jobs WHERE id=?`, "job-1")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	output, err := runs.Complete(ctx, operator, run.ID, CompleteRunInput{OutputCode: "OUT-1", OutputMaterialType: "steel", OutputQuantityMicrounits: 90, LossMicrounits: 10})
	if err != nil {
		t.Fatal(err)
	}
	if output.Status != "registered" || output.QuantityMicrounits != 90 {
		t.Fatalf("successful output = status %s quantity %d, want registered/90", output.Status, output.QuantityMicrounits)
	}
	var consumed domain.MaterialLot
	if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		var err error
		consumed, err = store.GetLot(ctx, tx, input.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if consumed.Status != "consumed" || consumed.QuantityMicrounits != 0 {
		t.Fatalf("input lot after retry = status %s quantity %d, want consumed/0", consumed.Status, consumed.QuantityMicrounits)
	}
	job, err := store.Claim(ctx, "worker-1", []string{"genealogy.project"}, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if job.AggregateID != output.ID {
		t.Fatalf("genealogy job aggregate = %s, want %s", job.AggregateID, output.ID)
	}
	if err := worker.GenealogyHandler(store)(ctx, job); err != nil {
		t.Fatalf("genealogy handler: %v", err)
	}
}
