package nord_sql

import "testing"

func mustComp(t *testing.T, id string) ComponentDef {
	t.Helper()
	def, ok := GetComponent(id)
	if !ok {
		t.Fatalf("component %q missing from catalog", id)
	}
	return def
}

func wire(from, to, kind string) WireRow {
	return WireRow{From: from, To: to, Kind: kind, Quality: 0.55}
}

func TestStarterBuildIsOnlineAndEarns(t *testing.T) {
	installed := map[string]ComponentDef{
		"board.main": mustComp(t, "brd-k1"),
		"compute.0":  mustComp(t, "cpu-k1"),
		"memory.0":   mustComp(t, "ram-k1"),
		"power.0":    mustComp(t, "psu-k1"),
		"cooling.0":  mustComp(t, "cool-k1"),
	}
	wires := []WireRow{
		wire("compute.0:pwr", "hub:pwr:0", PortPower),
		wire("compute.0:data", "hub:data:0", PortData),
		wire("memory.0:pwr", "hub:pwr:1", PortPower),
		wire("memory.0:data", "hub:data:1", PortData),
		wire("cooling.0:pwr", "hub:pwr:2", PortPower),
		wire("cooling.0:cool", "hub:cool:0", PortCool),
	}
	s := ComputeBuildStats(installed, wires)
	t.Logf("starter: income=%.2f NORD/h (%.2f USD/h) eff=%.1f power=%.2f temp=%.1f stability=%.1f",
		s.NetPerHour, s.NetUsdPerHour, s.Efficiency, s.PowerRatio, s.Temperature, s.Stability)

	if s.Status != "online" {
		t.Fatalf("expected online, got %s (%v)", s.Status, s.Issues)
	}
	if s.NetPerHour < 4 || s.NetPerHour > 12 {
		t.Fatalf("starter income out of the calibrated band: %.2f", s.NetPerHour)
	}
	if s.Efficiency < 55 {
		t.Fatalf("starter efficiency too low: %.1f", s.Efficiency)
	}
	if s.MissingPower != 0 || s.MissingData != 0 {
		t.Fatalf("unexpected missing wires: power=%d data=%d", s.MissingPower, s.MissingData)
	}
}

func TestNoWiresMeansNoIncome(t *testing.T) {
	installed := map[string]ComponentDef{
		"board.main": mustComp(t, "brd-k1"),
		"compute.0":  mustComp(t, "cpu-k1"),
		"power.0":    mustComp(t, "psu-k1"),
	}
	s := ComputeBuildStats(installed, nil)
	if s.GrossPerHour != 0 {
		t.Fatalf("expected zero income without cables, got %.2f", s.GrossPerHour)
	}
	if s.MissingPower == 0 || s.MissingData == 0 {
		t.Fatalf("expected missing wire diagnostics, got power=%d data=%d", s.MissingPower, s.MissingData)
	}
}

func TestPowerOverloadThrottles(t *testing.T) {
	installed := map[string]ComponentDef{
		"board.main": mustComp(t, "brd-k1"),
		"compute.0":  mustComp(t, "cpu-h5"),
		"power.0":    mustComp(t, "psu-k1"),
	}
	wires := []WireRow{
		wire("compute.0:pwr", "hub:pwr:0", PortPower),
		wire("compute.0:data", "hub:data:0", PortData),
	}
	s := ComputeBuildStats(installed, wires)
	if s.PowerRatio >= 1 {
		t.Fatalf("expected overload, power ratio %.2f", s.PowerRatio)
	}
	if s.Status != "critical" {
		t.Fatalf("expected critical overload, got %s", s.Status)
	}
}

func TestCatalogIntegrity(t *testing.T) {
	seen := map[string]bool{}
	for _, def := range NordCatalog {
		if seen[def.ID] {
			t.Fatalf("duplicate component id %q", def.ID)
		}
		seen[def.ID] = true
		if def.Price <= 0 {
			t.Fatalf("%s has no price", def.ID)
		}
		if def.Category != CatCable && def.SlotFamily == "" {
			t.Fatalf("%s has no slot family", def.ID)
		}
	}
	if len(NordCatalog) < 50 {
		t.Fatalf("catalog is too small: %d", len(NordCatalog))
	}
}
