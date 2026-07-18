package telefish

import (
	"context"
	"fmt"
	"time"
)

// Collector wires up every component (registry, discovery providers,
// classifier, filters, throttled HTTP client pool, reconciler, scraper)
// from a validated Config and drives the two-tier discovery/scrape loop.
type Collector struct {
	cfg        *Config
	registry   *Registry
	reconciler *Reconciler
	scraper    *Scraper
	log        Logger
}

func NewCollector(cfg *Config, emit Emitter, log Logger) (*Collector, error) {
	registry := NewRegistry(cfg.InventoryRefreshInterval.Duration())

	classifier, err := NewClassifier(cfg.ClassificationRules, defaultVendors())
	if err != nil {
		return nil, fmt.Errorf("building classifier: %w", err)
	}

	filters, err := NewFilters(cfg.TargetFilters, cfg.ResourceFilters)
	if err != nil {
		return nil, fmt.Errorf("building filters: %w", err)
	}

	providers, err := buildProviders(cfg, log)
	if err != nil {
		return nil, err
	}

	throttle := NewThrottle(cfg.MaxRequestsPerSecond, cfg.MaxBandwidthMbps)
	clients := NewClientPool(cfg, throttle, log)

	reconciler := NewReconciler(registry, providers, classifier, filters, cfg, log)
	scraper := NewScraper(registry, clients, classifier, filters, cfg, log)

	return &Collector{cfg: cfg, registry: registry, reconciler: reconciler, scraper: scraper, log: log}, nil
}

func buildProviders(cfg *Config, log Logger) ([]DiscoveryProvider, error) {
	if cfg.isLegacy() {
		return []DiscoveryProvider{newStaticFromLegacy(cfg)}, nil
	}

	providers := make([]DiscoveryProvider, 0, len(cfg.Discovery))
	for _, d := range cfg.Discovery {
		switch d.Mode {
		case "authoritative":
			providers = append(providers, newFileProvider(d, log))
		case "audit":
			p, err := newCIDRProvider(d, log)
			if err != nil {
				return nil, err
			}
			providers = append(providers, p)
		default:
			return nil, fmt.Errorf("discovery %q: unsupported mode %q", d.Name, d.Mode)
		}
	}
	return providers, nil
}

// Run drives the collector until ctx is cancelled: an initial discovery
// pass, then independently-paced scrape and discovery tickers.
func (c *Collector) Run(ctx context.Context, scrapeInterval time.Duration, emit Emitter) error {
	c.reconciler.Reconcile(ctx, emit, time.Now())

	scrapeTicker := time.NewTicker(scrapeInterval)
	defer scrapeTicker.Stop()
	discoveryTicker := time.NewTicker(c.cfg.DiscoveryInterval.Duration())
	defer discoveryTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case now := <-scrapeTicker.C:
			c.scraper.Collect(ctx, emit, now)
		case now := <-discoveryTicker.C:
			c.reconciler.Reconcile(ctx, emit, now)
		}
	}
}
