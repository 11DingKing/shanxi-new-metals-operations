package domain

import (
	"errors"
	"fmt"
)

var (
	ErrInvalid      = errors.New("invalid input")
	ErrNotFound     = errors.New("not found")
	ErrConflict     = errors.New("conflict")
	ErrUnauthorized = errors.New("unauthorized")
	ErrForbidden    = errors.New("forbidden")
	ErrUnavailable  = errors.New("temporarily unavailable")
)

type FieldViolation struct {
	Field   string
	Rule    string
	Message string
}

func (v FieldViolation) Error() string {
	if v.Message != "" {
		return fmt.Sprintf("%s: %s", v.Field, v.Message)
	}
	return fmt.Sprintf("%s violates %s", v.Field, v.Rule)
}

type ValidationError struct{ Violations []FieldViolation }

func (e *ValidationError) Error() string {
	if e == nil || len(e.Violations) == 0 {
		return ErrInvalid.Error()
	}
	return fmt.Sprintf("%s: %v", ErrInvalid, e.Violations)
}

func (e *ValidationError) Unwrap() error { return ErrInvalid }

func (e *ValidationError) Add(field, rule, message string) {
	e.Violations = append(e.Violations, FieldViolation{Field: field, Rule: rule, Message: message})
}

func (e *ValidationError) OrNil() error {
	if e == nil || len(e.Violations) == 0 {
		return nil
	}
	return e
}

type ConflictError struct {
	Resource string
	Key      string
	Cause    error
}

func (e *ConflictError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s %s conflicts: %v", e.Resource, e.Key, e.Cause)
	}
	return fmt.Sprintf("%s %s conflicts", e.Resource, e.Key)
}

func (e *ConflictError) Unwrap() error { return errors.Join(ErrConflict, e.Cause) }

type NotFoundError struct{ Resource, Key string }

func (e *NotFoundError) Error() string { return fmt.Sprintf("%s %s was not found", e.Resource, e.Key) }
func (e *NotFoundError) Unwrap() error { return ErrNotFound }

type RetryableError struct {
	Operation string
	Cause     error
}

func (e *RetryableError) Error() string {
	return fmt.Sprintf("%s is retryable: %v", e.Operation, e.Cause)
}
func (e *RetryableError) Unwrap() error { return errors.Join(ErrUnavailable, e.Cause) }

func Classify(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, ErrInvalid):
		return "invalid"
	case errors.Is(err, ErrNotFound):
		return "not_found"
	case errors.Is(err, ErrConflict):
		return "conflict"
	case errors.Is(err, ErrUnauthorized):
		return "unauthorized"
	case errors.Is(err, ErrForbidden):
		return "forbidden"
	case errors.Is(err, ErrUnavailable):
		return "unavailable"
	default:
		return "internal"
	}
}
