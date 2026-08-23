package repository

import (
	"context"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/pagination"
)

type FacilityFilter struct {
	FacilityID    string
	Statuses      []string
	MaterialTypes []string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	Search        string
	Page          pagination.Request
}

type FacilityPage struct {
	Items      []domain.Facility
	NextCursor string
	Total      int64
}

type FacilityRepository interface {
	Create(context.Context, Tx, domain.Facility) error
	Get(context.Context, Tx, string) (domain.Facility, error)
	GetByCode(context.Context, Tx, string, string) (domain.Facility, error)
	Update(context.Context, Tx, domain.Facility, int64) error
	List(context.Context, Tx, FacilityFilter) (FacilityPage, error)
}

func CloneFacilityPage(page FacilityPage) FacilityPage {
	clone := page
	clone.Items = make([]domain.Facility, len(page.Items))
	for i := range page.Items {
		clone.Items[i] = page.Items[i].Clone()
	}
	return clone
}
