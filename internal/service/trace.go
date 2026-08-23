package service

import (
	"context"
	"fmt"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
)

type TraceService struct {
	store interface {
		repository.Transactor
		Genealogy(context.Context, repository.Tx, string, int) (domain.Genealogy, error)
	}
}

func NewTrace(store interface {
	repository.Transactor
	Genealogy(context.Context, repository.Tx, string, int) (domain.Genealogy, error)
}) (*TraceService, error) {
	if store == nil {
		return nil, fmt.Errorf("trace store is required")
	}
	return &TraceService{store: store}, nil
}
func (s *TraceService) Resolve(ctx context.Context, p domain.Principal, lotID string, maxDepth int) (domain.Genealogy, error) {
	if err := p.Require(domain.RoleChainAuditor, domain.RoleQualityEngineer, domain.RoleOperator); err != nil {
		return domain.Genealogy{}, err
	}
	var result domain.Genealogy
	err := s.store.ReadOnly(ctx, func(tx repository.Tx) error {
		var err error
		result, err = s.store.Genealogy(ctx, tx, lotID, maxDepth)
		return err
	})
	return result, err
}
