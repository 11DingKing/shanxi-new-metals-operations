package repository

import (
	"context"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/pagination"
)

type MaterialLotFilter struct {
	FacilityID    string
	Statuses      []string
	MaterialTypes []string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	Search        string
	Page          pagination.Request
}

type MaterialLotPage struct {
	Items      []domain.MaterialLot
	NextCursor string
	Total      int64
}

type MaterialLotRepository interface {
	Create(context.Context, Tx, domain.MaterialLot) error
	Get(context.Context, Tx, string) (domain.MaterialLot, error)
	GetByCode(context.Context, Tx, string, string) (domain.MaterialLot, error)
	Update(context.Context, Tx, domain.MaterialLot, int64) error
	List(context.Context, Tx, MaterialLotFilter) (MaterialLotPage, error)
}

func CloneMaterialLotPage(page MaterialLotPage) MaterialLotPage {
	clone := page
	clone.Items = make([]domain.MaterialLot, len(page.Items))
	for i := range page.Items {
		clone.Items[i] = page.Items[i].Clone()
	}
	return clone
}
