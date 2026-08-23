package repository

import (
	"context"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/pagination"
)

type FormedComponentFilter struct {
	FacilityID    string
	Statuses      []string
	MaterialTypes []string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	Search        string
	Page          pagination.Request
}

type FormedComponentPage struct {
	Items      []domain.FormedComponent
	NextCursor string
	Total      int64
}

type FormedComponentRepository interface {
	Create(context.Context, Tx, domain.FormedComponent) error
	Get(context.Context, Tx, string) (domain.FormedComponent, error)
	GetByCode(context.Context, Tx, string, string) (domain.FormedComponent, error)
	Update(context.Context, Tx, domain.FormedComponent, int64) error
	List(context.Context, Tx, FormedComponentFilter) (FormedComponentPage, error)
}

func CloneFormedComponentPage(page FormedComponentPage) FormedComponentPage {
	clone := page
	clone.Items = make([]domain.FormedComponent, len(page.Items))
	for i := range page.Items {
		clone.Items[i] = page.Items[i].Clone()
	}
	return clone
}
