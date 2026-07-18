package telefish

import "context"

type ProviderMode string

const (
	ModeAuthoritative ProviderMode = "authoritative"
	ModeAudit         ProviderMode = "audit"
)

// Candidate is a target as reported by a discovery provider, prior to
// being merged into the registry.
type Candidate struct {
	Address           string
	ComputerSystemID  string
	CredentialProfile string
	NodeID            string
	TargetType        string
	Datacenter        string
	AZ                string
	Rack              string
	Enabled           bool
	Labels            map[string]string
}

// DiscoveryProvider produces candidates for the reconciler. Authoritative
// providers' output is merged directly into the registry (add/update/remove
// via grace period); audit providers are read-only and only ever emit
// drift metrics.
type DiscoveryProvider interface {
	Name() string
	Mode() ProviderMode
	Discover(ctx context.Context) ([]Candidate, error)
}
