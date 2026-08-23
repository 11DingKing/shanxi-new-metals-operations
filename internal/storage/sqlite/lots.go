package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/pagination"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
)

func (s *Store) CreateLot(ctx context.Context, tx repository.Tx, lot domain.MaterialLot) error {
	if err := lot.Validate(); err != nil {
		return err
	}
	metadata, err := json.Marshal(lot.Metadata)
	if err != nil {
		return fmt.Errorf("encode lot metadata: %w", err)
	}
	_, err = execer(s, tx).ExecContext(ctx, `INSERT INTO material_lots(id,facility_id,code,material_type,status,quantity_microunits,purity_ppm,version,metadata_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		lot.ID, lot.FacilityID, lot.Code, lot.MaterialType, lot.Status, lot.QuantityMicrounits, lot.PurityPPM, lot.Version, string(metadata), unix(lot.CreatedAt), unix(lot.UpdatedAt))
	return classify("create material lot", err)
}

func (s *Store) GetLot(ctx context.Context, tx repository.Tx, id string) (domain.MaterialLot, error) {
	return scanLot(execer(s, tx).QueryRowContext(ctx, lotColumns+` WHERE id=?`, id))
}

func (s *Store) GetLotByCode(ctx context.Context, tx repository.Tx, facilityID, code string) (domain.MaterialLot, error) {
	return scanLot(execer(s, tx).QueryRowContext(ctx, lotColumns+` WHERE facility_id=? AND code=?`, facilityID, code))
}

const lotColumns = `SELECT id,facility_id,code,status,material_type,quantity_microunits,purity_ppm,version,metadata_json,created_at,updated_at FROM material_lots`

type rowScanner interface{ Scan(...any) error }

func scanLot(row rowScanner) (domain.MaterialLot, error) {
	var lot domain.MaterialLot
	var metadata string
	var created, updated int64
	err := row.Scan(&lot.ID, &lot.FacilityID, &lot.Code, &lot.Status, &lot.MaterialType, &lot.QuantityMicrounits, &lot.PurityPPM, &lot.Version, &metadata, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.MaterialLot{}, &domain.NotFoundError{Resource: "material lot"}
	}
	if err != nil {
		return domain.MaterialLot{}, fmt.Errorf("scan material lot: %w", err)
	}
	lot.CreatedAt, lot.UpdatedAt = fromUnix(created), fromUnix(updated)
	if err := json.Unmarshal([]byte(metadata), &lot.Metadata); err != nil {
		return domain.MaterialLot{}, fmt.Errorf("decode lot metadata: %w", err)
	}
	return lot, nil
}

func (s *Store) UpdateLot(ctx context.Context, tx repository.Tx, lot domain.MaterialLot, expectedVersion int64) error {
	if err := lot.Validate(); err != nil {
		return err
	}
	if lot.Version != expectedVersion+1 {
		return fmt.Errorf("%w: lot version must advance exactly once", domain.ErrInvalid)
	}
	metadata, err := json.Marshal(lot.Metadata)
	if err != nil {
		return fmt.Errorf("encode lot metadata: %w", err)
	}
	result, err := execer(s, tx).ExecContext(ctx, `UPDATE material_lots SET status=?,quantity_microunits=?,purity_ppm=?,version=?,metadata_json=?,updated_at=? WHERE id=? AND version=?`,
		lot.Status, lot.QuantityMicrounits, lot.PurityPPM, lot.Version, string(metadata), unix(lot.UpdatedAt), lot.ID, expectedVersion)
	return expectOne("update material lot", result, err)
}

type LotFilter struct {
	FacilityID, Status, MaterialType, Search string
	Page                                     pagination.Request
}
type LotPage struct {
	Items      []domain.MaterialLot
	NextCursor string
	Total      int64
}

func (s *Store) ListLots(ctx context.Context, tx repository.Tx, filter LotFilter) (LotPage, error) {
	page, err := filter.Page.Normalize("created_at", "code", "quantity")
	if err != nil {
		return LotPage{}, err
	}
	var clauses []string
	var args []any
	if filter.FacilityID != "" {
		clauses = append(clauses, "facility_id=?")
		args = append(args, filter.FacilityID)
	}
	if filter.Status != "" {
		clauses = append(clauses, "status=?")
		args = append(args, filter.Status)
	}
	if filter.MaterialType != "" {
		clauses = append(clauses, "material_type=?")
		args = append(args, filter.MaterialType)
	}
	if filter.Search != "" {
		clauses = append(clauses, "(code LIKE ? OR material_type LIKE ?)")
		pattern := "%" + strings.TrimSpace(filter.Search) + "%"
		args = append(args, pattern, pattern)
	}
	cursor, err := pagination.Decode(page.Cursor)
	if err != nil {
		return LotPage{}, err
	}
	if cursor.ID != "" {
		clauses = append(clauses, "(created_at<? OR (created_at=? AND id<?))")
		args = append(args, unix(cursor.Time), unix(cursor.Time), cursor.ID)
	}
	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}
	var total int64
	if err := execer(s, tx).QueryRowContext(ctx, `SELECT COUNT(*) FROM material_lots`+where, args...).Scan(&total); err != nil {
		return LotPage{}, fmt.Errorf("count material lots: %w", err)
	}
	queryArgs := append(append([]any(nil), args...), page.Limit+1)
	rows, err := execer(s, tx).QueryContext(ctx, lotColumns+where+` ORDER BY created_at DESC,id DESC LIMIT ?`, queryArgs...)
	if err != nil {
		return LotPage{}, fmt.Errorf("list material lots: %w", err)
	}
	defer rows.Close()
	result := LotPage{Total: total}
	for rows.Next() {
		lot, err := scanLot(rows)
		if err != nil {
			return LotPage{}, err
		}
		result.Items = append(result.Items, lot)
	}
	if err := rows.Err(); err != nil {
		return LotPage{}, fmt.Errorf("iterate material lots: %w", err)
	}
	if len(result.Items) > page.Limit {
		last := result.Items[page.Limit-1]
		result.Items = result.Items[:page.Limit]
		result.NextCursor, err = pagination.Encode(pagination.Cursor{ID: last.ID, Time: last.CreatedAt, Version: last.Version})
		if err != nil {
			return LotPage{}, err
		}
	}
	return result, nil
}

func (s *Store) ReserveLot(ctx context.Context, tx repository.Tx, lotID, runID string, quantity int64, sequence int, now time.Time) error {
	lot, err := s.GetLot(ctx, tx, lotID)
	if err != nil {
		return err
	}
	if lot.Status != "registered" && lot.Status != "released" {
		return &domain.ConflictError{Resource: "material lot", Key: lotID, Cause: fmt.Errorf("status %s is not reservable", lot.Status)}
	}
	if quantity <= 0 || quantity > lot.QuantityMicrounits {
		return fmt.Errorf("%w: reservation quantity exceeds lot availability", domain.ErrInvalid)
	}
	if _, err := execer(s, tx).ExecContext(ctx, `INSERT INTO lot_inputs(run_id,lot_id,quantity_microunits,sequence_no,created_at) VALUES(?,?,?,?,?)`, runID, lotID, quantity, sequence, unix(now)); err != nil {
		return classify("reserve lot input", err)
	}
	previous := lot.Version
	if err := lot.Transition("reserved", now); err != nil {
		return err
	}
	return s.UpdateLot(ctx, tx, lot, previous)
}
