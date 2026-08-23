package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/clock"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/idgen"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/repository"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/security"
)

type AuthStore interface {
	repository.Transactor
	Create(context.Context, repository.Tx, domain.User) error
	GetByUsername(context.Context, repository.Tx, string) (domain.User, error)
	CreateSession(context.Context, repository.Tx, domain.Session) error
	GetByTokenHash(context.Context, repository.Tx, string) (domain.Session, domain.User, error)
	Touch(context.Context, repository.Tx, string, time.Time) error
	Revoke(context.Context, repository.Tx, string, string, time.Time) error
	RevokeCommitted(context.Context, string, string, time.Time) error
	DeleteExpired(context.Context, repository.Tx, time.Time, int) (int64, error)
}

type AuthService struct {
	store      AuthStore
	ids        idgen.Generator
	clock      clock.Clock
	sessionTTL time.Duration
}

func NewAuth(store AuthStore, ids idgen.Generator, current clock.Clock, sessionTTL time.Duration) (*AuthService, error) {
	if store == nil || ids == nil || current == nil {
		return nil, fmt.Errorf("auth dependencies are required")
	}
	if sessionTTL < time.Minute {
		return nil, fmt.Errorf("session ttl must be at least one minute")
	}
	return &AuthService{store: store, ids: ids, clock: current, sessionTTL: sessionTTL}, nil
}

type LoginInput struct{ Username, Password string }
type LoginResult struct {
	Token     string
	ExpiresAt time.Time
	Principal domain.Principal
}

func (s *AuthService) Bootstrap(ctx context.Context, username, password, displayName string, role domain.Role) error {
	if password == "" {
		return nil
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return err
	}
	id, err := s.ids.New("usr")
	if err != nil {
		return err
	}
	now := s.clock.Now()
	user := domain.User{ID: id, Username: strings.TrimSpace(username), PasswordHash: hash, DisplayName: strings.TrimSpace(displayName), Role: role, Active: true, CreatedAt: now, UpdatedAt: now}
	err = s.store.WithinTransaction(ctx, func(tx repository.Tx) error { return s.store.Create(ctx, tx, user) })
	if errors.Is(err, domain.ErrConflict) {
		return nil
	}
	return err
}

func (s *AuthService) Login(ctx context.Context, input LoginInput) (LoginResult, error) {
	input.Username = strings.TrimSpace(input.Username)
	if input.Username == "" || input.Password == "" {
		return LoginResult{}, fmt.Errorf("%w: username and password are required", domain.ErrInvalid)
	}
	var result LoginResult
	err := s.store.WithinTransaction(ctx, func(tx repository.Tx) error {
		user, err := s.store.GetByUsername(ctx, tx, input.Username)
		if err != nil {
			return fmt.Errorf("%w: invalid credentials", domain.ErrUnauthorized)
		}
		if !user.Active {
			return fmt.Errorf("%w: account is inactive", domain.ErrForbidden)
		}
		if err := security.ComparePassword(user.PasswordHash, input.Password); err != nil {
			return fmt.Errorf("%w: invalid credentials", domain.ErrUnauthorized)
		}
		plain, hash, err := security.NewToken()
		if err != nil {
			return err
		}
		sessionID, err := s.ids.New("ses")
		if err != nil {
			return err
		}
		now := s.clock.Now()
		session := domain.Session{ID: sessionID, UserID: user.ID, TokenHash: hash, ExpiresAt: now.Add(s.sessionTTL), CreatedAt: now, LastSeenAt: now}
		if err := s.store.CreateSession(ctx, tx, session); err != nil {
			return err
		}
		result = LoginResult{Token: plain, ExpiresAt: session.ExpiresAt, Principal: domain.Principal{UserID: user.ID, Username: user.Username, DisplayName: user.DisplayName, Role: user.Role, SessionID: session.ID}}
		return nil
	})
	return result, err
}

func (s *AuthService) Authenticate(ctx context.Context, token string) (domain.Principal, error) {
	if strings.TrimSpace(token) == "" {
		return domain.Principal{}, domain.ErrUnauthorized
	}
	now := s.clock.Now()
	var principal domain.Principal
	err := s.store.WithinTransaction(ctx, func(tx repository.Tx) error {
		session, user, err := s.store.GetByTokenHash(ctx, tx, security.HashToken(token))
		if err != nil {
			return fmt.Errorf("%w: session not found", domain.ErrUnauthorized)
		}
		if !session.ActiveAt(now) {
			return fmt.Errorf("%w: session expired or revoked", domain.ErrUnauthorized)
		}
		if !user.Active {
			return fmt.Errorf("%w: account inactive", domain.ErrForbidden)
		}
		if now.Sub(session.LastSeenAt) >= time.Minute {
			if err := s.store.Touch(ctx, tx, session.ID, now); err != nil {
				return err
			}
		}
		principal = domain.Principal{UserID: user.ID, Username: user.Username, DisplayName: user.DisplayName, Role: user.Role, SessionID: session.ID}
		return nil
	})
	return principal, err
}

func (s *AuthService) Rotate(ctx context.Context, token string) (LoginResult, error) {
	if token == "" {
		return LoginResult{}, domain.ErrUnauthorized
	}
	now := s.clock.Now()
	var result LoginResult
	var old domain.Session
	var user domain.User
	var next domain.Session
	var plain string
	err := s.store.WithinTransaction(ctx, func(tx repository.Tx) error {
		var err error
		old, user, err = s.store.GetByTokenHash(ctx, tx, security.HashToken(token))
		if err != nil || !old.ActiveAt(now) {
			return domain.ErrUnauthorized
		}
		var hash string
		plain, hash, err = security.NewToken()
		if err != nil {
			return err
		}
		id, err := s.ids.New("ses")
		if err != nil {
			return err
		}
		next = domain.Session{ID: id, UserID: user.ID, TokenHash: hash, ExpiresAt: now.Add(s.sessionTTL), CreatedAt: now, LastSeenAt: now}
		return nil
	})
	if err != nil {
		return result, err
	}
	if err := s.store.RevokeCommitted(ctx, old.ID, next.ID, now); err != nil {
		return result, err
	}
	err = s.store.WithinTransaction(ctx, func(tx repository.Tx) error {
		return s.store.CreateSession(ctx, tx, next)
	})
	if err != nil {
		return result, err
	}
	result = LoginResult{Token: plain, ExpiresAt: next.ExpiresAt, Principal: domain.Principal{UserID: user.ID, Username: user.Username, DisplayName: user.DisplayName, Role: user.Role, SessionID: next.ID}}
	return result, err
}

func (s *AuthService) Logout(ctx context.Context, principal domain.Principal) error {
	return s.store.WithinTransaction(ctx, func(tx repository.Tx) error { return s.store.Revoke(ctx, tx, principal.SessionID, "", s.clock.Now()) })
}
func (s *AuthService) Cleanup(ctx context.Context, retention time.Duration, limit int) (int64, error) {
	var count int64
	err := s.store.WithinTransaction(ctx, func(tx repository.Tx) error {
		var err error
		count, err = s.store.DeleteExpired(ctx, tx, s.clock.Now().Add(-retention), limit)
		return err
	})
	return count, err
}
