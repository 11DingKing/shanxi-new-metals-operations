package repository

import (
	"context"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/pagination"
)

type GaAsSubstrateFilter struct {
	FacilityID    string
	Statuses      []string
	MaterialTypes []string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	Search        string
	Page          pagination.Request
}

type GaAsSubstratePage struct {
	Items      []domain.GaAsSubstrate
	NextCursor string
	Total      int64
}

type GaAsSubstrateRepository interface {
	Create(context.Context, Tx, domain.GaAsSubstrate) error
	Get(context.Context, Tx, string) (domain.GaAsSubstrate, error)
	GetByCode(context.Context, Tx, string, string) (domain.GaAsSubstrate, error)
	Update(context.Context, Tx, domain.GaAsSubstrate, int64) error
	List(context.Context, Tx, GaAsSubstrateFilter) (GaAsSubstratePage, error)
}

func CloneGaAsSubstratePage(page GaAsSubstratePage) GaAsSubstratePage {
	clone := page
	clone.Items = make([]domain.GaAsSubstrate, len(page.Items))
	for i := range page.Items {
		clone.Items[i] = page.Items[i].Clone()
	}
	return clone
}
