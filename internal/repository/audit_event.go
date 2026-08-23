package repository

import (
	"context"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/pagination"
)

type AuditEventFilter struct {
	FacilityID    string
	Statuses      []string
	MaterialTypes []string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	Search        string
	Page          pagination.Request
}

type AuditEventPage struct {
	Items      []domain.AuditEvent
	NextCursor string
	Total      int64
}

type AuditEventRepository interface {
	Create(context.Context, Tx, domain.AuditEvent) error
	Get(context.Context, Tx, string) (domain.AuditEvent, error)
	GetByCode(context.Context, Tx, string, string) (domain.AuditEvent, error)
	Update(context.Context, Tx, domain.AuditEvent, int64) error
	List(context.Context, Tx, AuditEventFilter) (AuditEventPage, error)
}

func CloneAuditEventPage(page AuditEventPage) AuditEventPage {
	clone := page
	clone.Items = make([]domain.AuditEvent, len(page.Items))
	for i := range page.Items {
		clone.Items[i] = page.Items[i].Clone()
	}
	return clone
}
