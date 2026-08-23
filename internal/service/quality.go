package service

import (
	"context"
	"fmt"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/clock"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/idgen"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
)

type QualityStore interface {
	repository.Transactor
	CreateSample(context.Context, repository.Tx, repository.QualitySample) error
	GetSample(context.Context, repository.Tx, string) (repository.QualitySample, error)
	AddResult(context.Context, repository.Tx, repository.QualityResult) error
	ResultSummary(context.Context, repository.Tx, string) (int64, int64, error)
	FinalizeSample(context.Context, repository.Tx, string, string, int64) error
	AdvanceSampleToTesting(context.Context, string, int64) error
	Append(context.Context, repository.Tx, repository.AuditRecord) error
	Enqueue(context.Context, repository.Tx, repository.Job) error
}

type QualitySample = repository.QualitySample
type QualityResult = repository.QualityResult

type QualityService struct {
	store       QualityStore
	ids         idgen.Generator
	clock       clock.Clock
	maxAttempts int
}

func NewQuality(store QualityStore, ids idgen.Generator, current clock.Clock, maxAttempts int) (*QualityService, error) {
	if store == nil || ids == nil || current == nil || maxAttempts < 1 {
		return nil, fmt.Errorf("quality dependencies are required")
	}
	return &QualityService{store: store, ids: ids, clock: current, maxAttempts: maxAttempts}, nil
}

func (s *QualityService) Collect(ctx context.Context, p domain.Principal, lotID, sampleCode, spec string) (QualitySample, error) {
	if err := p.Require(domain.RoleQualityEngineer, domain.RoleOperator); err != nil {
		return QualitySample{}, err
	}
	now := s.clock.Now()
	id, err := s.ids.New("smp")
	if err != nil {
		return QualitySample{}, err
	}
	sample := QualitySample{ID: id, LotID: lotID, SampleCode: sampleCode, SpecificationCode: spec, Status: "collected", Version: 1, CreatedAt: now, UpdatedAt: now}
	err = s.store.WithinTransaction(ctx, func(tx repository.Tx) error { return s.store.CreateSample(ctx, tx, sample) })
	return sample, err
}

func (s *QualityService) RecordResult(ctx context.Context, p domain.Principal, sampleID, metric string, value int64, min, max *int64) (QualityResult, error) {
	if err := p.Require(domain.RoleQualityEngineer); err != nil {
		return QualityResult{}, err
	}
	now := s.clock.Now()
	id, err := s.ids.New("qrs")
	if err != nil {
		return QualityResult{}, err
	}
	passed := (min == nil || value >= *min) && (max == nil || value <= *max)
	result := QualityResult{ID: id, SampleID: sampleID, Metric: metric, TesterID: p.UserID, ValueMicrounits: value, MinimumMicrounits: min, MaximumMicrounits: max, Passed: passed, TestedAt: now}
	var sample QualitySample
	err = s.store.ReadOnly(ctx, func(tx repository.Tx) error {
		var err error
		sample, err = s.store.GetSample(ctx, tx, sampleID)
		if err != nil {
			return err
		}
		if sample.Status != "collected" && sample.Status != "testing" {
			return fmt.Errorf("%w: sample is %s", domain.ErrConflict, sample.Status)
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	if sample.Status == "collected" {
		if err := s.store.AdvanceSampleToTesting(ctx, sampleID, sample.Version); err != nil {
			return result, err
		}
	}
	err = s.store.WithinTransaction(ctx, func(tx repository.Tx) error {
		sample, err := s.store.GetSample(ctx, tx, sampleID)
		if err != nil {
			return err
		}
		if sample.Status != "testing" {
			return fmt.Errorf("%w: sample is %s", domain.ErrConflict, sample.Status)
		}
		return s.store.AddResult(ctx, tx, result)
	})
	return result, err
}

func (s *QualityService) Finalize(ctx context.Context, p domain.Principal, sampleID string) error {
	if err := p.Require(domain.RoleQualityEngineer); err != nil {
		return err
	}
	now := s.clock.Now()
	return s.store.WithinTransaction(ctx, func(tx repository.Tx) error {
		sample, err := s.store.GetSample(ctx, tx, sampleID)
		if err != nil {
			return err
		}
		if sample.Status != "testing" {
			return fmt.Errorf("%w: sample is not testing", domain.ErrConflict)
		}
		total, failed, err := s.store.ResultSummary(ctx, tx, sampleID)
		if err != nil {
			return err
		}
		if total == 0 {
			return fmt.Errorf("%w: a sample cannot finalize without results", domain.ErrConflict)
		}
		status := "passed"
		if failed > 0 {
			status = "failed"
		}
		jobID, _ := s.ids.New("job")
		if err := s.store.FinalizeSample(ctx, tx, sampleID, status, sample.Version); err != nil {
			return err
		}
		if status == "failed" {
			return nil
		}
		return s.store.Enqueue(ctx, tx, repository.Job{ID: jobID, Kind: "quality.release", AggregateID: sample.LotID, Payload: `{"sample_id":"` + sampleID + `","lot_id":"` + sample.LotID + `"}`, MaxAttempts: s.maxAttempts, AvailableAt: now, CreatedAt: now, UpdatedAt: now})
	})
}
