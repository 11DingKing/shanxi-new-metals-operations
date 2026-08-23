package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
)

type migration struct {
	Version   int
	Name, SQL string
}

var migrations = []migration{{1, "initial_chain_schema", `
CREATE TABLE facilities (
 id TEXT PRIMARY KEY, code TEXT NOT NULL UNIQUE, name TEXT NOT NULL, kind TEXT NOT NULL,
 timezone TEXT NOT NULL, status TEXT NOT NULL, version INTEGER NOT NULL CHECK(version > 0),
 created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE TABLE users (
 id TEXT PRIMARY KEY, username TEXT NOT NULL COLLATE NOCASE UNIQUE, password_hash TEXT NOT NULL,
 display_name TEXT NOT NULL, role TEXT NOT NULL CHECK(role IN ('operator','quality_engineer','chain_auditor')),
 active INTEGER NOT NULL CHECK(active IN (0,1)), created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE TABLE sessions (
 id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id), token_hash TEXT NOT NULL UNIQUE,
 expires_at INTEGER NOT NULL, revoked_at INTEGER, replaced_by TEXT, created_at INTEGER NOT NULL, last_seen_at INTEGER NOT NULL
);
CREATE INDEX sessions_active_user_idx ON sessions(user_id, expires_at) WHERE revoked_at IS NULL;
CREATE TABLE material_lots (
 id TEXT PRIMARY KEY, facility_id TEXT NOT NULL REFERENCES facilities(id), code TEXT NOT NULL,
 material_type TEXT NOT NULL, status TEXT NOT NULL, quantity_microunits INTEGER NOT NULL CHECK(quantity_microunits >= 0),
 purity_ppm INTEGER NOT NULL CHECK(purity_ppm BETWEEN 0 AND 1000000), version INTEGER NOT NULL CHECK(version > 0),
 metadata_json TEXT NOT NULL DEFAULT '{}', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL,
 UNIQUE(facility_id, code)
);
CREATE INDEX material_lots_query_idx ON material_lots(facility_id, status, material_type, created_at DESC, id DESC);
CREATE TABLE process_runs (
 id TEXT PRIMARY KEY, facility_id TEXT NOT NULL REFERENCES facilities(id), code TEXT NOT NULL,
 process_kind TEXT NOT NULL, status TEXT NOT NULL, idempotency_key TEXT NOT NULL UNIQUE,
 quantity_microunits INTEGER NOT NULL DEFAULT 0, purity_ppm INTEGER NOT NULL DEFAULT 0,
 version INTEGER NOT NULL CHECK(version > 0), metadata_json TEXT NOT NULL DEFAULT '{}',
 created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, UNIQUE(facility_id, code)
);
CREATE INDEX process_runs_status_idx ON process_runs(facility_id, process_kind, status, updated_at);
CREATE TABLE lot_inputs (
 run_id TEXT NOT NULL REFERENCES process_runs(id) ON DELETE RESTRICT,
 lot_id TEXT NOT NULL REFERENCES material_lots(id) ON DELETE RESTRICT,
 quantity_microunits INTEGER NOT NULL CHECK(quantity_microunits > 0), sequence_no INTEGER NOT NULL CHECK(sequence_no > 0),
 created_at INTEGER NOT NULL, PRIMARY KEY(run_id, lot_id), UNIQUE(run_id, sequence_no)
);
CREATE TABLE lot_outputs (
 run_id TEXT NOT NULL REFERENCES process_runs(id) ON DELETE RESTRICT,
 lot_id TEXT NOT NULL REFERENCES material_lots(id) ON DELETE RESTRICT,
 quantity_microunits INTEGER NOT NULL CHECK(quantity_microunits >= 0), sequence_no INTEGER NOT NULL CHECK(sequence_no > 0),
 created_at INTEGER NOT NULL, PRIMARY KEY(run_id, lot_id), UNIQUE(run_id, sequence_no), UNIQUE(lot_id)
);
CREATE TABLE alloy_batches (
 id TEXT PRIMARY KEY, run_id TEXT NOT NULL UNIQUE REFERENCES process_runs(id), magnesium_lot_id TEXT NOT NULL REFERENCES material_lots(id),
 zirconium_lot_id TEXT NOT NULL REFERENCES material_lots(id), recipe_code TEXT NOT NULL, status TEXT NOT NULL,
 version INTEGER NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE TABLE formed_components (
 id TEXT PRIMARY KEY, alloy_batch_id TEXT NOT NULL REFERENCES alloy_batches(id), component_code TEXT NOT NULL UNIQUE,
 drawing_revision TEXT NOT NULL, status TEXT NOT NULL, version INTEGER NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE TABLE rail_parts (
 id TEXT PRIMARY KEY, component_id TEXT NOT NULL REFERENCES formed_components(id), serial_number TEXT NOT NULL UNIQUE,
 certificate_expires_at INTEGER, status TEXT NOT NULL, version INTEGER NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE TABLE quality_samples (
 id TEXT PRIMARY KEY, lot_id TEXT NOT NULL REFERENCES material_lots(id), sample_code TEXT NOT NULL UNIQUE,
 status TEXT NOT NULL, specification_code TEXT NOT NULL, version INTEGER NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE INDEX quality_samples_lot_idx ON quality_samples(lot_id, status, created_at);
CREATE TABLE quality_results (
 id TEXT PRIMARY KEY, sample_id TEXT NOT NULL REFERENCES quality_samples(id), metric TEXT NOT NULL,
 value_microunits INTEGER NOT NULL, minimum_microunits INTEGER, maximum_microunits INTEGER, passed INTEGER NOT NULL CHECK(passed IN (0,1)),
 tested_by TEXT NOT NULL REFERENCES users(id), tested_at INTEGER NOT NULL, UNIQUE(sample_id, metric)
);
CREATE TABLE gallium_campaigns (
 id TEXT PRIMARY KEY, run_id TEXT NOT NULL UNIQUE REFERENCES process_runs(id), mother_liquor_lot_id TEXT NOT NULL REFERENCES material_lots(id),
 target_yield_ppm INTEGER NOT NULL, actual_yield_ppm INTEGER, status TEXT NOT NULL, version INTEGER NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE TABLE gaas_substrates (
 id TEXT PRIMARY KEY, gallium_lot_id TEXT NOT NULL REFERENCES material_lots(id), arsenic_lot_id TEXT NOT NULL REFERENCES material_lots(id),
 boule_code TEXT NOT NULL, wafer_sequence INTEGER NOT NULL, conductivity_type TEXT NOT NULL, status TEXT NOT NULL,
 version INTEGER NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, UNIQUE(boule_code, wafer_sequence)
);
CREATE TABLE lithium_recovery_runs (
 id TEXT PRIMARY KEY, run_id TEXT NOT NULL UNIQUE REFERENCES process_runs(id), residue_lot_id TEXT NOT NULL REFERENCES material_lots(id),
 recovered_lot_id TEXT REFERENCES material_lots(id), recovery_rate_ppm INTEGER, status TEXT NOT NULL, version INTEGER NOT NULL,
 created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE TABLE audit_events (
 id TEXT PRIMARY KEY, actor_id TEXT NOT NULL, action TEXT NOT NULL, object_type TEXT NOT NULL, object_id TEXT NOT NULL,
 result TEXT NOT NULL, request_id TEXT NOT NULL, detail_json TEXT NOT NULL DEFAULT '{}', created_at INTEGER NOT NULL
);
CREATE INDEX audit_object_idx ON audit_events(object_type, object_id, created_at DESC);
CREATE TABLE outbox_jobs (
 id TEXT PRIMARY KEY, kind TEXT NOT NULL, aggregate_id TEXT NOT NULL, payload_json TEXT NOT NULL,
 status TEXT NOT NULL CHECK(status IN ('pending','leased','retry','completed','dead')),
 attempt INTEGER NOT NULL DEFAULT 0, max_attempts INTEGER NOT NULL, available_at INTEGER NOT NULL,
 lease_owner TEXT, lease_until INTEGER, last_error TEXT, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE INDEX outbox_claim_idx ON outbox_jobs(status, available_at, lease_until, kind);
`}}

func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, checksum TEXT NOT NULL, applied_at INTEGER NOT NULL)`); err != nil {
		return fmt.Errorf("create migration ledger: %w", err)
	}
	ordered := append([]migration(nil), migrations...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Version < ordered[j].Version })
	for _, item := range ordered {
		if err := s.applyMigration(ctx, item); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) applyMigration(ctx context.Context, item migration) error {
	digest := sha256.Sum256([]byte(strings.TrimSpace(item.SQL)))
	checksum := hex.EncodeToString(digest[:])
	var existingName, existingChecksum string
	err := s.db.QueryRowContext(ctx, `SELECT name, checksum FROM schema_migrations WHERE version = ?`, item.Version).Scan(&existingName, &existingChecksum)
	if err == nil {
		if existingName != item.Name || existingChecksum != checksum {
			return fmt.Errorf("migration %d history conflict: database has %s/%s, binary has %s/%s", item.Version, existingName, existingChecksum, item.Name, checksum)
		}
		return nil
	}
	if err != sql.ErrNoRows {
		return fmt.Errorf("read migration %d: %w", item.Version, err)
	}
	return s.WithinTransaction(ctx, func(tx repository.Tx) error {
		if _, err := tx.ExecContext(ctx, item.SQL); err != nil {
			return fmt.Errorf("apply migration %d %s: %w", item.Version, item.Name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version,name,checksum,applied_at) VALUES(?,?,?,?)`, item.Version, item.Name, checksum, time.Now().UTC().UnixMilli()); err != nil {
			return fmt.Errorf("record migration %d: %w", item.Version, err)
		}
		return nil
	})
}
