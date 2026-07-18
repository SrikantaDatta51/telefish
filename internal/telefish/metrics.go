package telefish

import "time"

// Measurement and field names below are the plugin's public metric
// surface, locked from the original design - don't rename without a
// deliberate compatibility decision, downstream dashboards depend on them.

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func emitTargetInfo(emit Emitter, t *Target, addInventoryTags, addSerial bool, now time.Time) {
	tags := map[string]string{
		"target_id": t.TargetID,
		"address":   t.Address,
	}
	if t.Datacenter != "" {
		tags["datacenter"] = t.Datacenter
	}
	if t.AZ != "" {
		tags["az"] = t.AZ
	}
	if t.Rack != "" {
		tags["rack"] = t.Rack
	}
	if addInventoryTags && t.Inventory != nil {
		for k, v := range t.Inventory.tags(addSerial) {
			tags[k] = v
		}
	}

	emit.Emit("redfish_target_info", tags, map[string]interface{}{
		"state": string(t.State),
	}, now)
}

func emitTargetHealth(emit Emitter, t *Target, scrapeDurationMS float64, now time.Time) {
	tags := map[string]string{"target_id": t.TargetID, "address": t.Address}
	up := boolToInt(t.State != StateBackoff && t.State != StateAuthFailed && t.State != StateStale)

	emit.Emit("redfish_target_up", tags, map[string]interface{}{
		"up":                   up,
		"scrape_duration_ms":   scrapeDurationMS,
		"consecutive_failures": int64(t.ConsecutiveFailures),
		"host_power_state":     string(t.PowerState),
	}, now)
}

func emitScrapeStats(emit Emitter, t *Target, resources int, bytes int64, cacheHit bool, now time.Time) {
	tags := map[string]string{"target_id": t.TargetID, "address": t.Address}
	emit.Emit("redfish_target_scrape", tags, map[string]interface{}{
		"resources": int64(resources),
		"bytes":     bytes,
		"cache_hit": boolToInt(cacheHit),
	}, now)
}

func emitRegistryStats(emit Emitter, stats RegistryStats, now time.Time) {
	emit.Emit("redfish_registry", nil, map[string]interface{}{
		"active":      int64(stats.Active),
		"degraded":    int64(stats.Degraded),
		"backoff":     int64(stats.Backoff),
		"stale":       int64(stats.Stale),
		"auth_failed": int64(stats.AuthFailed),
		"new":         int64(stats.New),
	}, now)
}
