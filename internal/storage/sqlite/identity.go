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

func (s *Store) Create(ctx context.Context, tx repository.Tx, user domain.User) error {
	if err := user.Validate(); err != nil {
		return err
	}
	_, err := execer(s, tx).ExecContext(ctx, `INSERT INTO users(id,username,password_hash,display_name,role,active,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`,
		user.ID, strings.ToLower(user.Username), user.PasswordHash, user.DisplayName, string(user.Role), user.Active, unix(user.CreatedAt), unix(user.UpdatedAt))
	return classify("create user", err)
}

func (s *Store) Get(ctx context.Context, tx repository.Tx, id string) (domain.User, error) {
	return scanUser(execer(s, tx).QueryRowContext(ctx, `SELECT id,username,password_hash,display_name,role,active,created_at,updated_at FROM users WHERE id=?`, id))
}

func (s *Store) GetByUsername(ctx context.Context, tx repository.Tx, username string) (domain.User, error) {
	return scanUser(execer(s, tx).QueryRowContext(ctx, `SELECT id,username,password_hash,display_name,role,active,created_at,updated_at FROM users WHERE username=? COLLATE NOCASE`, strings.TrimSpace(username)))
}

func scanUser(row *sql.Row) (domain.User, error) {
	var user domain.User
	var role string
	var created, updated int64
	if err := row.Scan(&user.ID, &user.Username, &user.PasswordHash, &user.DisplayName, &role, &user.Active, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.User{}, &domain.NotFoundError{Resource: "user"}
		}
		return domain.User{}, fmt.Errorf("scan user: %w", err)
	}
	user.Role, user.CreatedAt, user.UpdatedAt = domain.Role(role), fromUnix(created), fromUnix(updated)
	return user, nil
}

func (s *Store) SetActive(ctx context.Context, tx repository.Tx, id string, active bool, now time.Time) error {
	result, err := execer(s, tx).ExecContext(ctx, `UPDATE users SET active=?,updated_at=? WHERE id=? AND active<>?`, active, unix(now), id, active)
	return expectOne("set user active", result, err)
}

func (s *Store) CreateSession(ctx context.Context, tx repository.Tx, session domain.Session) error {
	if err := session.Validate(); err != nil {
		return err
	}
	_, err := execer(s, tx).ExecContext(ctx, `INSERT INTO sessions(id,user_id,token_hash,expires_at,revoked_at,replaced_by,created_at,last_seen_at) VALUES(?,?,?,?,?,?,?,?)`,
		session.ID, session.UserID, session.TokenHash, unix(session.ExpiresAt), nullableTime(session.RevokedAt), nullableString(session.ReplacedBy), unix(session.CreatedAt), unix(session.LastSeenAt))
	return classify("create session", err)
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func (s *Store) GetByTokenHash(ctx context.Context, tx repository.Tx, tokenHash string) (domain.Session, domain.User, error) {
	row := execer(s, tx).QueryRowContext(ctx, `SELECT s.id,s.user_id,s.token_hash,s.expires_at,s.revoked_at,s.replaced_by,s.created_at,s.last_seen_at,u.id,u.username,u.password_hash,u.display_name,u.role,u.active,u.created_at,u.updated_at FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=?`, tokenHash)
	var session domain.Session
	var user domain.User
	var expires, sessionCreated, lastSeen, userCreated, userUpdated int64
	var revoked sql.NullInt64
	var replaced sql.NullString
	var role string
	err := row.Scan(&session.ID, &session.UserID, &session.TokenHash, &expires, &revoked, &replaced, &sessionCreated, &lastSeen,
		&user.ID, &user.Username, &user.PasswordHash, &user.DisplayName, &role, &user.Active, &userCreated, &userUpdated)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Session{}, domain.User{}, &domain.NotFoundError{Resource: "session"}
	}
	if err != nil {
		return domain.Session{}, domain.User{}, fmt.Errorf("scan session principal: %w", err)
	}
	session.ExpiresAt, session.RevokedAt, session.ReplacedBy, session.CreatedAt, session.LastSeenAt = fromUnix(expires), scanNullableTime(revoked), replaced.String, fromUnix(sessionCreated), fromUnix(lastSeen)
	user.Role, user.CreatedAt, user.UpdatedAt = domain.Role(role), fromUnix(userCreated), fromUnix(userUpdated)
	return session, user, nil
}

func (s *Store) Touch(ctx context.Context, tx repository.Tx, id string, now time.Time) error {
	result, err := execer(s, tx).ExecContext(ctx, `UPDATE sessions SET last_seen_at=? WHERE id=? AND revoked_at IS NULL AND expires_at>?`, unix(now), id, unix(now))
	return expectOne("touch session", result, err)
}

func (s *Store) Revoke(ctx context.Context, tx repository.Tx, id, replacement string, now time.Time) error {
	result, err := execer(s, tx).ExecContext(ctx, `UPDATE sessions SET revoked_at=?,replaced_by=? WHERE id=? AND revoked_at IS NULL`, unix(now), nullableString(replacement), id)
	return expectOne("revoke session", result, err)
}

func (s *Store) RevokeCommitted(ctx context.Context, id, replacement string, now time.Time) error {
	return s.Revoke(ctx, nil, id, replacement, now)
}

func (s *Store) RevokeAllForUser(ctx context.Context, tx repository.Tx, userID string, now time.Time) (int64, error) {
	result, err := execer(s, tx).ExecContext(ctx, `UPDATE sessions SET revoked_at=? WHERE user_id=? AND revoked_at IS NULL`, unix(now), userID)
	if err != nil {
		return 0, classify("revoke user sessions", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("revoke user sessions count: %w", err)
	}
	return count, nil
}

func (s *Store) DeleteExpired(ctx context.Context, tx repository.Tx, before time.Time, limit int) (int64, error) {
	if limit < 1 {
		return 0, fmt.Errorf("%w: cleanup limit must be positive", domain.ErrInvalid)
	}
	result, err := execer(s, tx).ExecContext(ctx, `DELETE FROM sessions WHERE id IN (SELECT id FROM sessions WHERE expires_at<? OR (revoked_at IS NOT NULL AND revoked_at<?) ORDER BY expires_at LIMIT ?)`, unix(before), unix(before), limit)
	if err != nil {
		return 0, classify("delete expired sessions", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	return count, nil
}
