package telefish

type hpeAdapter struct{}

func (hpeAdapter) Name() string { return "hpe" }

func (hpeAdapter) Matches(inv *TargetInventory) bool {
	return containsFold(inv.Manufacturer, "hpe") || containsFold(inv.Manufacturer, "hewlett packard enterprise")
}

func (hpeAdapter) Enrich(inv *TargetInventory) {
	inv.PlatformFamily = "ProLiant"
	inv.TargetType = "server_bmc"
	if inv.AcceleratorCount > 0 {
		inv.NodeType = "gpu_compute"
	} else {
		inv.NodeType = "cpu_compute"
	}
}
