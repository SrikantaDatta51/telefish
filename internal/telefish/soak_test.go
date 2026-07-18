//go:build soak

package telefish

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"testing"
	"time"
)

// TestSoak_SustainedFleetScrapeStableMemory drives registry churn,
// classification, and line-protocol encoding for a several-hundred-node
// fleet across thousands of scrape cycles compressed into a single tight
// loop, and asserts heap growth stays bounded. It does not exercise the
// network layer (see internal/telefish/integration_test.go for that) -
// this is checking the in-process pipeline doesn't leak under sustained
// volume, the same non-functional question telesqs's soak test answers
// for its own pipeline.
//
// Opt-in only (SOAK=1) so a plain `go test ./...` stays fast; run
// explicitly with: SOAK=1 go test -run TestSoak -v ./internal/telefish/...
func TestSoak_SustainedFleetScrapeStableMemory(t *testing.T) {
	if os.Getenv("SOAK") != "1" {
		t.Skip("skipping soak test; set SOAK=1 to run")
	}

	const targets = 200
	const rounds = 2000

	registry := NewRegistry(30 * time.Minute)
	classifier, err := NewClassifier(nil, defaultVendors())
	if err != nil {
		t.Fatalf("NewClassifier: %v", err)
	}
	cfg := &Config{}
	cfg.applyDefaults()
	emit := NewLineProtocolEmitter(io.Discard)
	now := time.Now()

	vendors := []struct{ manufacturer, model string }{
		{"NVIDIA", "DGX B200"}, {"Dell Inc.", "PowerEdge R750"}, {"HPE", "ProLiant DL380"},
	}
	for i := 0; i < targets; i++ {
		registry.Upsert(&Target{
			TargetID: fmt.Sprintf("bmc-%04d", i), Address: fmt.Sprintf("https://10.0.%d.%d", i/256, i%256),
			Enabled: true, LastSeenInDiscovery: now,
		})
	}

	var m0, m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)

	for round := 0; round < rounds; round++ {
		roundNow := now.Add(time.Duration(round) * time.Second)
		for i, tg := range registry.Snapshot() {
			v := vendors[i%len(vendors)]
			inv := &TargetInventory{Manufacturer: v.manufacturer, Model: v.model, FetchedAt: roundNow}
			classifier.Classify(context.Background(), inv, nil)
			tg.Inventory = inv

			if round%97 == 0 {
				registry.ApplyScrapeResult(tg.TargetID, scrapeResult{err: fmt.Errorf("transient timeout")}, cfg, roundNow)
			} else {
				registry.ApplyScrapeResult(tg.TargetID, scrapeResult{powerState: PowerOn}, cfg, roundNow)
			}

			emitTargetInfo(emit, tg, true, false, roundNow)
			emitTargetHealth(emit, tg, 12.5, roundNow)
			emitScrapeStats(emit, tg, 2, 512, false, roundNow)
		}
		emitRegistryStats(emit, registry.Stats(), roundNow)
	}

	runtime.GC()
	runtime.ReadMemStats(&m1)

	grownMB := float64(int64(m1.HeapAlloc)-int64(m0.HeapAlloc)) / (1024 * 1024)
	t.Logf("processed %d targets x %d rounds; heap grew %.1fMB", targets, rounds, grownMB)
	if grownMB > 50 {
		t.Fatalf("heap grew %.1fMB across sustained load; suspect a leak (registry/inventory cache not bounded, or emitter buffering)", grownMB)
	}
}
