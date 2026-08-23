package domain

import (
	"errors"
	"testing"
	"time"
)

func TestAuditEventLifecycle(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	value, err := NewAuditEvent("id-1", "facility-1", "CODE-1", "audit_event", 1000, now)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if value.Status != "recorded" {
		t.Fatalf("status = %q", value.Status)
	}
	statuses := AuditEventAllowedStatuses()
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

func TestAuditEventValidationAndClone(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	_, err := NewAuditEvent("", "", "", "", -1, now)
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}
	value, err := NewAuditEvent("id-2", "facility-2", "CODE-2", "audit_event", 2500, now)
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
	if err := value.Transition("exported", now.Add(-time.Minute)); err == nil {
		t.Fatal("expected backwards time rejection")
	}
}

func TestAuditEventKnownStatusesAreDefensiveCopies(t *testing.T) {
	statuses := AuditEventAllowedStatuses()
	if len(statuses) == 0 {
		t.Fatal("status catalog is empty")
	}
	original := append([]string(nil), statuses...)
	statuses[0] = "corrupted"
	again := AuditEventAllowedStatuses()
	if again[0] != original[0] {
		t.Fatal("status catalog shares caller storage")
	}
	for _, status := range original {
		if status == "" {
			t.Fatal("status catalog contains an empty value")
		}
	}
}

func TestAuditEventRejectsInvalidFields(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	base, err := NewAuditEvent("id-3", "facility-3", "CODE-3", "audit_event", 3000, now)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		mutate func(*AuditEvent)
	}{
		{"missing id", func(v *AuditEvent) { v.ID = "" }},
		{"missing facility", func(v *AuditEvent) { v.FacilityID = "" }},
		{"missing code", func(v *AuditEvent) { v.Code = "" }},
		{"long code", func(v *AuditEvent) { v.Code = string(make([]byte, 97)) }},
		{"missing material type", func(v *AuditEvent) { v.MaterialType = "" }},
		{"negative quantity", func(v *AuditEvent) { v.QuantityMicrounits = -1 }},
		{"negative purity", func(v *AuditEvent) { v.PurityPPM = -1 }},
		{"excess purity", func(v *AuditEvent) { v.PurityPPM = 1_000_001 }},
		{"zero version", func(v *AuditEvent) { v.Version = 0 }},
		{"missing created time", func(v *AuditEvent) { v.CreatedAt = time.Time{} }},
		{"missing updated time", func(v *AuditEvent) { v.UpdatedAt = time.Time{} }},
		{"updated before created", func(v *AuditEvent) { v.UpdatedAt = v.CreatedAt.Add(-time.Second) }},
		{"unknown status", func(v *AuditEvent) { v.Status = "unknown" }},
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

func TestAuditEventTerminalStateIsImmutable(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	value, err := NewAuditEvent("id-4", "facility-4", "CODE-4", "audit_event", 4000, now)
	if err != nil {
		t.Fatal(err)
	}
	statuses := AuditEventAllowedStatuses()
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
