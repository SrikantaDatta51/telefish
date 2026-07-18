package telefish

// genericAdapter is the always-match fallback that runs when no
// vendor-specific adapter recognizes the Manufacturer string.
type genericAdapter struct{}

func (genericAdapter) Name() string { return "generic" }

func (genericAdapter) Matches(inv *TargetInventory) bool { return true }

func (genericAdapter) Enrich(inv *TargetInventory) {
	if inv.Architecture == "" {
		inv.Architecture = inv.ProcessorArchitecture
	}
	if inv.NodeType == "" {
		if inv.AcceleratorCount > 0 {
			inv.NodeType = "gpu_compute"
		} else {
			inv.NodeType = "cpu_compute"
		}
	}
	if inv.TargetType == "" {
		inv.TargetType = "server_bmc"
	}
}
