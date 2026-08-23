package domain

import (
	"errors"
	"testing"
	"time"
)

func TestQualitySampleLifecycle(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	value, err := NewQualitySample("id-1", "facility-1", "CODE-1", "quality_sample", 1000, now)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if value.Status != "collected" {
		t.Fatalf("status = %q", value.Status)
	}
	statuses := QualitySampleAllowedStatuses()
	if len(statuses) < 3 {
		t.Fatalf("statuses = %v", statuses)
	}
	for _, next := range statuses[1:] {
		if value.IsTerminal() {
			break
		}
		if err := value.Transition(next, now.Add(time.Duration(value.Version)*time.Minute)); err != nil {
			if next == "failed" || next == "cancelled" || next == "rejected" || next == "scrapped" || next == "voided" || next == "withdrawn" || next == "dead" || next == "suspended" {
				continue
			}
			t.Fatalf("transition to %s: %v", next, err)
		}
	}
}

func TestQualitySampleValidationAndClone(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	_, err := NewQualitySample("", "", "", "", -1, now)
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}
	value, err := NewQualitySample("id-2", "facility-2", "CODE-2", "quality_sample", 2500, now)
	if err != nil {
		t.Fatal(err)
	}
	value.Metadata["heat"] = "H-9"
	clone := value.Clone()
	clone.Metadata["heat"] = "changed"
	if value.Metadata["heat"] != "H-9" {
		t.Fatal("clone shares metadata map")
	}
	if err := value.Transition("not-a-status", now.Add(time.Minute)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown transition: %v", err)
	}
	if err := value.Transition("testing", now.Add(-time.Minute)); err == nil {
		t.Fatal("expected backwards time rejection")
	}
}

func TestQualitySampleKnownStatusesAreDefensiveCopies(t *testing.T) {
	statuses := QualitySampleAllowedStatuses()
	if len(statuses) == 0 {
		t.Fatal("status catalog is empty")
	}
	original := append([]string(nil), statuses...)
	statuses[0] = "corrupted"
	again := QualitySampleAllowedStatuses()
	if again[0] != original[0] {
		t.Fatal("status catalog shares caller storage")
	}
	for _, status := range original {
		if status == "" {
			t.Fatal("status catalog contains an empty value")
		}
	}
}

func TestQualitySampleRejectsInvalidFields(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	base, err := NewQualitySample("id-3", "facility-3", "CODE-3", "quality_sample", 3000, now)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		mutate func(*QualitySample)
	}{
		{"missing id", func(v *QualitySample) { v.ID = "" }},
		{"missing facility", func(v *QualitySample) { v.FacilityID = "" }},
		{"missing code", func(v *QualitySample) { v.Code = "" }},
		{"long code", func(v *QualitySample) { v.Code = string(make([]byte, 97)) }},
		{"missing material type", func(v *QualitySample) { v.MaterialType = "" }},
		{"negative quantity", func(v *QualitySample) { v.QuantityMicrounits = -1 }},
		{"negative purity", func(v *QualitySample) { v.PurityPPM = -1 }},
		{"excess purity", func(v *QualitySample) { v.PurityPPM = 1_000_001 }},
		{"zero version", func(v *QualitySample) { v.Version = 0 }},
		{"missing created time", func(v *QualitySample) { v.CreatedAt = time.Time{} }},
		{"missing updated time", func(v *QualitySample) { v.UpdatedAt = time.Time{} }},
		{"updated before created", func(v *QualitySample) { v.UpdatedAt = v.CreatedAt.Add(-time.Second) }},
		{"unknown status", func(v *QualitySample) { v.Status = "unknown" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			value := base.Clone()
			test.mutate(&value)
			if err := value.Validate(); !errors.Is(err, ErrInvalid) {
				t.Fatalf("expected invalid error, got %v", err)
			}
		})
	}
}

func TestQualitySampleTerminalStateIsImmutable(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	value, err := NewQualitySample("id-4", "facility-4", "CODE-4", "quality_sample", 4000, now)
	if err != nil {
		t.Fatal(err)
	}
	statuses := QualitySampleAllowedStatuses()
	for _, next := range statuses[1:] {
		if value.IsTerminal() {
			break
		}
		if err := value.Transition(next, value.UpdatedAt.Add(time.Minute)); err != nil {
			if errors.Is(err, ErrConflict) {
				continue
			}
			t.Fatal(err)
		}
	}
	if value.IsTerminal() {
		previous := value.Clone()
		if err := value.Transition(statuses[0], value.UpdatedAt.Add(time.Minute)); !errors.Is(err, ErrConflict) {
			t.Fatalf("terminal transition error = %v", err)
		}
		if value.Status != previous.Status || value.Version != previous.Version {
			t.Fatal("failed transition mutated value")
		}
	}
}
