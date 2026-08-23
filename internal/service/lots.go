package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/clock"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/idgen"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/observability"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
	storesqlite "github.com/11DingKing/shanxi-new-metals-operations/internal/storage/sqlite"
)

type LotStore interface {
	repository.Transactor
	CreateLot(context.Context, repository.Tx, domain.MaterialLot) error
	GetLot(context.Context, repository.Tx, string) (domain.MaterialLot, error)
	ListLots(context.Context, repository.Tx, storesqlite.LotFilter) (storesqlite.LotPage, error)
	Append(context.Context, repository.Tx, repository.AuditRecord) error
	AppendCommitted(context.Context, repository.AuditRecord) error
}
type LotService struct {
	store LotStore
	ids   idgen.Generator
	clock clock.Clock
}

func NewLots(store LotStore, ids idgen.Generator, current clock.Clock) (*LotService, error) {
	if store == nil || ids == nil || current == nil {
		return nil, fmt.Errorf("lot dependencies are required")
	}
	return &LotService{store: store, ids: ids, clock: current}, nil
}

type RegisterLotInput struct {
	FacilityID, Code, MaterialType string
	QuantityMicrounits, PurityPPM  int64
	Metadata                       map[string]string
}

func (s *LotService) Register(ctx context.Context, principal domain.Principal, input RegisterLotInput) (domain.MaterialLot, error) {
	if err := principal.Require(domain.RoleOperator, domain.RoleQualityEngineer); err != nil {
		return domain.MaterialLot{}, err
	}
	id, err := s.ids.New("lot")
	if err != nil {
		return domain.MaterialLot{}, err
	}
	now := s.clock.Now()
	lot, err := domain.NewMaterialLot(id, strings.TrimSpace(input.FacilityID), strings.TrimSpace(input.Code), strings.TrimSpace(input.MaterialType), input.QuantityMicrounits, now)
	if err != nil {
		return domain.MaterialLot{}, err
	}
	lot.PurityPPM = input.PurityPPM
	lot.Metadata = cloneMap(input.Metadata)
	if err := lot.Validate(); err != nil {
		return domain.MaterialLot{}, err
	}
	auditID, err := s.ids.New("aud")
	if err != nil {
		return domain.MaterialLot{}, err
	}
	err = s.store.WithinTransaction(ctx, func(tx repository.Tx) error { return s.store.CreateLot(ctx, tx, lot) })
	if err != nil {
		return lot, err
	}
	err = s.store.AppendCommitted(ctx, repository.AuditRecord{ID: auditID, ActorID: principal.UserID, Action: "material_lot.register", ObjectType: "material_lot", ObjectID: lot.ID, Result: "success", RequestID: observability.RequestID(ctx), Detail: map[string]string{"code": lot.Code, "material_type": lot.MaterialType}, CreatedAt: now})
	return lot, err
}
func (s *LotService) Get(ctx context.Context, principal domain.Principal, id string) (domain.MaterialLot, error) {
	if err := principal.Require(domain.RoleOperator, domain.RoleQualityEngineer, domain.RoleChainAuditor); err != nil {
		return domain.MaterialLot{}, err
	}
	var lot domain.MaterialLot
	err := s.store.ReadOnly(ctx, func(tx repository.Tx) error { var err error; lot, err = s.store.GetLot(ctx, tx, id); return err })
	return lot, err
}
func (s *LotService) List(ctx context.Context, principal domain.Principal, filter storesqlite.LotFilter) (storesqlite.LotPage, error) {
	if err := principal.Require(domain.RoleOperator, domain.RoleQualityEngineer, domain.RoleChainAuditor); err != nil {
		return storesqlite.LotPage{}, err
	}
	var page storesqlite.LotPage
	err := s.store.ReadOnly(ctx, func(tx repository.Tx) error { var err error; page, err = s.store.ListLots(ctx, tx, filter); return err })
	return page, err
}
func cloneMap(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}
