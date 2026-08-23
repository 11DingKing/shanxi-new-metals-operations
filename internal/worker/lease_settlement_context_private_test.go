package worker

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
	storesqlite "github.com/11DingKing/shanxi-new-metals-operations/internal/storage/sqlite"
)

func TestCanceledHandlerContextStillReleasesJobLease(t *testing.T) {
	ctx := context.Background()
	store, err := storesqlite.Open(ctx, filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := enqueueLeaseTestJob(ctx, store, repository.Job{
		ID: "retry-after-cancel", Kind: "quality.release", AggregateID: "lot-1", Payload: "{}",
		MaxAttempts: 3, AvailableAt: now, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("enqueue retry job: %v", err)
	}
	runner, err := New(store, map[string]Handler{
		"quality.release": func(handlerCtx context.Context, _ repository.Job) error {
			<-handlerCtx.Done()
			return errors.New("temporary release failure")
		},
	}, slog.Default(), "worker-a", []string{"quality.release"}, time.Millisecond, 10*time.Millisecond, 3)
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}
	runner.process(ctx, now)
	status, owner, attempt := readLeaseState(t, ctx, store, "retry-after-cancel")
	if status != "retry" || owner != "" || attempt != 1 {
		t.Fatalf("retry settlement status=%q owner=%q attempt=%d, want retry with no owner and one attempt", status, owner, attempt)
	}
	claimed, err := store.Claim(ctx, "worker-b", []string{"quality.release"}, now.Add(2*time.Second), time.Second)
	if err != nil {
		t.Fatalf("retry job was not claimable after settlement: %v", err)
	}
	if claimed.ID != "retry-after-cancel" {
		t.Fatalf("claimed unexpected job %q", claimed.ID)
	}

	completedID := "complete-after-cancel"
	if err := enqueueLeaseTestJob(ctx, store, repository.Job{
		ID: completedID, Kind: "quality.release", AggregateID: "lot-2", Payload: "{}",
		MaxAttempts: 3, AvailableAt: now, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("enqueue completion job: %v", err)
	}
	runner.handlers["quality.release"] = func(handlerCtx context.Context, _ repository.Job) error {
		<-handlerCtx.Done()
		return nil
	}
	runner.process(ctx, now)
	status, owner, attempt = readLeaseState(t, ctx, store, completedID)
	if status != "completed" || owner != "" || attempt != 1 {
		t.Fatalf("completion settlement status=%q owner=%q attempt=%d, want completed with no owner and one attempt", status, owner, attempt)
	}
}

func enqueueLeaseTestJob(ctx context.Context, store *storesqlite.Store, job repository.Job) error {
	return store.WithinTransaction(ctx, func(tx repository.Tx) error {
		return store.Enqueue(ctx, tx, job)
	})
}

func readLeaseState(t *testing.T, ctx context.Context, store *storesqlite.Store, id string) (status, owner string, attempt int) {
	t.Helper()
	err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		return tx.QueryRowContext(ctx, "SELECT status, COALESCE(lease_owner, ''), attempt FROM outbox_jobs WHERE id=?", id).Scan(&status, &owner, &attempt)
	})
	if err != nil {
		t.Fatalf("read job %s: %v", id, err)
	}
	return status, owner, attempt
}
