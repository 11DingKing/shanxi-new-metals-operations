package repository

import (
	"context"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/pagination"
)

type ProcessRunFilter struct {
	FacilityID    string
	Statuses      []string
	MaterialTypes []string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	Search        string
	Page          pagination.Request
}

type ProcessRunPage struct {
	Items      []domain.ProcessRun
	NextCursor string
	Total      int64
}

type ProcessRunRepository interface {
	Create(context.Context, Tx, domain.ProcessRun) error
	Get(context.Context, Tx, string) (domain.ProcessRun, error)
	GetByCode(context.Context, Tx, string, string) (domain.ProcessRun, error)
	Update(context.Context, Tx, domain.ProcessRun, int64) error
	List(context.Context, Tx, ProcessRunFilter) (ProcessRunPage, error)
}

func CloneProcessRunPage(page ProcessRunPage) ProcessRunPage {
	clone := page
	clone.Items = make([]domain.ProcessRun, len(page.Items))
	for i := range page.Items {
		clone.Items[i] = page.Items[i].Clone()
	}
	return clone
}
