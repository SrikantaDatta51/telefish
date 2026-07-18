package telefish

import (
	"context"
	"fmt"
	"net"
)

// cidrProvider is the optional, audit-only discovery source: it scans
// configured CIDRs to detect BMCs present on the network but absent from
// the authoritative file (drift), and vice versa. It never mutates the
// registry - see Reconciler.emitDrift.
type cidrProvider struct {
	cfg DiscoveryConfig
	log Logger
}

func newCIDRProvider(cfg DiscoveryConfig, log Logger) (*cidrProvider, error) {
	if cfg.Mode != string(ModeAudit) {
		return nil, fmt.Errorf("discovery %q: cidrProvider requires mode=audit", cfg.Name)
	}
	for _, c := range cfg.CIDRs {
		if err := validatePrivateCIDR(c, cfg.MaxHosts); err != nil {
			return nil, fmt.Errorf("discovery %q: %w", cfg.Name, err)
		}
	}
	return &cidrProvider{cfg: cfg, log: log}, nil
}

func (p *cidrProvider) Name() string       { return p.cfg.Name }
func (p *cidrProvider) Mode() ProviderMode { return ModeAudit }

// Discover is intentionally unimplemented: active CIDR scanning is
// out-of-scope for the initial release (drift detection only, run via the
// operator-invoked scripts/redfish-discover.py tool instead). This stub
// keeps the audit-mode code path wired up for a future active-scan
// implementation without committing to one now.
func (p *cidrProvider) Discover(ctx context.Context) ([]Candidate, error) {
	return nil, nil
}

func validatePrivateCIDR(cidr string, maxHosts int) error {
	ip, ipnet, err := net.ParseCIDR(cidr)
	if err != nil {
		return fmt.Errorf("invalid cidr %q: %w", cidr, err)
	}
	if ip.IsUnspecified() {
		return fmt.Errorf("cidr %q: unspecified network not allowed", cidr)
	}
	if !isPrivate(ip) {
		return fmt.Errorf("cidr %q: only RFC1918 private ranges are allowed for audit scanning", cidr)
	}
	ones, bits := ipnet.Mask.Size()
	if maxHosts > 0 {
		hostCount := 1 << uint(bits-ones)
		if hostCount > maxHosts {
			return fmt.Errorf("cidr %q: %d addresses exceeds max_hosts=%d", cidr, hostCount, maxHosts)
		}
	}
	return nil
}

func isPrivate(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	switch {
	case v4[0] == 10:
		return true
	case v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31:
		return true
	case v4[0] == 192 && v4[1] == 168:
		return true
	default:
		return false
	}
}
