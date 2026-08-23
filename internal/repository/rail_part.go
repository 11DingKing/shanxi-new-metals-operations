package repository

import (
	"context"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/pagination"
)

type RailPartFilter struct {
	FacilityID    string
	Statuses      []string
	MaterialTypes []string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	Search        string
	Page          pagination.Request
}

type RailPartPage struct {
	Items      []domain.RailPart
	NextCursor string
	Total      int64
}

type RailPartRepository interface {
	Create(context.Context, Tx, domain.RailPart) error
	Get(context.Context, Tx, string) (domain.RailPart, error)
	GetByCode(context.Context, Tx, string, string) (domain.RailPart, error)
	Update(context.Context, Tx, domain.RailPart, int64) error
	List(context.Context, Tx, RailPartFilter) (RailPartPage, error)
}

func CloneRailPartPage(page RailPartPage) RailPartPage {
	clone := page
	clone.Items = make([]domain.RailPart, len(page.Items))
	for i := range page.Items {
		clone.Items[i] = page.Items[i].Clone()
	}
	return clone
}
