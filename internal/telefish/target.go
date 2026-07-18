package telefish

import (
	"math"
	"math/rand"
	"time"
)

type TargetState string

const (
	StateNew        TargetState = "new"
	StateProbing    TargetState = "probing"
	StateClassified TargetState = "classified"
	StateActive     TargetState = "active"
	StateDegraded   TargetState = "degraded"
	StateBackoff    TargetState = "backoff"
	StateAuthFailed TargetState = "auth_failed"
	StateStale      TargetState = "stale"
)

type PowerState string

const (
	PowerOn      PowerState = "on"
	PowerOff     PowerState = "off"
	PowerUnknown PowerState = "unknown"
)

// Target is a single Redfish/BMC endpoint tracked by the registry. Its
// desired-state fields (Address, CredentialProfile, ...) come from
// discovery; its runtime-state fields (State, ConsecutiveFailures, ...) are
// owned exclusively by the scraper/registry and must survive re-discovery
// of the same target.
type Target struct {
	TargetID          string
	Address           string
	ComputerSystemID  string
	CredentialProfile string
	NodeID            string
	TargetType        string
	Datacenter        string
	AZ                string
	Rack              string
	Enabled           bool

	State      TargetState
	PowerState PowerState
	Inventory  *TargetInventory

	ConsecutiveFailures  int
	LastSuccess          time.Time
	LastFailure          time.Time
	LastSeenInDiscovery  time.Time
	NextEligible         time.Time
	LastError            string
}

func (t *Target) scrapeable(now time.Time) bool {
	if !t.Enabled {
		return false
	}
	switch t.State {
	case StateStale:
		return false
	case StateBackoff, StateAuthFailed:
		return !now.Before(t.NextEligible)
	default:
		return true
	}
}

func (t *Target) recordSuccess(now time.Time) {
	t.ConsecutiveFailures = 0
	t.LastError = ""
	t.LastSuccess = now
	switch t.State {
	case StateBackoff, StateDegraded, StateProbing, StateNew, StateClassified, StateAuthFailed, StateStale:
		t.State = StateActive
	}
}

func (t *Target) recordFailure(now time.Time, initialBackoff, maxBackoff, jitter time.Duration) {
	t.ConsecutiveFailures++
	t.LastFailure = now

	if t.ConsecutiveFailures >= 3 {
		t.State = StateDegraded
	}

	backoff := time.Duration(float64(initialBackoff) * math.Pow(2, float64(t.ConsecutiveFailures-1)))
	if backoff > maxBackoff || backoff <= 0 {
		backoff = maxBackoff
	}
	if jitter > 0 {
		backoff += time.Duration(rand.Int63n(int64(jitter)))
	}

	t.State = StateBackoff
	t.NextEligible = now.Add(backoff)
}
