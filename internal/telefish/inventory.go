package telefish

import (
	"sync"
	"time"
)

// TargetInventory is the slow-changing, classifier-enriched profile of a
// target, refreshed on InventoryRefreshInterval rather than every scrape.
type TargetInventory struct {
	Manufacturer          string
	Model                 string
	SerialNumber          string
	BMCFirmwareVersion    string
	ProcessorArchitecture string
	ProcessorCount        int
	AcceleratorCount      int
	MemoryGiB             float64

	NodeType       string
	TargetType     string
	PlatformFamily string
	Architecture   string
	Confidence     string

	FetchedAt time.Time
}

func (inv *TargetInventory) tags(addSerial bool) map[string]string {
	tags := map[string]string{}
	add := func(k, v string) {
		if v != "" {
			tags[k] = v
		}
	}
	add("manufacturer", inv.Manufacturer)
	add("model", inv.Model)
	add("node_type", inv.NodeType)
	add("target_type", inv.TargetType)
	add("platform_family", inv.PlatformFamily)
	add("architecture", inv.Architecture)
	if addSerial {
		add("serial_number", inv.SerialNumber)
	}
	return tags
}

type inventoryCacheEntry struct {
	inv       *TargetInventory
	expiresAt time.Time
}

// inventoryCache is a TTL-bounded cache of per-target inventory, letting the
// fast scrape loop skip the expensive inventory GET on every pass.
type inventoryCache struct {
	mu  sync.RWMutex
	ttl time.Duration
	m   map[string]inventoryCacheEntry
}

func newInventoryCache(ttl time.Duration) *inventoryCache {
	return &inventoryCache{ttl: ttl, m: map[string]inventoryCacheEntry{}}
}

func (c *inventoryCache) get(id string, now time.Time) (*TargetInventory, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	e, ok := c.m[id]
	if !ok || now.After(e.expiresAt) {
		return nil, false
	}
	return e.inv, true
}

func (c *inventoryCache) put(id string, inv *TargetInventory, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[id] = inventoryCacheEntry{inv: inv, expiresAt: now.Add(c.ttl)}
}

func (c *inventoryCache) invalidate(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, id)
}
