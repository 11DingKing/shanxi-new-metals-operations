package repository

import (
	"context"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/pagination"
)

type OutboxJobFilter struct {
	FacilityID    string
	Statuses      []string
	MaterialTypes []string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	Search        string
	Page          pagination.Request
}

type OutboxJobPage struct {
	Items      []domain.OutboxJob
	NextCursor string
	Total      int64
}

type OutboxJobRepository interface {
	Create(context.Context, Tx, domain.OutboxJob) error
	Get(context.Context, Tx, string) (domain.OutboxJob, error)
	GetByCode(context.Context, Tx, string, string) (domain.OutboxJob, error)
	Update(context.Context, Tx, domain.OutboxJob, int64) error
	List(context.Context, Tx, OutboxJobFilter) (OutboxJobPage, error)
}

func CloneOutboxJobPage(page OutboxJobPage) OutboxJobPage {
	clone := page
	clone.Items = make([]domain.OutboxJob, len(page.Items))
	for i := range page.Items {
		clone.Items[i] = page.Items[i].Clone()
	}
	return clone
}
