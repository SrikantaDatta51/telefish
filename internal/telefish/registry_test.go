package telefish

import (
	"testing"
	"time"
)

func newTestConfig() *Config {
	cfg := &Config{}
	cfg.applyDefaults()
	return cfg
}

func TestRegistry_UpsertPreservesRuntimeState(t *testing.T) {
	r := NewRegistry(30 * time.Minute)
	now := time.Now()

	r.Upsert(&Target{TargetID: "t1", Address: "https://10.0.0.1", Enabled: true, LastSeenInDiscovery: now})

	tgt, _ := r.Get("t1")
	tgt.ConsecutiveFailures = 5
	tgt.State = StateBackoff

	r.Upsert(&Target{TargetID: "t1", Address: "https://10.0.0.1", Enabled: true, LastSeenInDiscovery: now.Add(time.Minute)})

	tgt, ok := r.Get("t1")
	if !ok {
		t.Fatal("target disappeared after re-upsert")
	}
	if tgt.ConsecutiveFailures != 5 {
		t.Errorf("ConsecutiveFailures = %d, want 5 (runtime state should survive re-discovery)", tgt.ConsecutiveFailures)
	}
	if tgt.State != StateBackoff {
		t.Errorf("State = %q, want backoff (runtime state should survive re-discovery)", tgt.State)
	}
}

func TestRegistry_AuthFailureDoesNotRemove(t *testing.T) {
	r := NewRegistry(30 * time.Minute)
	cfg := newTestConfig()
	now := time.Now()

	r.Upsert(&Target{TargetID: "t1", Address: "https://10.0.0.1", Enabled: true})

	r.ApplyScrapeResult("t1", scrapeResult{err: errAuth{}, authFailed: true}, cfg, now)

	tgt, ok := r.Get("t1")
	if !ok {
		t.Fatal("auth failure must never remove a target from the registry")
	}
	if tgt.State != StateAuthFailed {
		t.Errorf("State = %q, want auth_failed", tgt.State)
	}
	if tgt.NextEligible.Before(now) {
		t.Error("NextEligible should be pushed into the future on auth failure")
	}
}

func TestRegistry_PoweredOffIsNotFailure(t *testing.T) {
	r := NewRegistry(30 * time.Minute)
	cfg := newTestConfig()
	now := time.Now()

	r.Upsert(&Target{TargetID: "t1", Address: "https://10.0.0.1", Enabled: true})
	r.ApplyScrapeResult("t1", scrapeResult{powerState: PowerOff}, cfg, now)

	tgt, _ := r.Get("t1")
	if tgt.ConsecutiveFailures != 0 {
		t.Errorf("ConsecutiveFailures = %d, want 0 (powered-off host is not a failure)", tgt.ConsecutiveFailures)
	}
	if tgt.State != StateActive {
		t.Errorf("State = %q, want active", tgt.State)
	}
	if tgt.PowerState != PowerOff {
		t.Errorf("PowerState = %q, want off", tgt.PowerState)
	}
}

func TestTarget_ScrapeableRespectsBackoff(t *testing.T) {
	now := time.Now()
	tgt := &Target{Enabled: true, State: StateBackoff, NextEligible: now.Add(time.Minute)}
	if tgt.scrapeable(now) {
		t.Error("expected target still in backoff window to not be scrapeable")
	}
	if !tgt.scrapeable(now.Add(2 * time.Minute)) {
		t.Error("expected target past NextEligible to be scrapeable")
	}
}

func TestTarget_DisabledNeverScrapeable(t *testing.T) {
	tgt := &Target{Enabled: false, State: StateActive}
	if tgt.scrapeable(time.Now()) {
		t.Error("expected disabled target to never be scrapeable")
	}
}
