package sqlite

import (
	"context"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
)

func (s *Store) EnsureFacility(ctx context.Context, id, code, name, kind, timezone string, now time.Time) error {
	return s.WithinTransaction(ctx, func(tx repository.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO facilities(id,code,name,kind,timezone,status,version,created_at,updated_at) VALUES(?,?,?,?,?,'active',1,?,?) ON CONFLICT(code) DO UPDATE SET name=excluded.name,kind=excluded.kind,timezone=excluded.timezone,updated_at=excluded.updated_at WHERE facilities.status<>'retired'`, id, code, name, kind, timezone, unix(now), unix(now))
		return classify("ensure facility", err)
	})
}

func (s *Store) Counts(ctx context.Context) (map[string]int64, error) {
	tables := []string{"facilities", "users", "sessions", "material_lots", "process_runs", "lot_inputs", "lot_outputs", "quality_samples", "quality_results", "audit_events", "outbox_jobs"}
	result := make(map[string]int64, len(tables))
	for _, table := range tables {
		var count int64
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&count); err != nil {
			return nil, err
		}
		result[table] = count
	}
	return result, nil
}
