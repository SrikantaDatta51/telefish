package telefish

import (
	"context"
	"testing"
)

func TestClassifier_NvidiaBlueFieldDPU(t *testing.T) {
	c, err := NewClassifier(nil, defaultVendors())
	if err != nil {
		t.Fatalf("NewClassifier: %v", err)
	}
	inv := &TargetInventory{Manufacturer: "NVIDIA", Model: "BlueField-3 DPU"}
	c.Classify(context.Background(), inv, nil)

	if inv.NodeType != "dpu" {
		t.Errorf("NodeType = %q, want dpu", inv.NodeType)
	}
	if inv.TargetType != "dpu_bmc" {
		t.Errorf("TargetType = %q, want dpu_bmc", inv.TargetType)
	}
	if inv.Confidence != "vendor" {
		t.Errorf("Confidence = %q, want vendor", inv.Confidence)
	}
}

func TestClassifier_DellPowerEdgeCPUNode(t *testing.T) {
	c, err := NewClassifier(nil, defaultVendors())
	if err != nil {
		t.Fatalf("NewClassifier: %v", err)
	}
	inv := &TargetInventory{Manufacturer: "Dell Inc.", Model: "PowerEdge R750"}
	c.Classify(context.Background(), inv, nil)

	if inv.NodeType != "cpu_compute" {
		t.Errorf("NodeType = %q, want cpu_compute", inv.NodeType)
	}
	if inv.PlatformFamily != "PowerEdge" {
		t.Errorf("PlatformFamily = %q, want PowerEdge", inv.PlatformFamily)
	}
}

func TestClassifier_HPEProLiantCPUNode(t *testing.T) {
	c, err := NewClassifier(nil, defaultVendors())
	if err != nil {
		t.Fatalf("NewClassifier: %v", err)
	}
	inv := &TargetInventory{Manufacturer: "HPE", Model: "ProLiant DL380"}
	c.Classify(context.Background(), inv, nil)

	if inv.NodeType != "cpu_compute" {
		t.Errorf("NodeType = %q, want cpu_compute", inv.NodeType)
	}
	if inv.PlatformFamily != "ProLiant" {
		t.Errorf("PlatformFamily = %q, want ProLiant", inv.PlatformFamily)
	}
}

func TestClassifier_ExplicitLabelOverridesVendor(t *testing.T) {
	c, err := NewClassifier(nil, defaultVendors())
	if err != nil {
		t.Fatalf("NewClassifier: %v", err)
	}
	inv := &TargetInventory{Manufacturer: "NVIDIA", Model: "DGX B200"}
	explicit := map[string]string{"node_type": "management"}

	c.Classify(context.Background(), inv, explicit)

	if inv.NodeType != "management" {
		t.Errorf("NodeType = %q, want management (explicit override)", inv.NodeType)
	}
	if inv.Confidence != "explicit" {
		t.Errorf("Confidence = %q, want explicit", inv.Confidence)
	}
	// Vendor enrichment should still have run first, populating fields the
	// explicit map didn't override.
	if inv.PlatformFamily != "DGX" {
		t.Errorf("PlatformFamily = %q, want DGX (from vendor pass)", inv.PlatformFamily)
	}
}

func TestClassifier_UnknownVendorFallsBackToGeneric(t *testing.T) {
	c, err := NewClassifier(nil, defaultVendors())
	if err != nil {
		t.Fatalf("NewClassifier: %v", err)
	}
	inv := &TargetInventory{Manufacturer: "Acme Corp", Model: "Widget 9000", AcceleratorCount: 2}
	c.Classify(context.Background(), inv, nil)

	if inv.NodeType != "gpu_compute" {
		t.Errorf("NodeType = %q, want gpu_compute (has accelerators)", inv.NodeType)
	}
	if inv.TargetType != "server_bmc" {
		t.Errorf("TargetType = %q, want server_bmc", inv.TargetType)
	}
}

func TestClassifier_OperatorRuleOverridesVendor(t *testing.T) {
	rules := []ClassificationRule{{
		Name:              "override-dgx-as-management",
		ManufacturerRegex: "nvidia",
		ModelRegex:        "dgx",
		NodeType:          "management",
	}}
	c, err := NewClassifier(rules, defaultVendors())
	if err != nil {
		t.Fatalf("NewClassifier: %v", err)
	}
	inv := &TargetInventory{Manufacturer: "NVIDIA", Model: "DGX B200"}
	c.Classify(context.Background(), inv, nil)

	if inv.NodeType != "management" {
		t.Errorf("NodeType = %q, want management (rule overrides vendor)", inv.NodeType)
	}
	if inv.Confidence != "rule" {
		t.Errorf("Confidence = %q, want rule", inv.Confidence)
	}
}
