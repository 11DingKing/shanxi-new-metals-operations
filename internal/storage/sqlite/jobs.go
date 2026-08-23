package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
)

func (s *Store) Enqueue(ctx context.Context, tx repository.Tx, job repository.Job) error {
	if tx == nil {
		return fmt.Errorf("enqueue requires transaction")
	}
	if job.ID == "" || job.Kind == "" || job.AggregateID == "" || job.MaxAttempts < 1 {
		return fmt.Errorf("%w: incomplete job", domain.ErrInvalid)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO outbox_jobs(id,kind,aggregate_id,payload_json,status,attempt,max_attempts,available_at,lease_owner,lease_until,last_error,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, job.ID, job.Kind, job.AggregateID, job.Payload, "pending", 0, job.MaxAttempts, unix(job.AvailableAt), nil, nil, nil, unix(job.CreatedAt), unix(job.UpdatedAt))
	return classify("enqueue job", err)
}

func (s *Store) Claim(ctx context.Context, owner string, kinds []string, now time.Time, lease time.Duration) (repository.Job, error) {
	if owner == "" || len(kinds) == 0 || lease <= 0 {
		return repository.Job{}, fmt.Errorf("%w: invalid claim", domain.ErrInvalid)
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(kinds)), ",")
	args := make([]any, 0, len(kinds)+2)
	args = append(args, unix(now))
	for _, kind := range kinds {
		args = append(args, kind)
	}
	var claimed repository.Job
	err := s.WithinTransaction(ctx, func(tx repository.Tx) error {
		row := tx.QueryRowContext(ctx, `SELECT id,kind,aggregate_id,payload_json,status,attempt,max_attempts,available_at,lease_owner,lease_until,last_error,created_at,updated_at FROM outbox_jobs WHERE status IN ('pending','retry') AND available_at<=? AND kind IN (`+placeholders+`) ORDER BY available_at,id LIMIT 1`, args...)
		job, err := scanJob(row)
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `UPDATE outbox_jobs SET status='leased',lease_owner=?,lease_until=?,attempt=attempt+1,updated_at=? WHERE id=? AND status IN ('pending','retry') AND (lease_until IS NULL OR lease_until<=?)`, owner, unix(now.Add(lease)), unix(now), job.ID, unix(now))
		if err := expectOne("claim job", result, err); err != nil {
			return err
		}
		job.Status = "leased"
		job.LeaseOwner = owner
		job.LeaseUntil = now.Add(lease)
		job.Attempt++
		job.UpdatedAt = now
		claimed = job
		return nil
	})
	return claimed, err
}

func scanJob(row rowScanner) (repository.Job, error) {
	var j repository.Job
	var available, created, updated int64
	var owner, last sql.NullString
	var lease sql.NullInt64
	err := row.Scan(&j.ID, &j.Kind, &j.AggregateID, &j.Payload, &j.Status, &j.Attempt, &j.MaxAttempts, &available, &owner, &lease, &last, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return repository.Job{}, &domain.NotFoundError{Resource: "available job"}
	}
	if err != nil {
		return repository.Job{}, err
	}
	j.AvailableAt, j.CreatedAt, j.UpdatedAt = fromUnix(available), fromUnix(created), fromUnix(updated)
	j.LeaseOwner, j.LastError = scanNullString(owner), scanNullString(last)
	if lease.Valid {
		j.LeaseUntil = fromUnix(lease.Int64)
	}
	return j, nil
}

func (s *Store) Complete(ctx context.Context, id, owner string, now time.Time) error {
	result, err := s.db.ExecContext(ctx, `UPDATE outbox_jobs SET status='completed',lease_owner=NULL,lease_until=NULL,updated_at=? WHERE id=? AND status='leased' AND lease_owner=?`, unix(now), id, owner)
	return expectOne("complete job", result, err)
}

func (s *Store) Retry(ctx context.Context, id, owner string, cause error, now time.Time, delay time.Duration) error {
	if cause == nil {
		return fmt.Errorf("retry cause is required")
	}
	var attempt, max int
	if err := s.db.QueryRowContext(ctx, `SELECT attempt,max_attempts FROM outbox_jobs WHERE id=? AND status='leased' AND lease_owner=?`, id, owner).Scan(&attempt, &max); err != nil {
		return classify("read retry job", err)
	}
	status := "retry"
	if attempt >= max {
		status = "dead"
	}
	result, err := s.db.ExecContext(ctx, `UPDATE outbox_jobs SET status=?,available_at=?,lease_owner=NULL,lease_until=NULL,last_error=?,updated_at=? WHERE id=? AND status='leased' AND lease_owner=?`, status, unix(now.Add(delay)), truncate(cause.Error(), 1000), unix(now), id, owner)
	return expectOne("retry job", result, err)
}

func (s *Store) Dead(ctx context.Context, id, owner string, cause error, now time.Time) error {
	if cause == nil {
		return fmt.Errorf("dead-letter cause is required")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE outbox_jobs SET status='dead',lease_owner=NULL,lease_until=NULL,last_error=?,updated_at=? WHERE id=? AND status='leased' AND lease_owner=?`, truncate(cause.Error(), 1000), unix(now), id, owner)
	return expectOne("dead-letter job", result, err)
}

func (s *Store) RecoverExpired(ctx context.Context, now time.Time) (int64, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE outbox_jobs SET status=CASE WHEN attempt>=max_attempts THEN 'dead' ELSE 'retry' END,available_at=?,lease_owner=NULL,lease_until=NULL,last_error='worker lease expired',updated_at=? WHERE status='leased' AND lease_until<=?`, unix(now), unix(now), unix(now))
	if err != nil {
		return 0, classify("recover expired jobs", err)
	}
	return result.RowsAffected()
}
func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return value[:max]
}
