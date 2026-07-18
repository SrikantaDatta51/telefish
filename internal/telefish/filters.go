package telefish

import "regexp"

// FilterRule is an operator-supplied include/exclude rule matched against
// classified inventory, used to prune which targets get scraped at all
// (e.g. "include only cpu_compute and gpu_compute, drop everything else").
type FilterRule struct {
	Action            string `yaml:"action"`
	NodeType          string `yaml:"node_type"`
	ManufacturerRegex string `yaml:"manufacturer_regex"`
	ModelRegex        string `yaml:"model_regex"`

	nodeTypeRe     *regexp.Regexp
	manufacturerRe *regexp.Regexp
	modelRe        *regexp.Regexp
}

func (r *FilterRule) compile() error {
	var err error
	if r.NodeType != "" {
		if r.nodeTypeRe, err = compileOpt(r.NodeType); err != nil {
			return err
		}
	}
	if r.manufacturerRe, err = compileOpt(r.ManufacturerRegex); err != nil {
		return err
	}
	if r.modelRe, err = compileOpt(r.ModelRegex); err != nil {
		return err
	}
	return nil
}

func (r *FilterRule) matches(inv *TargetInventory) bool {
	if r.nodeTypeRe != nil && !r.nodeTypeRe.MatchString(inv.NodeType) {
		return false
	}
	if r.manufacturerRe != nil && !r.manufacturerRe.MatchString(inv.Manufacturer) {
		return false
	}
	if r.modelRe != nil && !r.modelRe.MatchString(inv.Model) {
		return false
	}
	return true
}

func contains(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

// ResourceFilter controls which Redfish sub-resources (power, thermal, ...)
// are collected per scrape, independent of target-level include/exclude.
type ResourceFilter struct {
	IncludeResources []string `yaml:"include_resources"`
	ExcludeResources []string `yaml:"exclude_resources"`
}

func (f ResourceFilter) Keep(resource string) bool {
	if len(f.IncludeResources) > 0 && !contains(f.IncludeResources, resource) {
		return false
	}
	if contains(f.ExcludeResources, resource) {
		return false
	}
	return true
}

// Filters bundles target-level classification filters with resource-level
// filters.
type Filters struct {
	rules    []*FilterRule
	resource ResourceFilter
}

func NewFilters(rules []FilterRule, resource ResourceFilter) (*Filters, error) {
	compiled := make([]*FilterRule, 0, len(rules))
	for i := range rules {
		r := rules[i]
		if err := r.compile(); err != nil {
			return nil, err
		}
		compiled = append(compiled, &r)
	}
	return &Filters{rules: compiled, resource: resource}, nil
}

// KeepTarget applies include/exclude semantics: if any include rules exist,
// at least one must match; any matching exclude rule vetoes regardless.
func (f *Filters) KeepTarget(inv *TargetInventory) bool {
	includes := 0
	matched := false
	for _, r := range f.rules {
		if r.Action == "include" {
			includes++
			if r.matches(inv) {
				matched = true
			}
		}
	}
	if includes > 0 && !matched {
		return false
	}
	for _, r := range f.rules {
		if r.Action == "exclude" && r.matches(inv) {
			return false
		}
	}
	return true
}

func (f *Filters) KeepResource(resource string) bool {
	return f.resource.Keep(resource)
}
