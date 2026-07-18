package telefish

import (
	"sync"
	"time"
)

// Registry is the fleet's source of truth: the set of known targets and
// their runtime state. Discovery (Reconciler) and scraping (Scraper) both
// operate on it concurrently, so all access is mutex-guarded.
type Registry struct {
	mu        sync.RWMutex
	targets   map[string]*Target
	inventory *inventoryCache
}

func NewRegistry(inventoryTTL time.Duration) *Registry {
	return &Registry{
		targets:   map[string]*Target{},
		inventory: newInventoryCache(inventoryTTL),
	}
}

// Upsert applies desired-state fields from discovery. If the target already
// exists, its runtime state (State, ConsecutiveFailures, backoff, ...) is
// left untouched so an in-progress backoff isn't reset by an unrelated
// re-discovery pass.
func (r *Registry) Upsert(t *Target) {
	if t.TargetID == "" {
		t.TargetID = t.Address
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	existing, ok := r.targets[t.TargetID]
	if !ok {
		if t.State == "" {
			t.State = StateNew
		}
		if t.PowerState == "" {
			t.PowerState = PowerUnknown
		}
		r.targets[t.TargetID] = t
		return
	}

	existing.Address = t.Address
	existing.ComputerSystemID = t.ComputerSystemID
	existing.CredentialProfile = t.CredentialProfile
	existing.NodeID = t.NodeID
	existing.TargetType = t.TargetType
	existing.Datacenter = t.Datacenter
	existing.AZ = t.AZ
	existing.Rack = t.Rack
	existing.Enabled = t.Enabled
	existing.LastSeenInDiscovery = t.LastSeenInDiscovery
}

func (r *Registry) Get(id string) (*Target, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.targets[id]
	return t, ok
}

func (r *Registry) Remove(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.targets, id)
	r.invalidateInventory(id)
}

func (r *Registry) Snapshot() []*Target {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Target, 0, len(r.targets))
	for _, t := range r.targets {
		out = append(out, t)
	}
	return out
}

func (r *Registry) IDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.targets))
	for id := range r.targets {
		out = append(out, id)
	}
	return out
}

type RegistryStats struct {
	Active     int
	Degraded   int
	Backoff    int
	Stale      int
	AuthFailed int
	New        int
}

func (r *Registry) Stats() RegistryStats {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var s RegistryStats
	for _, t := range r.targets {
		switch t.State {
		case StateActive:
			s.Active++
		case StateDegraded:
			s.Degraded++
		case StateBackoff:
			s.Backoff++
		case StateStale:
			s.Stale++
		case StateAuthFailed:
			s.AuthFailed++
		default:
			s.New++
		}
	}
	return s
}

func (r *Registry) putInventory(id string, inv *TargetInventory, now time.Time) {
	r.inventory.put(id, inv, now)
}

func (r *Registry) getInventory(id string, now time.Time) (*TargetInventory, bool) {
	return r.inventory.get(id, now)
}

func (r *Registry) invalidateInventory(id string) {
	r.inventory.invalidate(id)
}

// scrapeResult carries the outcome of a single target scrape back to the
// registry so it can update runtime state without the scraper needing
// mutex-protected access to Target internals directly.
type scrapeResult struct {
	err        error
	authFailed bool
	powerState PowerState
}

func (r *Registry) ApplyScrapeResult(id string, res scrapeResult, cfg *Config, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.targets[id]
	if !ok {
		return
	}
	switch {
	case res.authFailed:
		t.ConsecutiveFailures++
		t.LastFailure = now
		if res.err != nil {
			t.LastError = res.err.Error()
		}
		t.State = StateAuthFailed
		t.NextEligible = now.Add(cfg.MaximumBackoff.Duration())
	case res.err != nil:
		t.recordFailure(now, cfg.InitialBackoff.Duration(), cfg.MaximumBackoff.Duration(), cfg.CollectionJitter.Duration())
		t.LastError = res.err.Error()
	default:
		t.recordSuccess(now)
		t.PowerState = res.powerState
	}
}
