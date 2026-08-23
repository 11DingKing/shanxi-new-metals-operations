package domain

import (
	"fmt"
	"strings"
	"time"
)

type Role string

const (
	RoleOperator        Role = "operator"
	RoleQualityEngineer Role = "quality_engineer"
	RoleChainAuditor    Role = "chain_auditor"
)

func (r Role) Valid() bool {
	return r == RoleOperator || r == RoleQualityEngineer || r == RoleChainAuditor
}

type User struct {
	ID           string
	Username     string
	PasswordHash string
	DisplayName  string
	Role         Role
	Active       bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (u User) Validate() error {
	validation := &ValidationError{}
	if strings.TrimSpace(u.ID) == "" {
		validation.Add("id", "required", "user id is required")
	}
	if len(strings.TrimSpace(u.Username)) < 3 {
		validation.Add("username", "min_length", "username must contain at least three characters")
	}
	if u.PasswordHash == "" {
		validation.Add("password_hash", "required", "password hash is required")
	}
	if strings.TrimSpace(u.DisplayName) == "" {
		validation.Add("display_name", "required", "display name is required")
	}
	if !u.Role.Valid() {
		validation.Add("role", "enum", fmt.Sprintf("unsupported role %q", u.Role))
	}
	if u.CreatedAt.IsZero() || u.UpdatedAt.IsZero() {
		validation.Add("timestamps", "required", "created and updated times are required")
	}
	return validation.OrNil()
}

type Session struct {
	ID         string
	UserID     string
	TokenHash  string
	ExpiresAt  time.Time
	RevokedAt  *time.Time
	ReplacedBy string
	CreatedAt  time.Time
	LastSeenAt time.Time
}

func (s Session) ActiveAt(now time.Time) bool {
	return s.RevokedAt == nil && now.Before(s.ExpiresAt)
}

func (s Session) Validate() error {
	validation := &ValidationError{}
	if s.ID == "" {
		validation.Add("id", "required", "session id is required")
	}
	if s.UserID == "" {
		validation.Add("user_id", "required", "session owner is required")
	}
	if len(s.TokenHash) != 64 {
		validation.Add("token_hash", "sha256", "session token hash must be a SHA-256 hex digest")
	}
	if !s.ExpiresAt.After(s.CreatedAt) {
		validation.Add("expires_at", "after_created", "expiry must follow creation")
	}
	if s.LastSeenAt.Before(s.CreatedAt) {
		validation.Add("last_seen_at", "not_before_created", "last seen time precedes creation")
	}
	return validation.OrNil()
}

type Principal struct {
	UserID      string
	Username    string
	DisplayName string
	Role        Role
	SessionID   string
}

func (p Principal) Require(roles ...Role) error {
	if p.UserID == "" {
		return ErrUnauthorized
	}
	for _, role := range roles {
		if p.Role == role {
			return nil
		}
	}
	return fmt.Errorf("%w: role %s is not permitted", ErrForbidden, p.Role)
}
