package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
)

func (s *Store) CreateSample(ctx context.Context, tx repository.Tx, sample repository.QualitySample) error {
	if tx == nil {
		return fmt.Errorf("sample creation requires transaction")
	}
	if sample.ID == "" || sample.LotID == "" || sample.SampleCode == "" || sample.SpecificationCode == "" || sample.Version != 1 {
		return fmt.Errorf("%w: invalid quality sample", domain.ErrInvalid)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO quality_samples(id,lot_id,sample_code,status,specification_code,version,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`, sample.ID, sample.LotID, sample.SampleCode, sample.Status, sample.SpecificationCode, sample.Version, unix(sample.CreatedAt), unix(sample.UpdatedAt))
	return classify("create quality sample", err)
}
func (s *Store) GetSample(ctx context.Context, tx repository.Tx, id string) (repository.QualitySample, error) {
	var sample repository.QualitySample
	var created, updated int64
	err := execer(s, tx).QueryRowContext(ctx, `SELECT id,lot_id,sample_code,specification_code,status,version,created_at,updated_at FROM quality_samples WHERE id=?`, id).Scan(&sample.ID, &sample.LotID, &sample.SampleCode, &sample.SpecificationCode, &sample.Status, &sample.Version, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return repository.QualitySample{}, &domain.NotFoundError{Resource: "quality sample", Key: id}
	}
	if err != nil {
		return repository.QualitySample{}, fmt.Errorf("scan quality sample: %w", err)
	}
	sample.CreatedAt, sample.UpdatedAt = fromUnix(created), fromUnix(updated)
	return sample, nil
}
func (s *Store) AddResult(ctx context.Context, tx repository.Tx, result repository.QualityResult) error {
	if tx == nil {
		return fmt.Errorf("quality result requires transaction")
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO quality_results(id,sample_id,metric,value_microunits,minimum_microunits,maximum_microunits,passed,tested_by,tested_at) VALUES(?,?,?,?,?,?,?,?,?)`, result.ID, result.SampleID, result.Metric, result.ValueMicrounits, nullableInt(result.MinimumMicrounits), nullableInt(result.MaximumMicrounits), result.Passed, result.TesterID, unix(result.TestedAt))
	return classify("add quality result", err)
}

func (s *Store) ResultSummary(ctx context.Context, tx repository.Tx, sampleID string) (int64, int64, error) {
	var total, failed int64
	err := execer(s, tx).QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(SUM(CASE WHEN passed=0 THEN 1 ELSE 0 END),0) FROM quality_results WHERE sample_id=?`, sampleID).Scan(&total, &failed)
	if err != nil {
		return 0, 0, fmt.Errorf("summarize quality results: %w", err)
	}
	return total, failed, nil
}
func nullableInt(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}
func (s *Store) FinalizeSample(ctx context.Context, tx repository.Tx, id, status string, version int64) error {
	if status != "testing" && status != "passed" && status != "failed" && status != "voided" {
		return fmt.Errorf("%w: invalid sample status", domain.ErrInvalid)
	}
	result, err := execer(s, tx).ExecContext(ctx, `UPDATE quality_samples SET status=?,version=version+1,updated_at=? WHERE id=? AND version=?`, status, unixNow(), id, version)
	return expectOne("finalize quality sample", result, err)
}

func (s *Store) AdvanceSampleToTesting(ctx context.Context, id string, version int64) error {
	result, err := s.db.ExecContext(ctx, `UPDATE quality_samples SET status='testing',version=version+1,updated_at=? WHERE id=? AND version=?`, unixNow(), id, version)
	return expectOne("advance quality sample", result, err)
}
func unixNow() int64 { return time.Now().UTC().UnixMilli() }
