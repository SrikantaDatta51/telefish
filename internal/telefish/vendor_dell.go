package telefish

type dellAdapter struct{}

func (dellAdapter) Name() string { return "dell" }

func (dellAdapter) Matches(inv *TargetInventory) bool {
	return containsFold(inv.Manufacturer, "dell")
}

func (dellAdapter) Enrich(inv *TargetInventory) {
	inv.PlatformFamily = "PowerEdge"
	inv.TargetType = "server_bmc"
	if inv.AcceleratorCount > 0 {
		inv.NodeType = "gpu_compute"
	} else {
		inv.NodeType = "cpu_compute"
	}
}
