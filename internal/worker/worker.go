package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
)

type JobStore interface {
	repository.JobRepository
	RecoverExpired(context.Context, time.Time) (int64, error)
}
type Handler func(context.Context, repository.Job) error

type Runner struct {
	store       JobStore
	handlers    map[string]Handler
	logger      *slog.Logger
	owner       string
	kinds       []string
	poll, lease time.Duration
	maxAttempts int
}

func New(store JobStore, handlers map[string]Handler, logger *slog.Logger, owner string, kinds []string, poll, lease time.Duration, maxAttempts int) (*Runner, error) {
	if store == nil || len(handlers) == 0 || owner == "" || len(kinds) == 0 || poll <= 0 || lease <= poll || maxAttempts < 1 {
		return nil, fmt.Errorf("invalid worker configuration")
	}
	return &Runner{store: store, handlers: handlers, logger: logger, owner: owner, kinds: kinds, poll: poll, lease: lease, maxAttempts: maxAttempts}, nil
}
// settlementTimeout bounds the bookkeeping that runs after a handler returns
// (recording a retry or marking completion). It is deliberately independent of
// the lease so that a handler which exhausts the lease still has a live
// context to settle its outcome; otherwise the job would stay leased, never
// enter backoff, and never be reclaimable by a later poll.
const settlementTimeout = 10 * time.Second

func (r *Runner) Run(ctx context.Context) {
	ticker := time.NewTicker(r.poll)
	defer ticker.Stop()
	_ = r.recover(ctx, time.Now().UTC())
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			r.recover(ctx, now)
			r.process(ctx, now)
		}
	}
}
func (r *Runner) recover(ctx context.Context, now time.Time) error {
	count, err := r.store.RecoverExpired(ctx, now)
	if err != nil {
		r.logger.Warn("recover expired jobs failed", "error", err)
		return err
	}
	if count > 0 {
		r.logger.Info("recovered expired jobs", "count", count)
	}
	return nil
}
func (r *Runner) process(ctx context.Context, now time.Time) {
	job, err := r.store.Claim(ctx, r.owner, r.kinds, now, r.lease)
	if err != nil {
		if !errors.Is(err, domain.ErrNotFound) {
			r.logger.Warn("claim worker job failed", "error", err)
		}
		return
	}
	settlementCtx, settleCancel := context.WithTimeout(ctx, settlementTimeout)
	defer settleCancel()
	handler, ok := r.handlers[job.Kind]
	if !ok {
		if retryErr := r.store.Retry(settlementCtx, job.ID, r.owner, fmt.Errorf("no handler for %s", job.Kind), now, time.Second); retryErr != nil {
			r.logger.Error("record worker failure", "error", retryErr)
		}
		return
	}
	jobCtx, cancel := context.WithTimeout(ctx, r.lease)
	defer cancel()
	if err := handler(jobCtx, job); err != nil {
		delay := backoff(job.Attempt)
		if retryErr := r.store.Retry(settlementCtx, job.ID, r.owner, err, now, delay); retryErr != nil {
			r.logger.Error("record worker failure", "error", retryErr)
		}
		return
	}
	if err := r.store.Complete(settlementCtx, job.ID, r.owner, now); err != nil {
		r.logger.Error("complete worker job failed", "error", err)
	}
}
func backoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 8 {
		attempt = 8
	}
	return time.Duration(1<<(attempt-1)) * time.Second
}

type Payload struct {
	LotID    string `json:"lot_id"`
	SampleID string `json:"sample_id"`
}

func DecodePayload(job repository.Job) (Payload, error) {
	var payload Payload
	if err := json.Unmarshal([]byte(job.Payload), &payload); err != nil {
		return Payload{}, fmt.Errorf("decode %s payload: %w", job.Kind, err)
	}
	return payload, nil
}

type Group struct{ wg sync.WaitGroup }

func (g *Group) Go(fn func()) { g.wg.Add(1); go func() { defer g.wg.Done(); fn() }() }
func (g *Group) Wait()        { g.wg.Wait() }
