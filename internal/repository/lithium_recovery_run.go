package repository

import (
	"context"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/pagination"
)

type LithiumRecoveryRunFilter struct {
	FacilityID    string
	Statuses      []string
	MaterialTypes []string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	Search        string
	Page          pagination.Request
}

type LithiumRecoveryRunPage struct {
	Items      []domain.LithiumRecoveryRun
	NextCursor string
	Total      int64
}

type LithiumRecoveryRunRepository interface {
	Create(context.Context, Tx, domain.LithiumRecoveryRun) error
	Get(context.Context, Tx, string) (domain.LithiumRecoveryRun, error)
	GetByCode(context.Context, Tx, string, string) (domain.LithiumRecoveryRun, error)
	Update(context.Context, Tx, domain.LithiumRecoveryRun, int64) error
	List(context.Context, Tx, LithiumRecoveryRunFilter) (LithiumRecoveryRunPage, error)
}

func CloneLithiumRecoveryRunPage(page LithiumRecoveryRunPage) LithiumRecoveryRunPage {
	clone := page
	clone.Items = make([]domain.LithiumRecoveryRun, len(page.Items))
	for i := range page.Items {
		clone.Items[i] = page.Items[i].Clone()
	}
	return clone
}
