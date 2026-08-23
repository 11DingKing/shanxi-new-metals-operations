package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
)

type Tx interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type Transactor interface {
	WithinTransaction(context.Context, func(Tx) error) error
	ReadOnly(context.Context, func(Tx) error) error
	Ping(context.Context) error
	Close() error
}

type UserRepository interface {
	Create(context.Context, Tx, domain.User) error
	Get(context.Context, Tx, string) (domain.User, error)
	GetByUsername(context.Context, Tx, string) (domain.User, error)
	SetActive(context.Context, Tx, string, bool, time.Time) error
}

type SessionRepository interface {
	Create(context.Context, Tx, domain.Session) error
	GetByTokenHash(context.Context, Tx, string) (domain.Session, domain.User, error)
	Touch(context.Context, Tx, string, time.Time) error
	Revoke(context.Context, Tx, string, string, time.Time) error
	RevokeAllForUser(context.Context, Tx, string, time.Time) (int64, error)
	DeleteExpired(context.Context, Tx, time.Time, int) (int64, error)
}

type AuditRecord struct {
	ID, ActorID, Action, ObjectType, ObjectID, Result, RequestID string
	Detail                                                       map[string]string
	CreatedAt                                                    time.Time
}

type AuditRepository interface {
	Append(context.Context, Tx, AuditRecord) error
	ListForObject(context.Context, Tx, string, string, int) ([]AuditRecord, error)
}

type Job struct {
	ID, Kind, AggregateID, Payload, Status, LeaseOwner string
	Attempt, MaxAttempts                               int
	AvailableAt, LeaseUntil, CreatedAt, UpdatedAt      time.Time
	LastError                                          string
}

type JobRepository interface {
	Enqueue(context.Context, Tx, Job) error
	Claim(context.Context, string, []string, time.Time, time.Duration) (Job, error)
	Complete(context.Context, string, string, time.Time) error
	Retry(context.Context, string, string, error, time.Time, time.Duration) error
	Dead(context.Context, string, string, error, time.Time) error
	RecoverExpired(context.Context, time.Time) (int64, error)
}

type TraceRepository interface {
	Genealogy(context.Context, Tx, string, int) (domain.Genealogy, error)
}

type QualitySample struct {
	ID, LotID, SampleCode, SpecificationCode, Status string
	Version                                          int64
	CreatedAt, UpdatedAt                             time.Time
}
type QualityResult struct {
	ID, SampleID, Metric, TesterID       string
	ValueMicrounits                      int64
	MinimumMicrounits, MaximumMicrounits *int64
	Passed                               bool
	TestedAt                             time.Time
}
