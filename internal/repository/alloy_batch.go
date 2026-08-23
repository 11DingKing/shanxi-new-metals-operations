package repository

import (
	"context"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/pagination"
)

type AlloyBatchFilter struct {
	FacilityID    string
	Statuses      []string
	MaterialTypes []string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	Search        string
	Page          pagination.Request
}

type AlloyBatchPage struct {
	Items      []domain.AlloyBatch
	NextCursor string
	Total      int64
}

type AlloyBatchRepository interface {
	Create(context.Context, Tx, domain.AlloyBatch) error
	Get(context.Context, Tx, string) (domain.AlloyBatch, error)
	GetByCode(context.Context, Tx, string, string) (domain.AlloyBatch, error)
	Update(context.Context, Tx, domain.AlloyBatch, int64) error
	List(context.Context, Tx, AlloyBatchFilter) (AlloyBatchPage, error)
}

func CloneAlloyBatchPage(page AlloyBatchPage) AlloyBatchPage {
	clone := page
	clone.Items = make([]domain.AlloyBatch, len(page.Items))
	for i := range page.Items {
		clone.Items[i] = page.Items[i].Clone()
	}
	return clone
}
