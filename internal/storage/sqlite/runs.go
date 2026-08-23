package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
)

func (s *Store) CreateRun(ctx context.Context, tx repository.Tx, run domain.ProcessRun, idempotencyKey string) error {
	if err := run.Validate(); err != nil {
		return err
	}
	if idempotencyKey == "" {
		return fmt.Errorf("%w: idempotency key is required", domain.ErrInvalid)
	}
	metadata, err := json.Marshal(run.Metadata)
	if err != nil {
		return fmt.Errorf("encode run metadata: %w", err)
	}
	_, err = execer(s, tx).ExecContext(ctx, `INSERT INTO process_runs(id,facility_id,code,process_kind,status,idempotency_key,quantity_microunits,purity_ppm,version,metadata_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		run.ID, run.FacilityID, run.Code, run.MaterialType, run.Status, idempotencyKey, run.QuantityMicrounits, run.PurityPPM, run.Version, string(metadata), unix(run.CreatedAt), unix(run.UpdatedAt))
	return classify("create process run", err)
}

func (s *Store) GetRun(ctx context.Context, tx repository.Tx, id string) (domain.ProcessRun, error) {
	return scanRun(execer(s, tx).QueryRowContext(ctx, runColumns+` WHERE id=?`, id))
}

func (s *Store) GetRunByIdempotencyKey(ctx context.Context, tx repository.Tx, key string) (domain.ProcessRun, error) {
	return scanRun(execer(s, tx).QueryRowContext(ctx, runColumns+` WHERE idempotency_key=?`, key))
}

const runColumns = `SELECT id,facility_id,code,status,process_kind,quantity_microunits,purity_ppm,version,metadata_json,created_at,updated_at FROM process_runs`

func scanRun(row rowScanner) (domain.ProcessRun, error) {
	var run domain.ProcessRun
	var metadata string
	var created, updated int64
	err := row.Scan(&run.ID, &run.FacilityID, &run.Code, &run.Status, &run.MaterialType, &run.QuantityMicrounits, &run.PurityPPM, &run.Version, &metadata, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ProcessRun{}, &domain.NotFoundError{Resource: "process run"}
	}
	if err != nil {
		return domain.ProcessRun{}, fmt.Errorf("scan process run: %w", err)
	}
	run.CreatedAt, run.UpdatedAt = fromUnix(created), fromUnix(updated)
	if err := json.Unmarshal([]byte(metadata), &run.Metadata); err != nil {
		return domain.ProcessRun{}, fmt.Errorf("decode run metadata: %w", err)
	}
	return run, nil
}

func (s *Store) UpdateRun(ctx context.Context, tx repository.Tx, run domain.ProcessRun, expectedVersion int64) error {
	if err := run.Validate(); err != nil {
		return err
	}
	if run.Version != expectedVersion+1 {
		return fmt.Errorf("%w: run version must advance exactly once", domain.ErrInvalid)
	}
	metadata, err := json.Marshal(run.Metadata)
	if err != nil {
		return err
	}
	result, err := execer(s, tx).ExecContext(ctx, `UPDATE process_runs SET status=?,quantity_microunits=?,purity_ppm=?,version=?,metadata_json=?,updated_at=? WHERE id=? AND version=?`, run.Status, run.QuantityMicrounits, run.PurityPPM, run.Version, string(metadata), unix(run.UpdatedAt), run.ID, expectedVersion)
	return expectOne("update process run", result, err)
}

func (s *Store) UpdateRunCommitted(ctx context.Context, run domain.ProcessRun, expectedVersion int64) error {
	return s.UpdateRun(ctx, nil, run, expectedVersion)
}

func (s *Store) ListRunInputs(ctx context.Context, tx repository.Tx, runID string) ([]domain.LotInput, error) {
	rows, err := execer(s, tx).QueryContext(ctx, `SELECT run_id,lot_id,quantity_microunits,sequence_no,created_at FROM lot_inputs WHERE run_id=? ORDER BY sequence_no`, runID)
	if err != nil {
		return nil, fmt.Errorf("list run inputs: %w", err)
	}
	defer rows.Close()
	var inputs []domain.LotInput
	for rows.Next() {
		var input domain.LotInput
		var created int64
		if err := rows.Scan(&input.RunID, &input.LotID, &input.QuantityMicrounits, &input.Sequence, &created); err != nil {
			return nil, err
		}
		input.CreatedAt = fromUnix(created)
		inputs = append(inputs, input)
	}
	return inputs, rows.Err()
}

func (s *Store) CompleteRun(ctx context.Context, tx repository.Tx, run domain.ProcessRun, output domain.MaterialLot, balance domain.MassBalance, now time.Time) error {
	if tx == nil {
		return fmt.Errorf("%w: completion requires an explicit transaction", domain.ErrInvalid)
	}
	if err := balance.Validate(); err != nil {
		return err
	}
	if output.QuantityMicrounits != balance.OutputMicrounits {
		return fmt.Errorf("%w: output lot mass differs from mass balance", domain.ErrInvalid)
	}
	current, err := s.GetRun(ctx, tx, run.ID)
	if err != nil {
		return err
	}
	if current.Status != "running" && current.Status != "quality_hold" {
		return &domain.ConflictError{Resource: "process run", Key: run.ID, Cause: fmt.Errorf("status %s cannot complete", current.Status)}
	}
	if err := s.CreateLot(ctx, tx, output); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO lot_outputs(run_id,lot_id,quantity_microunits,sequence_no,created_at) VALUES(?,?,?,?,?)`, run.ID, output.ID, output.QuantityMicrounits, 1, unix(now)); err != nil {
		return classify("link run output", err)
	}
	inputs, err := s.ListRunInputs(ctx, tx, run.ID)
	if err != nil {
		return err
	}
	for _, input := range inputs {
		lot, err := s.GetLot(ctx, tx, input.LotID)
		if err != nil {
			return err
		}
		previous := lot.Version
		lot.QuantityMicrounits -= input.QuantityMicrounits
		next := "released"
		if lot.QuantityMicrounits == 0 {
			next = "consumed"
		}
		if err := lot.Transition(next, now); err != nil {
			return err
		}
		if err := s.UpdateLot(ctx, tx, lot, previous); err != nil {
			return err
		}
	}
	previous := current.Version
	if err := current.Transition("completed", now); err != nil {
		return err
	}
	current.QuantityMicrounits, current.PurityPPM = output.QuantityMicrounits, output.PurityPPM
	return s.UpdateRun(ctx, tx, current, previous)
}
