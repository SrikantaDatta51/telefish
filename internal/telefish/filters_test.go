package telefish

import "testing"

func TestFilters_KeepsCPUNodes(t *testing.T) {
	// A common footgun: a GPU-only include filter silently drops CPU
	// servers. Default target filters must include cpu_compute.
	rules := []FilterRule{
		{Action: "include", NodeType: "gpu_compute"},
		{Action: "include", NodeType: "cpu_compute"},
		{Action: "include", NodeType: "dpu"},
	}
	f, err := NewFilters(rules, ResourceFilter{})
	if err != nil {
		t.Fatalf("NewFilters: %v", err)
	}

	cpu := &TargetInventory{NodeType: "cpu_compute"}
	if !f.KeepTarget(cpu) {
		t.Error("expected cpu_compute target to be kept")
	}

	mgmt := &TargetInventory{NodeType: "management"}
	if f.KeepTarget(mgmt) {
		t.Error("expected management target (not in includes) to be dropped")
	}
}

func TestFilters_IncludeExclude(t *testing.T) {
	rules := []FilterRule{
		{Action: "include", NodeType: "gpu_compute|cpu_compute"},
		{Action: "exclude", ManufacturerRegex: "acme"},
	}
	f, err := NewFilters(rules, ResourceFilter{})
	if err != nil {
		t.Fatalf("NewFilters: %v", err)
	}

	kept := &TargetInventory{NodeType: "cpu_compute", Manufacturer: "Dell Inc."}
	if !f.KeepTarget(kept) {
		t.Error("expected Dell cpu_compute target to be kept")
	}

	excluded := &TargetInventory{NodeType: "cpu_compute", Manufacturer: "Acme Corp"}
	if f.KeepTarget(excluded) {
		t.Error("expected Acme target to be excluded despite matching include")
	}

	noRulesFilter, err := NewFilters(nil, ResourceFilter{})
	if err != nil {
		t.Fatalf("NewFilters: %v", err)
	}
	if !noRulesFilter.KeepTarget(&TargetInventory{NodeType: "anything"}) {
		t.Error("expected no-rules filter to keep everything")
	}
}

func TestFilters_ResourceIncludeExclude(t *testing.T) {
	f, err := NewFilters(nil, ResourceFilter{IncludeResources: []string{"power"}})
	if err != nil {
		t.Fatalf("NewFilters: %v", err)
	}
	if !f.KeepResource("power") {
		t.Error("expected power to be kept")
	}
	if f.KeepResource("thermal") {
		t.Error("expected thermal to be dropped (not in include list)")
	}
}
