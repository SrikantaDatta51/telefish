package telefish

import (
	"context"
	"time"
)

// Reconciler runs the slow discovery loop: pull candidates from every
// provider, merge authoritative candidates into the registry (add/update,
// remove-after-grace-period), and emit drift metrics for audit-mode
// providers without ever mutating the registry from them.
type Reconciler struct {
	registry   *Registry
	providers  []DiscoveryProvider
	classifier *Classifier
	filters    *Filters
	cfg        *Config
	log        Logger
}

func NewReconciler(registry *Registry, providers []DiscoveryProvider, classifier *Classifier, filters *Filters, cfg *Config, log Logger) *Reconciler {
	return &Reconciler{registry: registry, providers: providers, classifier: classifier, filters: filters, cfg: cfg, log: log}
}

func (r *Reconciler) Reconcile(ctx context.Context, emit Emitter, now time.Time) {
	seen := map[string]bool{}
	var added, updated int

	for _, p := range r.providers {
		cands, err := p.Discover(ctx)
		if err != nil && r.log != nil {
			r.log.Warnf("discovery provider %s: %v", p.Name(), err)
		}

		if p.Mode() != ModeAuthoritative {
			r.emitDrift(ctx, p, cands, emit, now)
			continue
		}

		for _, c := range cands {
			id := c.NodeID
			if id == "" {
				id = c.Address
			}
			seen[id] = true

			_, existed := r.registry.Get(id)
			r.registry.Upsert(candidateToTarget(id, c, now))
			if existed {
				updated++
			} else {
				added++
			}
		}
	}

	r.applyDiff(seen, now)

	emit.Emit("redfish_discovery", nil, map[string]interface{}{
		"added":   int64(added),
		"updated": int64(updated),
		"total":   int64(len(r.registry.IDs())),
	}, now)
}

func candidateToTarget(id string, c Candidate, now time.Time) *Target {
	return &Target{
		TargetID:            id,
		Address:             c.Address,
		ComputerSystemID:    c.ComputerSystemID,
		CredentialProfile:   c.CredentialProfile,
		NodeID:              c.NodeID,
		TargetType:          c.TargetType,
		Datacenter:          c.Datacenter,
		AZ:                  c.AZ,
		Rack:                c.Rack,
		Enabled:             c.Enabled,
		LastSeenInDiscovery: now,
	}
}

// applyDiff removes registry targets that fell out of the latest
// authoritative discovery pass, but only after RemovalGracePeriod has
// elapsed since they were last seen - a transient discovery hiccup
// shouldn't instantly drop a target mid-backoff.
func (r *Reconciler) applyDiff(seen map[string]bool, now time.Time) {
	for _, t := range r.registry.Snapshot() {
		if seen[t.TargetID] {
			continue
		}
		if now.Sub(t.LastSeenInDiscovery) > r.cfg.RemovalGracePeriod.Duration() {
			r.registry.Remove(t.TargetID)
		}
	}
}

// emitDrift is read-only: it never mutates the registry, only reports
// candidates seen on the network but absent from the authoritative fleet.
func (r *Reconciler) emitDrift(ctx context.Context, p DiscoveryProvider, cands []Candidate, emit Emitter, now time.Time) {
	var unregistered int
	for _, c := range cands {
		id := c.NodeID
		if id == "" {
			id = c.Address
		}
		if _, ok := r.registry.Get(id); !ok {
			unregistered++
		}
	}
	if unregistered > 0 {
		emit.Emit("redfish_discovery_drift", map[string]string{"provider": p.Name()}, map[string]interface{}{
			"unregistered_hosts": int64(unregistered),
		}, now)
	}
}
