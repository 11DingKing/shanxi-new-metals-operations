package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const materialLotKind = "material_lot"

var materialLotStatuses = []string{"registered", "reserved", "processing", "quarantined", "released", "consumed", "rejected"}
var materialLotTerminalStatuses = map[string]struct{}{"consumed": {}, "rejected": {}}

type MaterialLot struct {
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

func NewMaterialLot(id, facilityID, code, materialType string, quantity int64, now time.Time) (MaterialLot, error) {
	value := MaterialLot{ID: strings.TrimSpace(id), FacilityID: strings.TrimSpace(facilityID), Code: strings.TrimSpace(code), MaterialType: strings.TrimSpace(materialType), QuantityMicrounits: quantity, Status: "registered", Version: 1, Metadata: map[string]string{}, CreatedAt: now.UTC(), UpdatedAt: now.UTC()}
	if err := value.Validate(); err != nil {
		return MaterialLot{}, err
	}
	return value, nil
}

func (v MaterialLot) Validate() error {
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
	if !materialLotStatusKnown(v.Status) {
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

func (v MaterialLot) Clone() MaterialLot {
	clone := v
	clone.Metadata = make(map[string]string, len(v.Metadata))
	for key, value := range v.Metadata {
		clone.Metadata[key] = value
	}
	return clone
}

func (v MaterialLot) IsTerminal() bool { _, ok := materialLotTerminalStatuses[v.Status]; return ok }

func (v *MaterialLot) Transition(next string, now time.Time) error {
	if v == nil {
		return fmt.Errorf("%w: nil material_lot", ErrInvalid)
	}
	next = strings.TrimSpace(next)
	if !materialLotStatusKnown(next) {
		return fmt.Errorf("%w: unknown next status %q", ErrInvalid, next)
	}
	if v.Status == next {
		return nil
	}
	if v.IsTerminal() {
		return fmt.Errorf("%w: terminal status %q", ErrConflict, v.Status)
	}
	if !materialLotTransitionAllowed(v.Status, next) {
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

func materialLotStatusKnown(status string) bool {
	for _, candidate := range materialLotStatuses {
		if candidate == status {
			return true
		}
	}
	return false
}

func materialLotTransitionAllowed(current, next string) bool {
	if current == "registered" && (next == "quarantined" || next == "released") {
		return true
	}
	currentIndex, nextIndex := -1, -1
	for index, status := range materialLotStatuses {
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

func MaterialLotAllowedStatuses() []string { return append([]string(nil), materialLotStatuses...) }
