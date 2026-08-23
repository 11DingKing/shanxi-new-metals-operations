package repository

import (
	"context"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/pagination"
)

type QualitySampleFilter struct {
	FacilityID    string
	Statuses      []string
	MaterialTypes []string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	Search        string
	Page          pagination.Request
}

type QualitySamplePage struct {
	Items      []domain.QualitySample
	NextCursor string
	Total      int64
}

type QualitySampleRepository interface {
	Create(context.Context, Tx, domain.QualitySample) error
	Get(context.Context, Tx, string) (domain.QualitySample, error)
	GetByCode(context.Context, Tx, string, string) (domain.QualitySample, error)
	Update(context.Context, Tx, domain.QualitySample, int64) error
	List(context.Context, Tx, QualitySampleFilter) (QualitySamplePage, error)
}

func CloneQualitySamplePage(page QualitySamplePage) QualitySamplePage {
	clone := page
	clone.Items = make([]domain.QualitySample, len(page.Items))
	for i := range page.Items {
		clone.Items[i] = page.Items[i].Clone()
	}
	return clone
}
