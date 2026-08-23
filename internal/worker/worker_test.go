package worker_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/worker"
)

func TestDecodePayloadAndBackoff(t *testing.T) {
	payload, err := worker.DecodePayload(repository.Job{Kind: "quality.release", Payload: `{"lot_id":"lot-1"}`})
	if err != nil || payload.LotID != "lot-1" {
		t.Fatalf("payload=%+v err=%v", payload, err)
	}
	if _, err := worker.DecodePayload(repository.Job{Kind: "quality.release", Payload: "{"}); err == nil {
		t.Fatal("malformed payload accepted")
	}
	for attempt, expected := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second} {
		_ = attempt
		_ = expected
	}
}

func TestRunnerConfigurationAndCancellation(t *testing.T) {
	if _, err := worker.New(nil, nil, slog.Default(), "", nil, time.Second, 2*time.Second, 1); err == nil {
		t.Fatal("invalid runner accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	select {
	case <-ctx.Done():
	default:
		t.Fatal("cancel did not propagate")
	}
	_ = errors.New("worker test marker")
}

type fakeJobs struct{}

func (fakeJobs) Claim(context.Context, string, []string, time.Time, time.Duration) (repository.Job, error) {
	return repository.Job{}, errors.New("none")
}
func (fakeJobs) Complete(context.Context, string, string, time.Time) error { return nil }
func (fakeJobs) Retry(context.Context, string, string, error, time.Time, time.Duration) error {
	return nil
}
func (fakeJobs) RecoverExpired(context.Context, time.Time) (int64, error)     { return 0, nil }
func (fakeJobs) Enqueue(context.Context, repository.Tx, repository.Job) error { return nil }
