package telefish

import "strings"

// VendorAdapter enriches inventory with vendor-specific classification
// knowledge (platform family, node type) that a generic Manufacturer/Model
// regex can't capture well. Adapters are tried in order; the first match
// wins and no further adapters run.
type VendorAdapter interface {
	Name() string
	Matches(inv *TargetInventory) bool
	Enrich(inv *TargetInventory)
}

// defaultVendors returns adapters in priority order. genericAdapter is last
// and always matches, acting as the fallback.
func defaultVendors() []VendorAdapter {
	return []VendorAdapter{
		nvidiaAdapter{},
		dellAdapter{},
		hpeAdapter{},
		genericAdapter{},
	}
}

func containsFold(s, substr string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(substr))
}
