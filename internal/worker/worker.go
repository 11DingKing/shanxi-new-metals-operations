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
func (r *Runner) Run(ctx context.Context) {
	ticker := time.NewTicker(r.poll)
	defer ticker.Stop()
	_ = r.recover(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			r.process(ctx, now)
		}
	}
}
func (r *Runner) recover(ctx context.Context) error {
	count, err := r.store.RecoverExpired(ctx, time.Now().UTC())
	if err == nil && count > 0 {
		r.logger.Info("recovered expired jobs", "count", count)
	}
	return err
}
func (r *Runner) process(ctx context.Context, now time.Time) {
	job, err := r.store.Claim(ctx, r.owner, r.kinds, now, r.lease)
	if err != nil {
		if !errors.Is(err, domain.ErrNotFound) {
			r.logger.Warn("claim worker job failed", "error", err)
		}
		return
	}
	handler, ok := r.handlers[job.Kind]
	if !ok {
		_ = r.store.Retry(ctx, job.ID, r.owner, fmt.Errorf("no handler for %s", job.Kind), now, time.Second)
		return
	}
	jobCtx, cancel := context.WithTimeout(ctx, r.lease)
	defer cancel()
	if err := handler(jobCtx, job); err != nil {
		delay := backoff(job.Attempt)
		if errors.Is(err, domain.ErrConflict) || errors.Is(err, domain.ErrInvalid) {
			if retryErr := r.store.Retry(ctx, job.ID, r.owner, err, now, delay); retryErr != nil {
				r.logger.Error("record permanent worker failure", "error", retryErr)
			}
			return
		}
		if retryErr := r.store.Retry(ctx, job.ID, r.owner, err, now, delay); retryErr != nil {
			r.logger.Error("record worker failure", "error", retryErr)
		}
		return
	}
	if err := r.store.Complete(ctx, job.ID, r.owner, now); err != nil {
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
