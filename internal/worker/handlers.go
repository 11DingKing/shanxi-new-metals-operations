package worker

import (
	"context"
	"fmt"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
)

type OperationStore interface {
	repository.Transactor
	GetLot(context.Context, repository.Tx, string) (domain.MaterialLot, error)
	UpdateLot(context.Context, repository.Tx, domain.MaterialLot, int64) error
	Genealogy(context.Context, repository.Tx, string, int) (domain.Genealogy, error)
}

func QualityReleaseHandler(store OperationStore) Handler {
	return func(ctx context.Context, job repository.Job) error {
		payload, err := DecodePayload(job)
		if err != nil {
			return err
		}
		if payload.LotID == "" {
			payload.LotID = job.AggregateID
		}
		return store.WithinTransaction(ctx, func(tx repository.Tx) error {
			lot, err := store.GetLot(ctx, tx, payload.LotID)
			if err != nil {
				return err
			}
			if lot.Status == "released" || lot.Status == "consumed" {
				return nil
			}
			if lot.Status != "registered" && lot.Status != "quarantined" {
				return fmt.Errorf("%w: lot %s is %s", domain.ErrConflict, lot.ID, lot.Status)
			}
			previous := lot.Version
			if err := lot.Transition("released", time.Now().UTC()); err != nil {
				return err
			}
			return store.UpdateLot(ctx, tx, lot, previous)
		})
	}
}
func GenealogyHandler(store OperationStore) Handler {
	return func(ctx context.Context, job repository.Job) error {
		payload, err := DecodePayload(job)
		if err != nil {
			return err
		}
		if payload.LotID == "" {
			payload.LotID = job.AggregateID
		}
		return store.ReadOnly(ctx, func(tx repository.Tx) error {
			trace, err := store.Genealogy(ctx, tx, payload.LotID, 24)
			if err != nil {
				return err
			}
			return trace.Validate()
		})
	}
}
