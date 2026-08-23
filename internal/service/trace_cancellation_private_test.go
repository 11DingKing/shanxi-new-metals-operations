package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/service"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/storage/sqlite"
)

func TestCanceledTraceRequestStopsBeforeCompletingRead(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Date(2026, 8, 23, 10, 0, 0, 0, time.UTC)
	if err := store.EnsureFacility(ctx, "facility-trace", "TRACE-1", "Trace facility", "smelter", "Asia/Shanghai", now); err != nil {
		t.Fatal(err)
	}
	lot, err := domain.NewMaterialLot("lot-trace", "facility-trace", "LOT-TRACE", "magnesium", 1000, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		if err := store.CreateLot(ctx, tx, lot); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO process_runs(id,facility_id,code,process_kind,status,idempotency_key,quantity_microunits,purity_ppm,version,metadata_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, "run-trace", "facility-trace", "RUN-TRACE", "trace", "completed", "idem-trace", 1000, 900000, 1, "{}", now.UnixMilli(), now.UnixMilli()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO lot_outputs(run_id,lot_id,quantity_microunits,sequence_no,created_at) VALUES(?,?,?,?,?)`, "run-trace", lot.ID, lot.QuantityMicrounits, 1, now.UnixMilli())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	trace, err := service.NewTrace(store)
	if err != nil {
		t.Fatal(err)
	}
	principal := domain.Principal{UserID: "auditor-1", Role: domain.RoleChainAuditor}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := trace.Resolve(canceled, principal, lot.ID, 4); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled trace returned %v", err)
	}
	result, err := trace.Resolve(ctx, principal, lot.ID, 4)
	if err != nil {
		t.Fatalf("live trace failed: %v", err)
	}
	if len(result.Nodes) != 1 || result.Nodes[0].Lot.ID != lot.ID {
		t.Fatalf("live trace nodes = %+v", result.Nodes)
	}
}
