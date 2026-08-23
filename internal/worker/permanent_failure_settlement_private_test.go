package worker

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/storage/sqlite"
)

type jobSnapshot struct {
	status string
	owner  string
	last   string
}

func TestPermanentWorkerFailureIsDeadLetteredWithoutRetry(t *testing.T) {
	t.Run("permanent conflict is terminal", func(t *testing.T) {
		ctx, store := newPrivateWorkerStore(t)
		now := time.Now().UTC().Add(-time.Minute)
		insertPrivateLot(t, ctx, store, "lot-processing", "processing", now)
		enqueuePrivateJob(t, ctx, store, repository.Job{
			ID: "job-processing", Kind: "quality.release", AggregateID: "lot-processing",
			Payload: `{"lot_id":"lot-processing"}`, MaxAttempts: 4,
			AvailableAt: now, CreatedAt: now, UpdatedAt: now,
		})
		runner := privateRunner(store, QualityReleaseHandler(store))

		runner.process(ctx, now)
		snapshot := snapshotPrivateJob(t, ctx, store, "job-processing")
		if snapshot.status != "dead" {
			t.Fatalf("permanent conflict status = %q, want dead", snapshot.status)
		}
		if snapshot.owner != "" {
			t.Fatalf("dead job owner = %q, want empty", snapshot.owner)
		}
		if !strings.Contains(snapshot.last, "conflict") {
			t.Fatalf("dead job cause = %q, want conflict cause", snapshot.last)
		}
		if _, err := store.Claim(ctx, "later-worker", []string{"quality.release"}, now.Add(2*time.Minute), time.Minute); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("dead job was claimable again: %v", err)
		}
	})

	t.Run("temporary failure remains retryable", func(t *testing.T) {
		ctx, store := newPrivateWorkerStore(t)
		now := time.Now().UTC().Add(-time.Minute)
		enqueuePrivateJob(t, ctx, store, repository.Job{
			ID: "job-temporary", Kind: "quality.release", AggregateID: "lot-temporary",
			Payload: `{}`, MaxAttempts: 2, AvailableAt: now, CreatedAt: now, UpdatedAt: now,
		})
		runner := privateRunner(store, func(context.Context, repository.Job) error {
			return &domain.RetryableError{Operation: "load quality release", Cause: errors.New("database unavailable")}
		})

		runner.process(ctx, now)
		snapshot := snapshotPrivateJob(t, ctx, store, "job-temporary")
		if snapshot.status != "retry" || snapshot.owner != "" {
			t.Fatalf("temporary failure snapshot = %+v, want retry without owner", snapshot)
		}
		job, err := store.Claim(ctx, "later-worker", []string{"quality.release"}, now.Add(2*time.Minute), time.Minute)
		if err != nil {
			t.Fatalf("retryable job was not claimable: %v", err)
		}
		if job.ID != "job-temporary" {
			t.Fatalf("claimed retry job = %q, want job-temporary", job.ID)
		}
	})

	t.Run("eligible lot completes once", func(t *testing.T) {
		ctx, store := newPrivateWorkerStore(t)
		now := time.Now().UTC().Add(-time.Minute)
		insertPrivateLot(t, ctx, store, "lot-registered", "registered", now)
		enqueuePrivateJob(t, ctx, store, repository.Job{
			ID: "job-valid", Kind: "quality.release", AggregateID: "lot-registered",
			Payload: `{"lot_id":"lot-registered"}`, MaxAttempts: 2,
			AvailableAt: now, CreatedAt: now, UpdatedAt: now,
		})
		runner := privateRunner(store, QualityReleaseHandler(store))

		runner.process(ctx, now)
		snapshot := snapshotPrivateJob(t, ctx, store, "job-valid")
		if snapshot.status != "completed" || snapshot.owner != "" {
			t.Fatalf("successful release snapshot = %+v, want completed without owner", snapshot)
		}
		var lot domain.MaterialLot
		if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
			var err error
			lot, err = store.GetLot(ctx, tx, "lot-registered")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if lot.Status != "released" {
			t.Fatalf("released lot status = %q, want released", lot.Status)
		}
		if _, err := store.Claim(ctx, "later-worker", []string{"quality.release"}, now.Add(2*time.Minute), time.Minute); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("completed job was claimable again: %v", err)
		}
	})
}

func newPrivateWorkerStore(t *testing.T) (context.Context, *sqlite.Store) {
	t.Helper()
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "worker.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.EnsureFacility(ctx, "facility-1", "SX-WORKER", "Quality plant", "smelter", "Asia/Shanghai", time.Now().UTC().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	return ctx, store
}

func insertPrivateLot(t *testing.T, ctx context.Context, store *sqlite.Store, id, status string, now time.Time) {
	t.Helper()
	lot, err := domain.NewMaterialLot(id, "facility-1", id, "nickel", 100, now)
	if err != nil {
		t.Fatal(err)
	}
	lot.Status = status
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error { return store.CreateLot(ctx, tx, lot) }); err != nil {
		t.Fatal(err)
	}
}

func enqueuePrivateJob(t *testing.T, ctx context.Context, store *sqlite.Store, job repository.Job) {
	t.Helper()
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error { return store.Enqueue(ctx, tx, job) }); err != nil {
		t.Fatal(err)
	}
}

func privateRunner(store *sqlite.Store, handler Handler) *Runner {
	runner, err := New(store, map[string]Handler{"quality.release": handler}, slog.Default(), "worker-1", []string{"quality.release"}, time.Second, 5*time.Second, 4)
	if err != nil {
		panic(err)
	}
	return runner
}

func snapshotPrivateJob(t *testing.T, ctx context.Context, store *sqlite.Store, id string) jobSnapshot {
	t.Helper()
	var snapshot jobSnapshot
	if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT status,COALESCE(lease_owner,''),COALESCE(last_error,'') FROM outbox_jobs WHERE id=?`, id).Scan(&snapshot.status, &snapshot.owner, &snapshot.last)
	}); err != nil {
		t.Fatal(err)
	}
	return snapshot
}
