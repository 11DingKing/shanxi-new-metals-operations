package domain

import (
	"errors"
	"testing"
	"time"
)

func TestRailPartLifecycle(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	value, err := NewRailPart("id-1", "facility-1", "CODE-1", "rail_part", 1000, now)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if value.Status != "machined" {
		t.Fatalf("status = %q", value.Status)
	}
	statuses := RailPartAllowedStatuses()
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

func TestRailPartValidationAndClone(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	_, err := NewRailPart("", "", "", "", -1, now)
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}
	value, err := NewRailPart("id-2", "facility-2", "CODE-2", "rail_part", 2500, now)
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

func TestRailPartKnownStatusesAreDefensiveCopies(t *testing.T) {
	statuses := RailPartAllowedStatuses()
	if len(statuses) == 0 {
		t.Fatal("status catalog is empty")
	}
	original := append([]string(nil), statuses...)
	statuses[0] = "corrupted"
	again := RailPartAllowedStatuses()
	if again[0] != original[0] {
		t.Fatal("status catalog shares caller storage")
	}
	for _, status := range original {
		if status == "" {
			t.Fatal("status catalog contains an empty value")
		}
	}
}

func TestRailPartRejectsInvalidFields(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	base, err := NewRailPart("id-3", "facility-3", "CODE-3", "rail_part", 3000, now)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		mutate func(*RailPart)
	}{
		{"missing id", func(v *RailPart) { v.ID = "" }},
		{"missing facility", func(v *RailPart) { v.FacilityID = "" }},
		{"missing code", func(v *RailPart) { v.Code = "" }},
		{"long code", func(v *RailPart) { v.Code = string(make([]byte, 97)) }},
		{"missing material type", func(v *RailPart) { v.MaterialType = "" }},
		{"negative quantity", func(v *RailPart) { v.QuantityMicrounits = -1 }},
		{"negative purity", func(v *RailPart) { v.PurityPPM = -1 }},
		{"excess purity", func(v *RailPart) { v.PurityPPM = 1_000_001 }},
		{"zero version", func(v *RailPart) { v.Version = 0 }},
		{"missing created time", func(v *RailPart) { v.CreatedAt = time.Time{} }},
		{"missing updated time", func(v *RailPart) { v.UpdatedAt = time.Time{} }},
		{"updated before created", func(v *RailPart) { v.UpdatedAt = v.CreatedAt.Add(-time.Second) }},
		{"unknown status", func(v *RailPart) { v.Status = "unknown" }},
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

func TestRailPartTerminalStateIsImmutable(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	value, err := NewRailPart("id-4", "facility-4", "CODE-4", "rail_part", 4000, now)
	if err != nil {
		t.Fatal(err)
	}
	statuses := RailPartAllowedStatuses()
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
