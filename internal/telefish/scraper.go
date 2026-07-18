package telefish

import (
	"context"
	"time"
)

// Scraper runs the fast telemetry loop: for every scrapeable target, fetch
// (cached) inventory, check host power state, and collect metrics - bounded
// by MaxConcurrentScrapes and the shared Throttle.
type Scraper struct {
	registry   *Registry
	clients    *ClientPool
	classifier *Classifier
	filters    *Filters
	cfg        *Config
	log        Logger
}

func NewScraper(registry *Registry, clients *ClientPool, classifier *Classifier, filters *Filters, cfg *Config, log Logger) *Scraper {
	return &Scraper{registry: registry, clients: clients, classifier: classifier, filters: filters, cfg: cfg, log: log}
}

func (s *Scraper) Collect(ctx context.Context, emit Emitter, now time.Time) {
	targets := s.registry.Snapshot()
	sem := make(chan struct{}, s.cfg.MaxConcurrentScrapes)
	done := make(chan struct{}, len(targets))

	scheduled := 0
	for _, t := range targets {
		if !t.scrapeable(now) {
			continue
		}
		scheduled++
		go func(t *Target) {
			sem <- struct{}{}
			defer func() { <-sem; done <- struct{}{} }()
			s.scrapeOne(ctx, t, emit, now)
		}(t)
	}

	for i := 0; i < scheduled; i++ {
		<-done
	}

	emitRegistryStats(emit, s.registry.Stats(), now)
}

func (s *Scraper) scrapeOne(ctx context.Context, t *Target, emit Emitter, now time.Time) {
	scrapeCtx, cancel := context.WithTimeout(ctx, s.cfg.PerTargetTimeout.Duration())
	defer cancel()

	start := time.Now()
	client := s.clients.For(t)
	fail := func(err error) {
		s.applyAndEmit(t, scrapeResult{err: err, authFailed: isAuthError(err)}, start, now, emit)
	}

	inv, err := s.ensureInventory(scrapeCtx, client, t)
	if err != nil {
		fail(err)
		return
	}
	if inv != nil {
		t.Inventory = inv
	}

	power := PowerOn
	if requiresHostPower(t) {
		power, err = client.PowerState(scrapeCtx)
		if err != nil {
			fail(err)
			return
		}
		if power == PowerOff {
			// Off is a legitimate, non-error state: the BMC answered, the
			// host just isn't running. Skip metric collection but don't
			// fail or back off the target.
			s.applyAndEmit(t, scrapeResult{powerState: power}, start, now, emit)
			return
		}
	}

	resources, bytes, err := client.CollectMetric(scrapeCtx, emit, s.filters, now)
	if err != nil {
		fail(err)
		return
	}
	s.applyAndEmit(t, scrapeResult{powerState: power}, start, now, emit)
	emitScrapeStats(emit, t, resources, bytes, false, now)
}

func (s *Scraper) applyAndEmit(t *Target, res scrapeResult, start, now time.Time, emit Emitter) {
	s.registry.ApplyScrapeResult(t.TargetID, res, s.cfg, now)
	durationMS := float64(time.Since(start).Milliseconds())
	emitTargetInfo(emit, t, s.cfg.AddInventoryTags, s.cfg.AddSerialNumberTag, now)
	emitTargetHealth(emit, t, durationMS, now)
}

func requiresHostPower(t *Target) bool {
	return t.TargetType != "dpu_bmc"
}

func (s *Scraper) ensureInventory(ctx context.Context, client *Client, t *Target) (*TargetInventory, error) {
	if cached, ok := s.registry.getInventory(t.TargetID, time.Now()); ok {
		return cached, nil
	}

	inv, err := client.FetchInventory(ctx)
	if err != nil {
		return nil, err
	}

	s.classifier.Classify(ctx, inv, nil)
	if !s.filters.KeepTarget(inv) {
		return inv, nil
	}

	s.registry.putInventory(t.TargetID, inv, time.Now())
	return inv, nil
}
