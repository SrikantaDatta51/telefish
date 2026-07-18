package telefish

import "context"

// staticProvider adapts the legacy single-address config into the same
// DiscoveryProvider interface fleet mode uses, so the reconciler/scraper
// pipeline needs no special-casing for backward compatibility.
type staticProvider struct {
	candidates []Candidate
}

func newStaticFromLegacy(cfg *Config) *staticProvider {
	return &staticProvider{
		candidates: []Candidate{{
			Address:           cfg.Address,
			ComputerSystemID:  cfg.ComputerSystemID,
			CredentialProfile: "legacy-default",
			NodeID:            "legacy",
			TargetType:        "server_bmc",
			Enabled:           true,
		}},
	}
}

func (p *staticProvider) Name() string       { return "legacy" }
func (p *staticProvider) Mode() ProviderMode { return ModeAuthoritative }

func (p *staticProvider) Discover(ctx context.Context) ([]Candidate, error) {
	return p.candidates, nil
}
