# Changelog

## v0.1.0 — 2026-07-17

Initial release.

- Telegraf `inputs.execd` adapter: discover → classify → filter → scrape → emit, standalone Go binary reading YAML config, writing InfluxDB line protocol to stdout with all logging on stderr (`cmd/telefish/main.go`, `internal/telefish/logging.go`, `internal/telefish/emitter.go`).
- File-authoritative discovery (`internal/telefish/targets.go`): CSV/JSON target list is the source of truth, with `reject_all` or `skip_row` fallback to last-known-good on a malformed source file, so one bad row never blanks the fleet.
- CIDR-based audit discovery (`internal/telefish/discovery_cidr.go`): never adds or removes targets, only emits a `redfish_discovery_drift` metric for hosts the authoritative source doesn't know about — blind scanning is kept out of the live telemetry path entirely.
- Layered vendor classification (`internal/telefish/classifier.go`, `vendor_*.go`): NVIDIA → Dell → HPE → generic adapters, then operator-supplied regex rules, then an explicit `node_type` label on the target — explicit always wins. CPU-only nodes are classified as first-class `cpu_compute` targets, not an afterthought of GPU/DPU discovery.
- Target and resource filters (`internal/telefish/filters.go`): include-then-exclude semantics by node type, manufacturer, or model, independent of which Redfish resources (power, thermal, ...) are collected per scrape.
- Session-based Redfish auth (`internal/telefish/httpclient.go`): `POST /redfish/v1/SessionService/Sessions` with `X-Auth-Token` reuse, falling back to HTTP Basic auth if a BMC doesn't support sessions. Auth failures push a target into long backoff — they never remove it from the registry the way a repeated network failure would.
- Power-state-aware scraping (`internal/telefish/scraper.go`): host power state is tracked orthogonally to BMC reachability, so a powered-off node reports `redfish_target_up=1` with `host_power_state="off"` rather than being flagged as a failed scrape.
- Global OOB-network throttle (`internal/telefish/throttle.go`): a shared requests/second and bandwidth limiter across all targets, so telemetry collection can't saturate a shared 1G management network.
- Two-tier collection loop (`internal/telefish/collector.go`): fast telemetry scrape (power/thermal) on `discovery_interval`-independent scrape ticks, slower System/Chassis inventory refresh on `inventory_refresh_interval`.
- Reconciler (`internal/telefish/reconciler.go`): upserts authoritative discovery results into the target registry, removing targets only after both `remove_missing_after` consecutive misses and `removal_grace_period` have elapsed — no target disappears from a single flaky discovery pass.
- `internal/telefish/registry.go`: exponential backoff with jitter on scrape failure, runtime state (failure counts, backoff, cached inventory) preserved across re-discovery of the same target.
- `scripts/redfish-discover.py`: pure-stdlib, OOB-friendly probe script to build the authoritative CSV from a CIDR or host list — run occasionally by a human, not as part of the live collection path.
- Unit test coverage (classifier, filters, registry/target backoff and lifecycle rules).
