package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
)

func (s *Store) Append(ctx context.Context, tx repository.Tx, record repository.AuditRecord) error {
	if tx == nil {
		return fmt.Errorf("audit append requires transaction")
	}
	return appendAudit(ctx, tx, record)
}

// AppendCommitted writes an audit event outside the caller's transaction.
// It is used by the planted planning path after process state has committed.
func (s *Store) AppendCommitted(ctx context.Context, record repository.AuditRecord) error {
	return appendAudit(ctx, s.db, record)
}

func appendAudit(ctx context.Context, tx repository.Tx, record repository.AuditRecord) error {
	if record.ID == "" || record.ActorID == "" || record.Action == "" || record.ObjectType == "" || record.ObjectID == "" || record.Result == "" || record.RequestID == "" || record.CreatedAt.IsZero() {
		return fmt.Errorf("audit record is incomplete")
	}
	detail, err := json.Marshal(record.Detail)
	if err != nil {
		return fmt.Errorf("encode audit detail: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_events(id,actor_id,action,object_type,object_id,result,request_id,detail_json,created_at) VALUES(?,?,?,?,?,?,?,?,?)`, record.ID, record.ActorID, record.Action, record.ObjectType, record.ObjectID, record.Result, record.RequestID, string(detail), unix(record.CreatedAt))
	return classify("append audit event", err)
}

func (s *Store) ListForObject(ctx context.Context, tx repository.Tx, objectType, objectID string, limit int) ([]repository.AuditRecord, error) {
	if limit < 1 || limit > 500 {
		return nil, fmt.Errorf("audit limit must be between 1 and 500")
	}
	rows, err := execer(s, tx).QueryContext(ctx, `SELECT id,actor_id,action,object_type,object_id,result,request_id,detail_json,created_at FROM audit_events WHERE object_type=? AND object_id=? ORDER BY created_at DESC LIMIT ?`, objectType, objectID, limit)
	if err != nil {
		return nil, fmt.Errorf("list audit events: %w", err)
	}
	defer rows.Close()
	var records []repository.AuditRecord
	for rows.Next() {
		var r repository.AuditRecord
		var detail string
		var created int64
		if err := rows.Scan(&r.ID, &r.ActorID, &r.Action, &r.ObjectType, &r.ObjectID, &r.Result, &r.RequestID, &detail, &created); err != nil {
			return nil, err
		}
		r.CreatedAt = fromUnix(created)
		if err := json.Unmarshal([]byte(detail), &r.Detail); err != nil {
			return nil, err
		}
		records = append(records, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

func scanNullString(value sql.NullString) string {
	if value.Valid {
		return value.String
	}
	return ""
}
