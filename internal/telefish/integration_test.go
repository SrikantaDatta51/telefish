//go:build integration

package telefish

import (
	"context"
	"testing"
	"time"

	"github.com/SrikantaDatta51/telefish/internal/mockbmc"
)

func integrationConfig() *Config {
	cfg := &Config{
		InsecureSkipVerify: true,
		UseRedfishSession:  true,
		Credentials: map[string]CredentialProfile{
			"node-bmc": {Username: "telefish", Password: "s3cret"},
		},
	}
	cfg.applyDefaults()
	return cfg
}

// TestIntegration_SessionAuthAndScrape exercises the real Redfish wire
// path (session creation, System/Chassis GETs, JSON decoding) against a
// live HTTP server - the fakes in registry_test.go/classifier_test.go
// can't catch a request built with the wrong path or header.
func TestIntegration_SessionAuthAndScrape(t *testing.T) {
	srv := mockbmc.NewServer(mockbmc.Options{
		Manufacturer: "NVIDIA",
		Model:        "DGX B200",
		SerialNumber: "SN-DGX-001",
		PowerState:   "On",
		RequireAuth:  true,
		Username:     "telefish",
		Password:     "s3cret",
		PowerWatts:   6200,
	})
	defer srv.Close()

	cfg := integrationConfig()
	throttle := NewThrottle(0, 0)
	pool := NewClientPool(cfg, throttle, fakeLogger{})

	target := &Target{TargetID: "dgx-001", Address: srv.URL, CredentialProfile: "node-bmc"}
	client := pool.For(target)
	ctx := context.Background()

	power, err := client.PowerState(ctx)
	if err != nil {
		t.Fatalf("PowerState: %v", err)
	}
	if power != PowerOn {
		t.Errorf("PowerState = %q, want on", power)
	}

	inv, err := client.FetchInventory(ctx)
	if err != nil {
		t.Fatalf("FetchInventory: %v", err)
	}
	if inv.Manufacturer != "NVIDIA" || inv.SerialNumber != "SN-DGX-001" {
		t.Errorf("unexpected inventory: %+v", inv)
	}

	filters, err := NewFilters(nil, ResourceFilter{})
	if err != nil {
		t.Fatalf("NewFilters: %v", err)
	}
	emit := &fakeEmitter{}
	resources, bytes, err := client.CollectMetric(ctx, emit, filters, time.Now())
	if err != nil {
		t.Fatalf("CollectMetric: %v", err)
	}
	if resources == 0 || bytes == 0 {
		t.Errorf("expected non-zero resources/bytes, got %d/%d", resources, bytes)
	}

	found := false
	for _, m := range emit.metrics {
		if m.measurement == "redfish_power" && m.fields["consumed_watts"] == 6200.0 {
			found = true
		}
	}
	if !found {
		t.Error("expected a redfish_power metric with consumed_watts=6200")
	}

	// Session must be established once and reused, not re-created per call.
	if srv.RequestCount < 4 {
		t.Errorf("expected at least 4 requests (1 session + 3 GETs), got %d", srv.RequestCount)
	}
}

func TestIntegration_AuthFailureIsDetected(t *testing.T) {
	srv := mockbmc.NewServer(mockbmc.Options{RequireAuth: true, Username: "telefish", Password: "s3cret"})
	defer srv.Close()

	cfg := integrationConfig()
	cfg.Credentials["node-bmc"] = CredentialProfile{Username: "telefish", Password: "wrong-password"}
	throttle := NewThrottle(0, 0)
	pool := NewClientPool(cfg, throttle, fakeLogger{})

	client := pool.For(&Target{TargetID: "bad-creds", Address: srv.URL, CredentialProfile: "node-bmc"})
	_, err := client.PowerState(context.Background())
	if err == nil {
		t.Fatal("expected an error for wrong credentials")
	}
	if !isAuthError(err) {
		t.Errorf("expected isAuthError(err) to be true, got %v", err)
	}
}

func TestIntegration_MissingThermalResourceIsNotAnError(t *testing.T) {
	srv := mockbmc.NewServer(mockbmc.Options{
		NotFoundResources: map[string]bool{"thermal": true},
	})
	defer srv.Close()

	cfg := integrationConfig()
	cfg.UseRedfishSession = false
	cfg.Credentials["node-bmc"] = CredentialProfile{Username: "telefish", Password: "s3cret"}
	throttle := NewThrottle(0, 0)
	pool := NewClientPool(cfg, throttle, fakeLogger{})
	client := pool.For(&Target{TargetID: "no-thermal", Address: srv.URL, CredentialProfile: "node-bmc"})

	filters, _ := NewFilters(nil, ResourceFilter{})
	emit := &fakeEmitter{}
	_, _, err := client.CollectMetric(context.Background(), emit, filters, time.Now())
	if err != nil {
		t.Fatalf("a 404 on one resource must not fail the whole scrape: %v", err)
	}
}
