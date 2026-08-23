package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const qualitySampleKind = "quality_sample"

var qualitySampleStatuses = []string{"collected", "testing", "passed", "failed", "voided"}
var qualitySampleTerminalStatuses = map[string]struct{}{"passed": {}, "failed": {}, "voided": {}}

type QualitySample struct {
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

func NewQualitySample(id, facilityID, code, materialType string, quantity int64, now time.Time) (QualitySample, error) {
	value := QualitySample{ID: strings.TrimSpace(id), FacilityID: strings.TrimSpace(facilityID), Code: strings.TrimSpace(code), MaterialType: strings.TrimSpace(materialType), QuantityMicrounits: quantity, Status: "collected", Version: 1, Metadata: map[string]string{}, CreatedAt: now.UTC(), UpdatedAt: now.UTC()}
	if err := value.Validate(); err != nil {
		return QualitySample{}, err
	}
	return value, nil
}

func (v QualitySample) Validate() error {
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
	if !qualitySampleStatusKnown(v.Status) {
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

func (v QualitySample) Clone() QualitySample {
	clone := v
	clone.Metadata = make(map[string]string, len(v.Metadata))
	for key, value := range v.Metadata {
		clone.Metadata[key] = value
	}
	return clone
}

func (v QualitySample) IsTerminal() bool { _, ok := qualitySampleTerminalStatuses[v.Status]; return ok }

func (v *QualitySample) Transition(next string, now time.Time) error {
	if v == nil {
		return fmt.Errorf("%w: nil quality_sample", ErrInvalid)
	}
	next = strings.TrimSpace(next)
	if !qualitySampleStatusKnown(next) {
		return fmt.Errorf("%w: unknown next status %q", ErrInvalid, next)
	}
	if v.Status == next {
		return nil
	}
	if v.IsTerminal() {
		return fmt.Errorf("%w: terminal status %q", ErrConflict, v.Status)
	}
	if !qualitySampleTransitionAllowed(v.Status, next) {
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

func qualitySampleStatusKnown(status string) bool {
	for _, candidate := range qualitySampleStatuses {
		if candidate == status {
			return true
		}
	}
	return false
}

func qualitySampleTransitionAllowed(current, next string) bool {
	currentIndex, nextIndex := -1, -1
	for index, status := range qualitySampleStatuses {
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

func QualitySampleAllowedStatuses() []string { return append([]string(nil), qualitySampleStatuses...) }
