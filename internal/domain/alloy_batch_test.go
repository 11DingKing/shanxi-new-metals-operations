package domain

import (
	"errors"
	"testing"
	"time"
)

func TestAlloyBatchLifecycle(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	value, err := NewAlloyBatch("id-1", "facility-1", "CODE-1", "alloy_batch", 1000, now)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if value.Status != "planned" {
		t.Fatalf("status = %q", value.Status)
	}
	statuses := AlloyBatchAllowedStatuses()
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

func TestAlloyBatchValidationAndClone(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	_, err := NewAlloyBatch("", "", "", "", -1, now)
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}
	value, err := NewAlloyBatch("id-2", "facility-2", "CODE-2", "alloy_batch", 2500, now)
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
	if err := value.Transition("blending", now.Add(-time.Minute)); err == nil {
		t.Fatal("expected backwards time rejection")
	}
}

func TestAlloyBatchKnownStatusesAreDefensiveCopies(t *testing.T) {
	statuses := AlloyBatchAllowedStatuses()
	if len(statuses) == 0 {
		t.Fatal("status catalog is empty")
	}
	original := append([]string(nil), statuses...)
	statuses[0] = "corrupted"
	again := AlloyBatchAllowedStatuses()
	if again[0] != original[0] {
		t.Fatal("status catalog shares caller storage")
	}
	for _, status := range original {
		if status == "" {
			t.Fatal("status catalog contains an empty value")
		}
	}
}

func TestAlloyBatchRejectsInvalidFields(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	base, err := NewAlloyBatch("id-3", "facility-3", "CODE-3", "alloy_batch", 3000, now)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		mutate func(*AlloyBatch)
	}{
		{"missing id", func(v *AlloyBatch) { v.ID = "" }},
		{"missing facility", func(v *AlloyBatch) { v.FacilityID = "" }},
		{"missing code", func(v *AlloyBatch) { v.Code = "" }},
		{"long code", func(v *AlloyBatch) { v.Code = string(make([]byte, 97)) }},
		{"missing material type", func(v *AlloyBatch) { v.MaterialType = "" }},
		{"negative quantity", func(v *AlloyBatch) { v.QuantityMicrounits = -1 }},
		{"negative purity", func(v *AlloyBatch) { v.PurityPPM = -1 }},
		{"excess purity", func(v *AlloyBatch) { v.PurityPPM = 1_000_001 }},
		{"zero version", func(v *AlloyBatch) { v.Version = 0 }},
		{"missing created time", func(v *AlloyBatch) { v.CreatedAt = time.Time{} }},
		{"missing updated time", func(v *AlloyBatch) { v.UpdatedAt = time.Time{} }},
		{"updated before created", func(v *AlloyBatch) { v.UpdatedAt = v.CreatedAt.Add(-time.Second) }},
		{"unknown status", func(v *AlloyBatch) { v.Status = "unknown" }},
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

func TestAlloyBatchTerminalStateIsImmutable(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	value, err := NewAlloyBatch("id-4", "facility-4", "CODE-4", "alloy_batch", 4000, now)
	if err != nil {
		t.Fatal(err)
	}
	statuses := AlloyBatchAllowedStatuses()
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
