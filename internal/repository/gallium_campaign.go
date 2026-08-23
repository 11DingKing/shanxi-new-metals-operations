package repository

import (
	"context"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/pagination"
)

type GalliumCampaignFilter struct {
	FacilityID    string
	Statuses      []string
	MaterialTypes []string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	Search        string
	Page          pagination.Request
}

type GalliumCampaignPage struct {
	Items      []domain.GalliumCampaign
	NextCursor string
	Total      int64
}

type GalliumCampaignRepository interface {
	Create(context.Context, Tx, domain.GalliumCampaign) error
	Get(context.Context, Tx, string) (domain.GalliumCampaign, error)
	GetByCode(context.Context, Tx, string, string) (domain.GalliumCampaign, error)
	Update(context.Context, Tx, domain.GalliumCampaign, int64) error
	List(context.Context, Tx, GalliumCampaignFilter) (GalliumCampaignPage, error)
}

func CloneGalliumCampaignPage(page GalliumCampaignPage) GalliumCampaignPage {
	clone := page
	clone.Items = make([]domain.GalliumCampaign, len(page.Items))
	for i := range page.Items {
		clone.Items[i] = page.Items[i].Clone()
	}
	return clone
}
