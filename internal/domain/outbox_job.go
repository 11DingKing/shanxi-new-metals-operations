package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const outboxJobKind = "outbox_job"

var outboxJobStatuses = []string{"pending", "leased", "retry", "completed", "dead"}
var outboxJobTerminalStatuses = map[string]struct{}{"completed": {}, "dead": {}}

type OutboxJob struct {
	ID                 string
	FacilityID         string
	Code               string
	Status             string
	MaterialType       string
	QuantityMicrounits int64
	PurityPPM          int64
	Version            int64
	Metadata           map[string]string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

func NewOutboxJob(id, facilityID, code, materialType string, quantity int64, now time.Time) (OutboxJob, error) {
	value := OutboxJob{ID: strings.TrimSpace(id), FacilityID: strings.TrimSpace(facilityID), Code: strings.TrimSpace(code), MaterialType: strings.TrimSpace(materialType), QuantityMicrounits: quantity, Status: "pending", Version: 1, Metadata: map[string]string{}, CreatedAt: now.UTC(), UpdatedAt: now.UTC()}
	if err := value.Validate(); err != nil {
		return OutboxJob{}, err
	}
	return value, nil
}

func (v OutboxJob) Validate() error {
	var problems []error
	if v.ID == "" {
		problems = append(problems, fmt.Errorf("%w: id is required", ErrInvalid))
	}
	if v.FacilityID == "" {
		problems = append(problems, fmt.Errorf("%w: facility id is required", ErrInvalid))
	}
	if v.Code == "" {
		problems = append(problems, fmt.Errorf("%w: code is required", ErrInvalid))
	}
	if len(v.Code) > 96 {
		problems = append(problems, fmt.Errorf("%w: code exceeds 96 bytes", ErrInvalid))
	}
	if v.MaterialType == "" {
		problems = append(problems, fmt.Errorf("%w: material type is required", ErrInvalid))
	}
	if v.QuantityMicrounits < 0 {
		problems = append(problems, fmt.Errorf("%w: quantity cannot be negative", ErrInvalid))
	}
	if v.PurityPPM < 0 || v.PurityPPM > 1_000_000 {
		problems = append(problems, fmt.Errorf("%w: purity must be between zero and one million ppm", ErrInvalid))
	}
	if !outboxJobStatusKnown(v.Status) {
		problems = append(problems, fmt.Errorf("%w: unknown status %q", ErrInvalid, v.Status))
	}
	if v.Version < 1 {
		problems = append(problems, fmt.Errorf("%w: version must be positive", ErrInvalid))
	}
	if v.CreatedAt.IsZero() || v.UpdatedAt.IsZero() {
		problems = append(problems, fmt.Errorf("%w: timestamps are required", ErrInvalid))
	}
	if v.UpdatedAt.Before(v.CreatedAt) {
		problems = append(problems, fmt.Errorf("%w: updated time precedes created time", ErrInvalid))
	}
	return errors.Join(problems...)
}

func (v OutboxJob) Clone() OutboxJob {
	clone := v
	clone.Metadata = make(map[string]string, len(v.Metadata))
	for key, value := range v.Metadata {
		clone.Metadata[key] = value
	}
	return clone
}

func (v OutboxJob) IsTerminal() bool { _, ok := outboxJobTerminalStatuses[v.Status]; return ok }

func (v *OutboxJob) Transition(next string, now time.Time) error {
	if v == nil {
		return fmt.Errorf("%w: nil outbox_job", ErrInvalid)
	}
	next = strings.TrimSpace(next)
	if !outboxJobStatusKnown(next) {
		return fmt.Errorf("%w: unknown next status %q", ErrInvalid, next)
	}
	if v.Status == next {
		return nil
	}
	if v.IsTerminal() {
		return fmt.Errorf("%w: terminal status %q", ErrConflict, v.Status)
	}
	if !outboxJobTransitionAllowed(v.Status, next) {
		return fmt.Errorf("%w: transition %s -> %s", ErrConflict, v.Status, next)
	}
	if now.Before(v.UpdatedAt) {
		return fmt.Errorf("%w: transition time moved backwards", ErrInvalid)
	}
	v.Status = next
	v.Version++
	v.UpdatedAt = now.UTC()
	return v.Validate()
}

func outboxJobStatusKnown(status string) bool {
	for _, candidate := range outboxJobStatuses {
		if candidate == status {
			return true
		}
	}
	return false
}

func outboxJobTransitionAllowed(current, next string) bool {
	currentIndex, nextIndex := -1, -1
	for index, status := range outboxJobStatuses {
		if status == current {
			currentIndex = index
		}
		if status == next {
			nextIndex = index
		}
	}
	if currentIndex < 0 || nextIndex < 0 {
		return false
	}
	if next == "failed" || next == "cancelled" || next == "rejected" || next == "scrapped" || next == "voided" || next == "withdrawn" || next == "dead" || next == "suspended" {
		return true
	}
	return nextIndex == currentIndex+1
}

func OutboxJobAllowedStatuses() []string { return append([]string(nil), outboxJobStatuses...) }
