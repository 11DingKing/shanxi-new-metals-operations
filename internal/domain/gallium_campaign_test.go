package domain

import (
	"errors"
	"testing"
	"time"
)

func TestGalliumCampaignLifecycle(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	value, err := NewGalliumCampaign("id-1", "facility-1", "CODE-1", "gallium_campaign", 1000, now)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if value.Status != "planned" {
		t.Fatalf("status = %q", value.Status)
	}
	statuses := GalliumCampaignAllowedStatuses()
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

func TestGalliumCampaignValidationAndClone(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	_, err := NewGalliumCampaign("", "", "", "", -1, now)
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}
	value, err := NewGalliumCampaign("id-2", "facility-2", "CODE-2", "gallium_campaign", 2500, now)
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
	if err := value.Transition("charging", now.Add(-time.Minute)); err == nil {
		t.Fatal("expected backwards time rejection")
	}
}

func TestGalliumCampaignKnownStatusesAreDefensiveCopies(t *testing.T) {
	statuses := GalliumCampaignAllowedStatuses()
	if len(statuses) == 0 {
		t.Fatal("status catalog is empty")
	}
	original := append([]string(nil), statuses...)
	statuses[0] = "corrupted"
	again := GalliumCampaignAllowedStatuses()
	if again[0] != original[0] {
		t.Fatal("status catalog shares caller storage")
	}
	for _, status := range original {
		if status == "" {
			t.Fatal("status catalog contains an empty value")
		}
	}
}

func TestGalliumCampaignRejectsInvalidFields(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	base, err := NewGalliumCampaign("id-3", "facility-3", "CODE-3", "gallium_campaign", 3000, now)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		mutate func(*GalliumCampaign)
	}{
		{"missing id", func(v *GalliumCampaign) { v.ID = "" }},
		{"missing facility", func(v *GalliumCampaign) { v.FacilityID = "" }},
		{"missing code", func(v *GalliumCampaign) { v.Code = "" }},
		{"long code", func(v *GalliumCampaign) { v.Code = string(make([]byte, 97)) }},
		{"missing material type", func(v *GalliumCampaign) { v.MaterialType = "" }},
		{"negative quantity", func(v *GalliumCampaign) { v.QuantityMicrounits = -1 }},
		{"negative purity", func(v *GalliumCampaign) { v.PurityPPM = -1 }},
		{"excess purity", func(v *GalliumCampaign) { v.PurityPPM = 1_000_001 }},
		{"zero version", func(v *GalliumCampaign) { v.Version = 0 }},
		{"missing created time", func(v *GalliumCampaign) { v.CreatedAt = time.Time{} }},
		{"missing updated time", func(v *GalliumCampaign) { v.UpdatedAt = time.Time{} }},
		{"updated before created", func(v *GalliumCampaign) { v.UpdatedAt = v.CreatedAt.Add(-time.Second) }},
		{"unknown status", func(v *GalliumCampaign) { v.Status = "unknown" }},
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

func TestGalliumCampaignTerminalStateIsImmutable(t *testing.T) {
	now := time.Date(2026, 8, 23, 9, 0, 0, 0, time.UTC)
	value, err := NewGalliumCampaign("id-4", "facility-4", "CODE-4", "gallium_campaign", 4000, now)
	if err != nil {
		t.Fatal(err)
	}
	statuses := GalliumCampaignAllowedStatuses()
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
