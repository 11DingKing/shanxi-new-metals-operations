package service_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/clock"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/observability"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/service"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/storage/sqlite"
)

type qualityResultIDs struct {
	resultNumber int
}

func (g *qualityResultIDs) New(prefix string) (string, error) {
	switch prefix {
	case "lot":
		return "lot-quality-1", nil
	case "aud":
		return "audit-quality-1", nil
	case "smp":
		return "sample-quality-1", nil
	case "qrs":
		g.resultNumber++
		if g.resultNumber == 1 {
			return "result-conflict", nil
		}
		return "result-retry", nil
	case "job":
		return "job-quality-1", nil
	default:
		return "", fmt.Errorf("unexpected id prefix %q", prefix)
	}
}

func TestFailedFirstQualityResultDoesNotAdvanceSample(t *testing.T) {
	ctx := observability.WithRequestID(context.Background(), "quality-test-request")
	now := time.Date(2026, 8, 24, 3, 0, 0, 0, time.UTC)
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.EnsureFacility(ctx, "facility-quality-1", "FQ-1", "Quality Facility", "plant", "UTC", now); err != nil {
		t.Fatal(err)
	}
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO users(id,username,password_hash,display_name,role,active,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`, "quality-user-1", "quality-user", "test-hash", "Quality User", string(domain.RoleQualityEngineer), 1, now.UnixMilli(), now.UnixMilli())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	ids := &qualityResultIDs{}
	current := clock.NewFixed(now)
	principal := domain.Principal{UserID: "quality-user-1", Role: domain.RoleQualityEngineer}
	lots, err := service.NewLots(store, ids, current)
	if err != nil {
		t.Fatal(err)
	}
	lot, err := lots.Register(ctx, principal, service.RegisterLotInput{FacilityID: "facility-quality-1", Code: "LOT-Q-1", MaterialType: "magnesium", QuantityMicrounits: 100, PurityPPM: 990000})
	if err != nil {
		t.Fatal(err)
	}
	quality, err := service.NewQuality(store, ids, current, 3)
	if err != nil {
		t.Fatal(err)
	}
	sample, err := quality.Collect(ctx, principal, lot.ID, "SAMPLE-Q-1", "SPEC-Q-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		if err := store.CreateSample(ctx, tx, repository.QualitySample{ID: "collision-sample", LotID: lot.ID, SampleCode: "SAMPLE-COLLISION", SpecificationCode: "SPEC-Q-1", Status: "collected", Version: 1, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		return store.AddResult(ctx, tx, repository.QualityResult{ID: "result-conflict", SampleID: "collision-sample", Metric: "purity", ValueMicrounits: 990000, Passed: true, TesterID: principal.UserID, TestedAt: now})
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := quality.RecordResult(ctx, principal, sample.ID, "purity", 990000, nil, nil); err == nil {
		t.Fatal("conflicting first result unexpectedly succeeded")
	} else {
		var conflict *domain.ConflictError
		if !errors.As(err, &conflict) {
			t.Fatalf("first result error=%T %v, want conflict", err, err)
		}
	}

	readSample := func() repository.QualitySample {
		var got repository.QualitySample
		if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
			var err error
			got, err = store.GetSample(ctx, tx, sample.ID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return got
	}
	readSummary := func() (int64, int64) {
		var total, failed int64
		if err := store.ReadOnly(ctx, func(tx repository.Tx) error {
			var err error
			total, failed, err = store.ResultSummary(ctx, tx, sample.ID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return total, failed
	}
	state := readSample()
	if state.Status != "collected" {
		t.Fatalf("failed first result changed sample status to %q", state.Status)
	}
	if total, failed := readSummary(); total != 0 || failed != 0 {
		t.Fatalf("result summary after conflict=(%d,%d), want no result for the target sample", total, failed)
	}
	if err := quality.Finalize(ctx, principal, sample.ID); err == nil {
		t.Fatal("sample with no usable first result finalized")
	}

	if err := store.WithinTransaction(ctx, func(tx repository.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM quality_results WHERE id=?`, "result-conflict")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := quality.RecordResult(ctx, principal, sample.ID, "purity", 990000, nil, nil); err != nil {
		t.Fatalf("retrying first result: %v", err)
	}
	state = readSample()
	if state.Status != "testing" {
		t.Fatalf("successful retry status=%q, want testing", state.Status)
	}
	if total, failed := readSummary(); total != 1 || failed != 0 {
		t.Fatalf("result summary after retry=(%d,%d), want one passing result", total, failed)
	}
	if err := quality.Finalize(ctx, principal, sample.ID); err != nil {
		t.Fatalf("finalizing retried quality result: %v", err)
	}
	if state = readSample(); state.Status != "passed" {
		t.Fatalf("finalized sample status=%q, want passed", state.Status)
	}
}
