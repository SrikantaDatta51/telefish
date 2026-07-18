package telefish

import (
	"context"
	"regexp"
	"strings"
)

// ClassificationRule is an operator-supplied override layered on top of
// vendor-adapter classification, matched by regex against Manufacturer/Model.
type ClassificationRule struct {
	Name              string `yaml:"name"`
	ManufacturerRegex string `yaml:"manufacturer_regex"`
	ModelRegex        string `yaml:"model_regex"`
	NodeType          string `yaml:"node_type"`
	TargetType        string `yaml:"target_type"`
	PlatformFamily    string `yaml:"platform_family"`
	Architecture      string `yaml:"architecture"`

	manufacturerRe *regexp.Regexp
	modelRe        *regexp.Regexp
}

func compileOpt(pattern string) (*regexp.Regexp, error) {
	if pattern == "" {
		return nil, nil
	}
	if !strings.HasPrefix(pattern, "(?") {
		pattern = "(?i)" + pattern
	}
	return regexp.Compile(pattern)
}

func (r *ClassificationRule) compile() error {
	var err error
	if r.manufacturerRe, err = compileOpt(r.ManufacturerRegex); err != nil {
		return err
	}
	if r.modelRe, err = compileOpt(r.ModelRegex); err != nil {
		return err
	}
	return nil
}

func (r *ClassificationRule) matches(inv *TargetInventory) bool {
	if r.manufacturerRe != nil && !r.manufacturerRe.MatchString(inv.Manufacturer) {
		return false
	}
	if r.modelRe != nil && !r.modelRe.MatchString(inv.Model) {
		return false
	}
	return r.manufacturerRe != nil || r.modelRe != nil
}

func (r *ClassificationRule) applyTag(inv *TargetInventory) {
	if r.NodeType != "" {
		inv.NodeType = r.NodeType
	}
	if r.TargetType != "" {
		inv.TargetType = r.TargetType
	}
	if r.PlatformFamily != "" {
		inv.PlatformFamily = r.PlatformFamily
	}
	if r.Architecture != "" {
		inv.Architecture = r.Architecture
	}
}

// Classifier layers vendor adapters, operator classification rules, a
// defensive heuristic fill, and finally an explicit per-target label
// override (which always wins) to produce a fully-populated
// TargetInventory.
type Classifier struct {
	rules   []*ClassificationRule
	vendors []VendorAdapter
}

func NewClassifier(rules []ClassificationRule, vendors []VendorAdapter) (*Classifier, error) {
	compiled := make([]*ClassificationRule, 0, len(rules))
	for i := range rules {
		r := rules[i]
		if err := r.compile(); err != nil {
			return nil, err
		}
		compiled = append(compiled, &r)
	}
	return &Classifier{rules: compiled, vendors: vendors}, nil
}

func (c *Classifier) Classify(ctx context.Context, inv *TargetInventory, explicit map[string]string) {
	for _, v := range c.vendors {
		if v.Matches(inv) {
			v.Enrich(inv)
			inv.Confidence = "vendor"
			break
		}
	}

	for _, r := range c.rules {
		if r.matches(inv) {
			r.applyTag(inv)
			inv.Confidence = "rule"
		}
	}

	heuristicFill(inv)

	if len(explicit) > 0 {
		applyExplicit(inv, explicit)
		inv.Confidence = "explicit"
	}
}

func heuristicFill(inv *TargetInventory) {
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
	if inv.Architecture == "" {
		inv.Architecture = inv.ProcessorArchitecture
	}
}

func applyExplicit(inv *TargetInventory, explicit map[string]string) {
	if v, ok := explicit["node_type"]; ok && v != "" {
		inv.NodeType = v
	}
	if v, ok := explicit["target_type"]; ok && v != "" {
		inv.TargetType = v
	}
	if v, ok := explicit["platform_family"]; ok && v != "" {
		inv.PlatformFamily = v
	}
	if v, ok := explicit["architecture"]; ok && v != "" {
		inv.Architecture = v
	}
}
