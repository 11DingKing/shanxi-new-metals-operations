package worker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/storage/sqlite"
)

func TestStaleWorkerCannotSettleReassignedQualityRelease(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "quality-release.db")
	store, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	completeState := runReassignedJob(t, ctx, store, nil)
	if completeState.status != "leased" || completeState.owner != "worker-b" {
		t.Fatalf("late success changed reassigned job: status=%q owner=%q", completeState.status, completeState.owner)
	}

	retryState := runReassignedJob(t, ctx, store, errors.New("temporary release failure"))
	if retryState.status != "leased" || retryState.owner != "worker-b" {
		t.Fatalf("late retry changed reassigned job: status=%q owner=%q", retryState.status, retryState.owner)
	}

	now := time.Now().UTC()
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		return store.Enqueue(ctx, tx, repository.Job{
			ID:          "job-current-owner",
			Kind:        "quality.release",
			AggregateID: "lot-current-owner",
			Payload:     `{}`,
			MaxAttempts: 2,
			AvailableAt: now,
			CreatedAt:   now,
			UpdatedAt:   now,
		})
	}); err != nil {
		t.Fatal(err)
	}
	normalDone := make(chan struct{})
	normal, err := New(store, map[string]Handler{
		"quality.release": func(context.Context, repository.Job) error {
			close(normalDone)
			return nil
		},
	}, slog.Default(), "worker-current", []string{"quality.release"}, time.Millisecond, 50*time.Millisecond, 2)
	if err != nil {
		t.Fatal(err)
	}
	go normal.process(ctx, now)
	select {
	case <-normalDone:
	case <-time.After(time.Second):
		t.Fatal("current owner handler did not run")
	}
	state := readJobState(t, ctx, store, "job-current-owner")
	if state.status != "completed" || state.owner != "" {
		t.Fatalf("current owner could not complete: status=%q owner=%q", state.status, state.owner)
	}
}

type jobState struct {
	status string
	owner  string
}

func runReassignedJob(t *testing.T, ctx context.Context, store *sqlite.Store, handlerErr error) jobState {
	t.Helper()
	now := time.Now().UTC()
	jobID := fmt.Sprintf("job-%d", now.UnixNano())
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		return store.Enqueue(ctx, tx, repository.Job{
			ID:          jobID,
			Kind:        "quality.release",
			AggregateID: "lot-" + jobID,
			Payload:     `{}`,
			MaxAttempts: 3,
			AvailableAt: now,
			CreatedAt:   now,
			UpdatedAt:   now,
		})
	}); err != nil {
		t.Fatal(err)
	}

	aClaimed, bClaimed := make(chan struct{}), make(chan struct{})
	aRelease, bRelease := make(chan struct{}), make(chan struct{})
	var releaseAOnce, releaseBOnce sync.Once
	releaseA := func() { releaseAOnce.Do(func() { close(aRelease) }) }
	releaseB := func() { releaseBOnce.Do(func() { close(bRelease) }) }
	aDone, bDone := make(chan struct{}), make(chan struct{})
	defer func() {
		releaseA()
		releaseB()
		<-aDone
		<-bDone
	}()
	a, err := New(store, map[string]Handler{
		"quality.release": func(context.Context, repository.Job) error {
			close(aClaimed)
			<-aRelease
			return handlerErr
		},
	}, slog.Default(), "worker-a", []string{"quality.release"}, time.Millisecond, 50*time.Millisecond, 2)
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(store, map[string]Handler{
		"quality.release": func(context.Context, repository.Job) error {
			close(bClaimed)
			<-bRelease
			return nil
		},
	}, slog.Default(), "worker-b", []string{"quality.release"}, time.Millisecond, 50*time.Millisecond, 2)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		a.process(ctx, now)
		close(aDone)
	}()
	select {
	case <-aClaimed:
	case <-time.After(time.Second):
		t.Fatal("worker A did not claim the release job")
	}

	handoff := now.Add(100 * time.Millisecond)
	if recovered, err := store.RecoverExpired(ctx, handoff); err != nil || recovered != 1 {
		t.Fatalf("recover expired jobs: count=%d err=%v", recovered, err)
	}
	go func() {
		b.process(ctx, handoff)
		close(bDone)
	}()
	select {
	case <-bClaimed:
	case <-time.After(time.Second):
		t.Fatal("worker B did not claim the recovered release job")
	}

	releaseA()
	<-aDone
	return readJobState(t, ctx, store, jobID)
}

func readJobState(t *testing.T, ctx context.Context, store *sqlite.Store, id string) jobState {
	t.Helper()
	var state jobState
	var owner sql.NullString
	if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT status,lease_owner FROM outbox_jobs WHERE id=?`, id).Scan(&state.status, &owner)
	}); err != nil {
		t.Fatal(err)
	}
	if owner.Valid {
		state.owner = owner.String
	}
	return state
}
