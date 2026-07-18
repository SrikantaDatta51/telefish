package telefish

type nvidiaAdapter struct{}

func (nvidiaAdapter) Name() string { return "nvidia" }

func (nvidiaAdapter) Matches(inv *TargetInventory) bool {
	return containsFold(inv.Manufacturer, "nvidia")
}

func (nvidiaAdapter) Enrich(inv *TargetInventory) {
	switch {
	case containsFold(inv.Model, "bluefield"):
		inv.NodeType = "dpu"
		inv.TargetType = "dpu_bmc"
		inv.PlatformFamily = "BlueField"
	case containsFold(inv.Model, "dgx"):
		inv.NodeType = "gpu_compute"
		inv.TargetType = "server_bmc"
		inv.PlatformFamily = "DGX"
	case containsFold(inv.Model, "hgx"):
		inv.NodeType = "gpu_compute"
		inv.TargetType = "server_bmc"
		inv.PlatformFamily = "HGX"
	default:
		inv.NodeType = "gpu_compute"
		inv.TargetType = "server_bmc"
		inv.PlatformFamily = "NVIDIA"
	}
}
