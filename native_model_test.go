package main

import (
	"encoding/json"
	"os"
	"testing"
)

// This is a local draft contract, not a fabricated native published snapshot.
// Actual platform API create/publish/export and binding remain required.
func TestNetatmoNativeDraftMatchesTelemetry(t *testing.T) {
	raw, err := os.ReadFile("docs/netatmo-namain/native-create-draft.json")
	if err != nil {
		t.Fatal(err)
	}
	type field struct {
		Kind, Identifier, Unit string
		Access                 map[string]bool
		ValueType              struct {
			Kind       string
			Constraint *struct{ Min, Max float64 }
		}
	}
	var draft struct{ Model struct{ Fields []field } }
	if err = json.Unmarshal(raw, &draft); err != nil {
		t.Fatal(err)
	}
	expected := map[string]struct {
		unit     string
		min, max float64
	}{
		"temperature_c": {"°C", -80, 100},
		"humidity_pct":  {"%", 0, 100},
		"co2_ppm":       {"ppm", 0, 100000},
		"pressure_hpa":  {"hPa", 0, 2000},
		"noise_db":      {"dB", 0, 150},
	}
	seen := map[string]bool{}
	for _, f := range draft.Model.Fields {
		if seen[f.Identifier] || f.Kind != "TELEMETRY" || len(f.Access) != 3 || !f.Access["read"] || !f.Access["observe"] || f.Access["write"] {
			t.Fatalf("invalid telemetry access/identity: %s", f.Identifier)
		}
		seen[f.Identifier] = true
		if f.Identifier == "observed_at" {
			if f.ValueType.Kind != "STRING" || f.Unit != "" || f.ValueType.Constraint != nil {
				t.Fatal("timestamp contract changed")
			}
			continue
		}
		want, ok := expected[f.Identifier]
		if !ok || f.Unit != want.unit || f.ValueType.Kind != "NUMBER" || f.ValueType.Constraint == nil || f.ValueType.Constraint.Min != want.min || f.ValueType.Constraint.Max != want.max {
			t.Fatalf("wrong numeric field contract for %s", f.Identifier)
		}
	}
	if len(seen) != len(expected)+1 || !seen["observed_at"] {
		t.Fatal("incomplete model")
	}
}
