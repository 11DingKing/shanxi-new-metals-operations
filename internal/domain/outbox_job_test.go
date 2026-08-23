package domain

import (
	"errors"
	"testing"
	"time"
)

func TestOutboxJobLifecycle(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	value, err := NewOutboxJob("id-1", "facility-1", "CODE-1", "outbox_job", 1000, now)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if value.Status != "pending" {
		t.Fatalf("status = %q", value.Status)
	}
	statuses := OutboxJobAllowedStatuses()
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

func TestOutboxJobValidationAndClone(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	_, err := NewOutboxJob("", "", "", "", -1, now)
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}
	value, err := NewOutboxJob("id-2", "facility-2", "CODE-2", "outbox_job", 2500, now)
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
	if err := value.Transition("leased", now.Add(-time.Minute)); err == nil {
		t.Fatal("expected backwards time rejection")
	}
}

func TestOutboxJobKnownStatusesAreDefensiveCopies(t *testing.T) {
	statuses := OutboxJobAllowedStatuses()
	if len(statuses) == 0 {
		t.Fatal("status catalog is empty")
	}
	original := append([]string(nil), statuses...)
	statuses[0] = "corrupted"
	again := OutboxJobAllowedStatuses()
	if again[0] != original[0] {
		t.Fatal("status catalog shares caller storage")
	}
	for _, status := range original {
		if status == "" {
			t.Fatal("status catalog contains an empty value")
		}
	}
}

func TestOutboxJobRejectsInvalidFields(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	base, err := NewOutboxJob("id-3", "facility-3", "CODE-3", "outbox_job", 3000, now)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		mutate func(*OutboxJob)
	}{
		{"missing id", func(v *OutboxJob) { v.ID = "" }},
		{"missing facility", func(v *OutboxJob) { v.FacilityID = "" }},
		{"missing code", func(v *OutboxJob) { v.Code = "" }},
		{"long code", func(v *OutboxJob) { v.Code = string(make([]byte, 97)) }},
		{"missing material type", func(v *OutboxJob) { v.MaterialType = "" }},
		{"negative quantity", func(v *OutboxJob) { v.QuantityMicrounits = -1 }},
		{"negative purity", func(v *OutboxJob) { v.PurityPPM = -1 }},
		{"excess purity", func(v *OutboxJob) { v.PurityPPM = 1_000_001 }},
		{"zero version", func(v *OutboxJob) { v.Version = 0 }},
		{"missing created time", func(v *OutboxJob) { v.CreatedAt = time.Time{} }},
		{"missing updated time", func(v *OutboxJob) { v.UpdatedAt = time.Time{} }},
		{"updated before created", func(v *OutboxJob) { v.UpdatedAt = v.CreatedAt.Add(-time.Second) }},
		{"unknown status", func(v *OutboxJob) { v.Status = "unknown" }},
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

func TestOutboxJobTerminalStateIsImmutable(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	value, err := NewOutboxJob("id-4", "facility-4", "CODE-4", "outbox_job", 4000, now)
	if err != nil {
		t.Fatal(err)
	}
	statuses := OutboxJobAllowedStatuses()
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
