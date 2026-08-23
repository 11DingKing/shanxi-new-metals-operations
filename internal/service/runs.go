package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/clock"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/idgen"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/observability"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
)

type concreteRunStore interface {
	repository.Transactor
	CreateRun(context.Context, repository.Tx, domain.ProcessRun, string) error
	GetRun(context.Context, repository.Tx, string) (domain.ProcessRun, error)
	GetRunByIdempotencyKey(context.Context, repository.Tx, string) (domain.ProcessRun, error)
	UpdateRun(context.Context, repository.Tx, domain.ProcessRun, int64) error
	UpdateRunCommitted(context.Context, domain.ProcessRun, int64) error
	ListRunInputs(context.Context, repository.Tx, string) ([]domain.LotInput, error)
	ReserveLot(context.Context, repository.Tx, string, string, int64, int, time.Time) error
	CompleteRun(context.Context, repository.Tx, domain.ProcessRun, domain.MaterialLot, domain.MassBalance, time.Time) error
	Append(context.Context, repository.Tx, repository.AuditRecord) error
	Enqueue(context.Context, repository.Tx, repository.Job) error
}

type RunService struct {
	store       concreteRunStore
	ids         idgen.Generator
	clock       clock.Clock
	maxAttempts int
}

func NewRuns(store concreteRunStore, ids idgen.Generator, current clock.Clock, maxAttempts int) (*RunService, error) {
	if store == nil || ids == nil || current == nil || maxAttempts < 1 {
		return nil, fmt.Errorf("invalid run dependencies")
	}
	return &RunService{store: store, ids: ids, clock: current, maxAttempts: maxAttempts}, nil
}

type RunInput struct {
	LotID              string
	QuantityMicrounits int64
}
type PlanRunInput struct {
	FacilityID, Code, ProcessKind, IdempotencyKey string
	Inputs                                        []RunInput
	Metadata                                      map[string]string
}

func (s *RunService) Plan(ctx context.Context, p domain.Principal, input PlanRunInput) (domain.ProcessRun, error) {
	if err := p.Require(domain.RoleOperator); err != nil {
		return domain.ProcessRun{}, err
	}
	if strings.TrimSpace(input.IdempotencyKey) == "" || len(input.Inputs) == 0 {
		return domain.ProcessRun{}, fmt.Errorf("%w: idempotency key and inputs are required", domain.ErrInvalid)
	}
	if existing, err := s.byKey(ctx, input.IdempotencyKey); err == nil {
		return existing, nil
	} else if !errors.Is(err, domain.ErrNotFound) {
		return domain.ProcessRun{}, err
	}
	id, err := s.ids.New("run")
	if err != nil {
		return domain.ProcessRun{}, err
	}
	now := s.clock.Now()
	run, err := domain.NewProcessRun(id, input.FacilityID, input.Code, input.ProcessKind, 0, now)
	if err != nil {
		return domain.ProcessRun{}, err
	}
	run.Metadata = cloneMap(input.Metadata)
	auditID, _ := s.ids.New("aud")
	err = s.store.WithinTransaction(ctx, func(tx repository.Tx) error {
		if err := s.store.CreateRun(ctx, tx, run, input.IdempotencyKey); err != nil {
			return err
		}
		for index, item := range input.Inputs {
			if err := s.store.ReserveLot(ctx, tx, item.LotID, run.ID, item.QuantityMicrounits, index+1, now); err != nil {
				return err
			}
		}
		return s.store.Append(ctx, tx, repository.AuditRecord{ID: auditID, ActorID: p.UserID, Action: "process_run.plan", ObjectType: "process_run", ObjectID: run.ID, Result: "success", RequestID: observability.RequestID(ctx), Detail: map[string]string{"kind": run.MaterialType}, CreatedAt: now})
	})
	if errors.Is(err, domain.ErrConflict) {
		if existing, lookupErr := s.byKey(ctx, input.IdempotencyKey); lookupErr == nil {
			return existing, nil
		}
	}
	return run, err
}
func (s *RunService) byKey(ctx context.Context, key string) (domain.ProcessRun, error) {
	var run domain.ProcessRun
	err := s.store.ReadOnly(ctx, func(tx repository.Tx) error {
		var err error
		run, err = s.store.GetRunByIdempotencyKey(ctx, tx, key)
		return err
	})
	return run, err
}
func (s *RunService) Transition(ctx context.Context, p domain.Principal, id, next string) (domain.ProcessRun, error) {
	if err := p.Require(domain.RoleOperator, domain.RoleQualityEngineer); err != nil {
		return domain.ProcessRun{}, err
	}
	var run domain.ProcessRun
	now := s.clock.Now()
	var previous int64
	err := s.store.ReadOnly(ctx, func(tx repository.Tx) error {
		current, err := s.store.GetRun(ctx, tx, id)
		if err != nil {
			return err
		}
		previous = current.Version
		if err := current.Transition(next, now); err != nil {
			return err
		}
		run = current
		return nil
	})
	if err != nil {
		return domain.ProcessRun{}, err
	}
	if err := s.store.UpdateRunCommitted(ctx, run, previous); err != nil {
		return domain.ProcessRun{}, err
	}
	auditID, _ := s.ids.New("aud")
	err = s.store.WithinTransaction(ctx, func(tx repository.Tx) error {
		return s.store.Append(ctx, tx, repository.AuditRecord{ID: auditID, ActorID: p.UserID, Action: "process_run.transition", ObjectType: "process_run", ObjectID: id, Result: "success", RequestID: observability.RequestID(ctx), Detail: map[string]string{"from": "", "to": next}, CreatedAt: now})
	})
	if err != nil {
		return domain.ProcessRun{}, err
	}
	return run, err
}

type CompleteRunInput struct {
	OutputCode, OutputMaterialType                                                 string
	OutputQuantityMicrounits, OutputPurityPPM, LossMicrounits, ToleranceMicrounits int64
}

func (s *RunService) Complete(ctx context.Context, p domain.Principal, id string, input CompleteRunInput) (domain.MaterialLot, error) {
	if err := p.Require(domain.RoleOperator, domain.RoleQualityEngineer); err != nil {
		return domain.MaterialLot{}, err
	}
	now := s.clock.Now()
	lotID, err := s.ids.New("lot")
	if err != nil {
		return domain.MaterialLot{}, err
	}
	var output domain.MaterialLot
	err = s.store.WithinTransaction(ctx, func(tx repository.Tx) error {
		run, err := s.store.GetRun(ctx, tx, id)
		if err != nil {
			return err
		}
		output, err = domain.NewMaterialLot(lotID, run.FacilityID, input.OutputCode, input.OutputMaterialType, input.OutputQuantityMicrounits, now)
		if err != nil {
			return err
		}
		output.PurityPPM = input.OutputPurityPPM
		inputs, err := s.store.ListRunInputs(ctx, tx, id)
		if err != nil {
			return err
		}
		var total int64
		for _, item := range inputs {
			total += item.QuantityMicrounits
		}
		balance := domain.MassBalance{InputMicrounits: total, OutputMicrounits: input.OutputQuantityMicrounits, LossMicrounits: input.LossMicrounits, ToleranceMicrounits: input.ToleranceMicrounits}
		if err := s.store.CompleteRun(ctx, tx, run, output, balance, now); err != nil {
			return err
		}
		jobID, _ := s.ids.New("job")
		return s.store.Enqueue(ctx, tx, repository.Job{ID: jobID, Kind: "genealogy.project", AggregateID: output.ID, Payload: `{"lot_id":"` + output.ID + `"}`, MaxAttempts: s.maxAttempts, AvailableAt: now, CreatedAt: now, UpdatedAt: now})
	})
	return output, err
}
