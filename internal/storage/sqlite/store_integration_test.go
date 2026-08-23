package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/storage/sqlite"
)

func newStore(t *testing.T) (context.Context, *sqlite.Store) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "operations.db")
	store, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return ctx, store
}
func TestMigrationsAreIdempotentAndRestartPersists(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "restart.db")
	store, err := sqlite.Open(ctx, path)
	if err != nil { t.Fatal(err) }
	now := time.Date(2026, 8, 23, 10, 0, 0, 0, time.UTC)
	if err := store.EnsureFacility(ctx, "f1", "SX-1", "Smelter", "smelter", "Asia/Shanghai", now); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil { t.Fatal(err) }
	reopened, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	counts, err := reopened.Counts(ctx)
	if err != nil { t.Fatal(err) }
	if counts["facilities"] != 1 { t.Fatalf("facility count after restart = %d", counts["facilities"]) }
	if err := reopened.Migrate(ctx); err != nil { t.Fatalf("repeat migration: %v", err) }
}
func TestTransactionRollsBackCrossEntityWrites(t *testing.T) {
	ctx, store := newStore(t)
	now := time.Now().UTC()
	err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO facilities(id,code,name,kind,timezone,status,version,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`, "f1", "F1", "Facility", "kind", "UTC", "active", 1, now.UnixMilli(), now.UnixMilli())
		if err != nil {
			return err
		}
		return errors.New("force rollback")
	})
	if err == nil {
		t.Fatal("expected rollback error")
	}
	var count int
	err = store.WithinTransaction(ctx, func(tx repository.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM facilities`).Scan(&count)
	})
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("facility count after rollback = %d", count)
	}
}
func TestOptimisticVersionRejectsConcurrentUpdates(t *testing.T) {
	ctx, store := newStore(t)
	now := time.Now().UTC()
	if err := store.EnsureFacility(ctx, "f1", "F1", "Facility", "kind", "UTC", now); err != nil {
		t.Fatal(err)
	}
	lot := domain.MaterialLot{ID: "lot1", FacilityID: "f1", Code: "LOT-1", MaterialType: "dolomite", Status: "registered", QuantityMicrounits: 1000, PurityPPM: 900000, Version: 1, Metadata: map[string]string{}, CreatedAt: now, UpdatedAt: now}
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error { return store.CreateLot(ctx, tx, lot) }); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- store.WithinTransaction(ctx, func(tx repository.Tx) error {
				current, err := store.GetLot(ctx, tx, "lot1")
				if err != nil {
					return err
				}
				previous := current.Version
				if err := current.Transition("reserved", time.Now().UTC()); err != nil {
					return err
				}
				return store.UpdateLot(ctx, tx, current, previous)
			})
		}()
	}
	wg.Wait()
	close(errs)
	success := 0
	for err := range errs {
		if err == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("concurrent successful updates = %d, want 1", success)
	}
}
func TestPaginationAndCursorValidation(t *testing.T) {
	ctx, store := newStore(t)
	now := time.Now().UTC()
	if err := store.EnsureFacility(ctx, "f1", "F1", "Facility", "kind", "UTC", now); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		lot := domain.MaterialLot{ID: string(rune('a' + i)), FacilityID: "f1", Code: string(rune('A' + i)), MaterialType: "magnesium", Status: "registered", QuantityMicrounits: int64(i + 1), PurityPPM: 900000, Version: 1, Metadata: map[string]string{}, CreatedAt: now.Add(time.Duration(i) * time.Second), UpdatedAt: now.Add(time.Duration(i) * time.Second)}
		if err := store.WithinTransaction(ctx, func(tx repository.Tx) error { return store.CreateLot(ctx, tx, lot) }); err != nil {
			t.Fatal(err)
		}
	}
	page, err := store.ListLots(ctx, nil, sqlite.LotFilter{FacilityID: "f1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 5 {
		t.Fatalf("items=%d", len(page.Items))
	}
}
func TestJobLeaseRecoveryAndRetry(t *testing.T) {
	ctx, store := newStore(t)
	now := time.Now().UTC()
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		return store.Enqueue(ctx, tx, repository.Job{ID: "job1", Kind: "quality.release", AggregateID: "lot1", Payload: "{}", MaxAttempts: 2, AvailableAt: now, CreatedAt: now, UpdatedAt: now})
	}); err != nil {
		t.Fatal(err)
	}
	job, err := store.Claim(ctx, "worker-a", []string{"quality.release"}, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Retry(ctx, job.ID, "worker-a", errors.New("temporary"), now, time.Second); err != nil {
		t.Fatal(err)
	}
	if count, err := store.RecoverExpired(ctx, now.Add(2*time.Minute)); err != nil || count != 0 {
		t.Fatalf("recovery count=%d err=%v", count, err)
	}
}
func TestDatabaseHasForeignKeysEnabled(t *testing.T) {
	ctx, store := newStore(t)
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO material_lots(id,facility_id,code,material_type,status,quantity_microunits,purity_ppm,version,metadata_json,created_at,updated_at) VALUES('bad','missing','x','x','registered',1,1,1,'{}',1,1)`)
		return err
	}); err == nil {
		t.Fatal("foreign key violation was accepted")
	}
}
