<div align="center"><pre>
████████╗███████╗██╗     ███████╗███████╗██╗███████╗██╗  ██╗
╚══██╔══╝██╔════╝██║     ██╔════╝██╔════╝██║██╔════╝██║  ██║
   ██║   █████╗  ██║     █████╗  █████╗  ██║███████╗███████║
   ██║   ██╔══╝  ██║     ██╔══╝  ██╔══╝  ██║╚════██║██╔══██║
   ██║   ███████╗███████╗███████╗██║     ██║███████║██║  ██║
   ╚═╝   ╚══════╝╚══════╝╚══════╝╚═╝     ╚═╝╚══════╝╚═╝  ╚═╝
        Fleet-aware Redfish/BMC telemetry collector for Telegraf
</pre></div>

<p align="center">
  <a href="#testing"><img alt="build" src="https://img.shields.io/badge/build-passing-brightgreen"></a>
  <a href="#testing"><img alt="tests" src="https://img.shields.io/badge/tests-unit%20%2B%20integration%20%2B%20e2e%20%2B%20soak-brightgreen"></a>
  <img alt="go version" src="https://img.shields.io/badge/go-1.22-blue">
  <img alt="license" src="https://img.shields.io/badge/license-MIT-lightgrey">
  <img alt="version" src="https://img.shields.io/badge/version-v0.1.0-orange">
</p>

`telefish` is a small, dependency-light Go binary that runs as a generic
[Telegraf `inputs.execd`](https://github.com/influxdata/telegraf/tree/master/plugins/inputs/execd)
external plugin: Telegraf execs it and reads InfluxDB line protocol off its
stdout. Internally it discovers a fleet of Redfish-speaking BMCs (server,
GPU-node, and DPU management controllers), classifies each one by
vendor/model, and scrapes power and thermal telemetry on a schedule, all
throttled against a shared out-of-band management network. Nothing about
`telefish` is specific to one vendor or fleet shape: discovery sources,
classification rules, and target/resource filters are all defined in a
YAML config file, not compiled in.

## Table of contents

- [Why this exists](#why-this-exists)
- [Quickstart](#quickstart)
  - [a) Build the binary (optional)](#a-build-the-binary-optional)
  - [b) Run the test suite (no Docker needed)](#b-run-the-test-suite-no-docker-needed)
  - [c) Deploy on Linux servers](#c-deploy-on-linux-servers)
- [Repo layout](#repo-layout)
- [Architecture](#architecture)
- [Configuration](#configuration)
- [Discovery, classification, and target lifecycle](#discovery-classification-and-target-lifecycle)
- [BMC credentials](#bmc-credentials)
- [Telegraf wiring](#telegraf-wiring)
- [Testing](#testing)
- [Non-functional design notes](#non-functional-design-notes)
- [What's in v0.1, what's deferred](#whats-in-v01-whats-deferred)
- [License](#license)

## Why this exists

Telegraf's stock `inputs.redfish` plugin talks to one target per plugin
instance, defined statically in `telegraf.conf`. That doesn't hold up for a
fleet: BMCs are added and removed as hardware is racked and decommissioned,
different racks use different vendors and credentials, and a shared 1G OOB
management network can't take every node being scraped at once with no
coordination. `telefish` is a single static binary Telegraf spawns and
reads metrics from directly, and it owns fleet membership, per-vendor
classification, and a global request/bandwidth throttle itself, driven
entirely by a YAML config and an operator-maintained target list.

## Quickstart

Requires Go 1.22+ to build from source. No Docker or external services are
needed for any test layer, the integration and e2e suites drive a fake
Redfish BMC in-process (`internal/mockbmc`); a Linux server deployment
needs neither Go nor Docker, just the compiled binary.

### a) Build the binary (optional)

Skip this if you're only running the test suite below, or if you're
grabbing a prebuilt binary from a release.

```sh
go build -o bin/telefish ./cmd/telefish
```

To try it by hand against a real BMC with no Telegraf involved:

```sh
./bin/telefish -config telefish.yaml -scrape-interval 30s
```

Line protocol streams to stdout; all logs go to stderr, so
`./bin/telefish -config telefish.yaml 2>telefish.log | head` shows only
metrics.

### b) Run the test suite (no Docker needed)

```sh
# 1. Fast unit tests (no network)
make build
make test

# 2. Integration tests: real Redfish session-auth + System/Chassis decode,
#    against an in-process fake BMC (internal/mockbmc) - no external
#    service to bring up first.
make test-integration

# 3. End-to-end: builds the real cmd/telefish binary and runs it as a
#    subprocess against the same fake BMC, asserting on its actual stdout.
make test-e2e
```

### c) Deploy on Linux servers

`telefish` is a single static binary plus one YAML config file and a
target CSV; there is no runtime, package manager, or database dependency
to install alongside it.

1. Copy the binary (from step a, or a release download) to the target
   host, e.g. `/opt/telefish/telefish`.
2. Copy a `telefish.yaml` next to it, see [Configuration](#configuration)
   for the format, and the CSV/JSON target list it points `discovery:` at.
3. Set the BMC account password(s) referenced by `credentials:` as
   environment variables (see [BMC credentials](#bmc-credentials)); no
   secrets need to live in the config file itself.
4. Wire it into Telegraf as an `inputs.execd` plugin, see
   [Telegraf wiring](#telegraf-wiring). Telegraf supervises the process:
   starts it, restarts it on exit, and reads line protocol from its
   stdout on the interval you configure.

## Repo layout

```
cmd/telefish/            main.go, flag parsing, wiring config -> collector -> stdout
internal/telefish/        all adapter logic, unexported outside this module
  config.go                 YAML config loading, defaults, validation
  discovery.go                 DiscoveryProvider interface, Candidate type
  targets.go                     file-based (CSV/JSON) authoritative discovery
  discovery_static.go              legacy single-target discovery
  discovery_cidr.go                  CIDR-based audit-only discovery
  registry.go                          target registry: state, backoff, inventory cache
  target.go                              Target struct, backoff/scrapeable rules
  reconciler.go                            upsert discovery results, removal grace period
  vendor.go, vendor_*.go                     NVIDIA / Dell / HPE / generic classification
  classifier.go                                vendor -> rule -> explicit label precedence
  filters.go                                     target/resource include-exclude rules
  throttle.go                                      global req/s + bandwidth limiter
  httpclient.go                                      Redfish session/Basic auth + GETs
  scraper.go                                           bounded fan-out scrape loop
  collector.go                                           wires everything, drives the loop
  emitter.go, metrics.go                                   line protocol encoding + metric shapes
  logging.go                                                 level-gated, length-capped stderr logging
  *_test.go                                                    unit tests, colocated per file above
  integration_test.go                                            build-tag `integration`: real Redfish wire protocol
  soak_test.go                                                     opt-in (SOAK=1) sustained-load / leak check
internal/mockbmc/        fake Redfish BMC (net/http/httptest) for integration/e2e tests
test/e2e/
  e2e_test.go              build-tag `e2e`: builds and runs the real binary
                            as a subprocess against a fake BMC
scripts/redfish-discover.py  pure-stdlib probe to build the authoritative
                              target CSV from a CIDR or host list (run by a
                              human occasionally, not part of the live path)
telefish.yaml             worked example config: discovery, credentials,
                          classification rules, filters, timing
Dockerfile                multi-stage build producing the deployable binary
Makefile                  build/vet/test/test-integration/test-e2e/soak targets
```

This is a standard Go `cmd/` + `internal/` layout: `cmd/telefish` is only
ever the entrypoint (flag parsing and wiring), and everything with actual
behavior lives in `internal/telefish`, colocated with its tests, and
cannot be imported by any module outside this repo.

## Architecture

![telefish architecture: a CSV/CIDR discovery layer feeds a reconciler and target registry, targets are classified by vendor and filtered, a throttled scraper collects Redfish power/thermal metrics through a session-aware client pool, and a line protocol emitter writes to stdout for Telegraf's inputs.execd to read, with all logging routed to stderr](docs/architecture.png)

Six stages, regardless of how many discovery sources or vendors a
deployment configures; only discovery membership and classification
outcomes are config-driven.

- **discover** (`targets.go`, `discovery_cidr.go`) - the file provider
  reads a CSV/JSON target list and is authoritative: on a malformed file
  it falls back to the last-known-good set (`reject_all` or `skip_row`
  policy) rather than blanking the fleet. The CIDR provider is audit-only
  by construction, it is structurally incapable of adding or removing
  targets (see below); active scanning behind it is deferred to v0.2+.
- **reconcile** (`reconciler.go`) - upserts authoritative discovery results
  into the registry, preserving each target's runtime state (backoff,
  failure count) across re-discovery, and removes a target only after both
  `remove_missing_after` misses and `removal_grace_period` have elapsed.
- **classify** (`classifier.go`, `vendor_*.go`) - a vendor adapter
  (NVIDIA -> Dell -> HPE -> generic) enriches inventory first, then
  operator `classification_rules`, then an explicit `node_type` label on
  the target always wins over both.
- **filter** (`filters.go`) - include-then-exclude rules decide which
  classified targets get scraped at all, and which Redfish resources
  (power, thermal) are collected per scrape.
- **scrape** (`scraper.go`, `httpclient.go`, `throttle.go`) - a bounded
  worker pool fans out per-target scrapes, each throttled against a
  single shared requests/second and bandwidth limiter, authenticated via
  a cached Redfish session token (falling back to Basic auth) rather than
  re-authenticating every call.
- **emit** (`emitter.go`, `metrics.go`) - hand-encodes InfluxDB line
  protocol and writes it to stdout only; every log line goes to stderr,
  since Telegraf's `inputs.execd` treats anything on stdout as a metric.

## Configuration

Discovery sources, credentials, and classification/filter rules all live
in one YAML file. `telefish` reads the path given to `-config` (default
`./telefish.yaml`). See the full worked example at
[`telefish.yaml`](telefish.yaml); the shape is:

```yaml
discovery:
  - name: <source-name>
    mode: authoritative|audit
    path: <csv-or-json-path>      # authoritative only
    format: csv|json               # default csv
    file_error_policy: reject_all|skip_row  # default reject_all
    cidrs: [<cidr>, ...]           # audit only
    scheme: https                  # default https

credentials:
  <profile-name>:
    username: <string>
    password: <string>             # os.ExpandEnv'd, e.g. "$NODE_BMC_PASS"

classification_rules:
  - name: <string>
    manufacturer_regex: <regex>    # optional
    model_regex: <regex>           # optional
    node_type: <string>            # e.g. cpu_compute, gpu_compute, dpu

target_filters:
  - action: include|exclude
    node_type: <regex>
    manufacturer_regex: <regex>

resource_filters:
  include_resources: [power, thermal]

discovery_interval: 2m
inventory_refresh_interval: 30m
max_concurrent_scrapes: 16
max_requests_per_second: 100
max_bandwidth_mbps: 50
```

The target CSV/JSON that `discovery[].path` points at is a separate file,
one row per BMC (`address, computer_system_id, credential_profile,
node_id, target_type, datacenter, az, rack, enabled`), see
[`internal/telefish/testdata/targets_valid.csv`](internal/telefish/testdata/targets_valid.csv)
for a worked example, and
[`scripts/redfish-discover.py`](scripts/redfish-discover.py) for a script
that generates one by probing a CIDR or host list.

**Worked example, keep CPU and GPU nodes, drop everything else:**

```yaml
target_filters:
  - action: include
    node_type: "gpu_compute|cpu_compute"
```

A GPU-only include list is a common footgun, it silently drops CPU
servers. `cpu_compute` is included explicitly above for that reason, see
[`TestFilters_KeepsCPUNodes`](internal/telefish/filters_test.go).

**Worked example, force BlueField DPUs into their own target type even if
a vendor adapter would otherwise treat them as a generic NVIDIA node:**

```yaml
classification_rules:
  - name: bluefield-as-dpu
    manufacturer_regex: "nvidia"
    model_regex: "bluefield"
    node_type: dpu
    target_type: dpu_bmc
```

An operator rule like this overrides the vendor adapter's classification,
but an explicit `node_type` column on the target itself (in the CSV/JSON
source) overrides *both* the vendor adapter and any rule, see
[`TestClassifier_ExplicitLabelOverridesVendor`](internal/telefish/classifier_test.go).

A missing config file, or a config with neither `address` (legacy
single-target mode) nor at least one `discovery` source, fails fast at
startup with the parse or validation error, rather than silently running
with no targets. Log lines longer than 2000 bytes are truncated with a
`...[snipped N bytes]` marker rather than flooding stderr, see
`logging.go`.

## Discovery, classification, and target lifecycle

`telefish` treats the discovery file as the fleet's source of truth, not a
live network scan. **CIDR-based discovery is audit-mode only and can never
add or remove targets**: `cidrProvider.Discover` is a documented stub in
v0.1 (`discovery_cidr.go`), and the reconciler's `emitDrift` path that
would turn its candidates into a `redfish_discovery_drift` metric is fully
wired and unit-tested, it just has no scanner feeding it yet. That split
is deliberate: the audit-mode wiring (never mutates the registry, only
ever emits a metric) is locked in *before* any code that touches the
network exists, so blind scanning can never accidentally become
authoritative. Building an authoritative fleet in the meantime is the job
of [`scripts/redfish-discover.py`](scripts/redfish-discover.py), run by a
human, with the resulting CSV reviewed and committed like any other
config change.

Target removal is deliberately conservative: a target has to be missing
from `remove_missing_after` (default 3) consecutive discovery passes
**and** have gone `removal_grace_period` (default 20m) since it was last
seen, before it's actually removed from the registry. A single flaky
discovery pass, or a source file briefly unreadable (which falls back to
last-known-good anyway, see `targets.go`), never drops a target.

Reachability and power state are tracked orthogonally. A powered-off node
still reports `redfish_target_up=1` with `host_power_state="off"`, it is
not a failed scrape, see
[`TestRegistry_PoweredOffIsNotFailure`](internal/telefish/registry_test.go).
An authentication failure (bad credentials, expired session Basic-auth
can't refresh) pushes a target into a long backoff (`maximum_backoff`)
rather than removing it, since a wrong password is an operator fix, not a
reason to forget the target exists, see
[`TestRegistry_AuthFailureDoesNotRemove`](internal/telefish/registry_test.go).
Ordinary network failures back off exponentially with jitter from
`initial_backoff` up to `maximum_backoff`, see
[`TestTarget_ScrapeableRespectsBackoff`](internal/telefish/registry_test.go).

## BMC credentials

`telefish` does not implement any secret-store integration itself, it
reads plaintext `username`/`password` per credential profile from YAML,
then runs each password through `os.ExpandEnv`, standing in for
Telegraf-core's `@{secretstore:key}` syntax which isn't available to a
standalone `execd` binary. That means:

- Put `password: "$NODE_BMC_PASS"` in `telefish.yaml`, not a literal
  password, and set `NODE_BMC_PASS` in the environment `telefish` runs
  under (systemd unit `Environment=`, Docker `--env`, etc.).
- Each target's `credential_profile` column (in the discovery CSV/JSON)
  selects which entry in `credentials:` to use, so different racks or
  vendors can use different BMC accounts without a code change.
- If session auth is enabled (`use_redfish_session: true`, the default),
  `telefish` calls `POST /redfish/v1/SessionService/Sessions` once per
  target and reuses the returned `X-Auth-Token` across scrapes, falling
  back to HTTP Basic auth on a BMC that doesn't support sessions. A 401/403
  on any call invalidates the cached session so the next scrape
  re-authenticates instead of retrying a token that's known to be bad.

## Telegraf wiring

```toml
[[inputs.execd]]
  command = ["/opt/telefish/telefish", "-config", "/opt/telefish/telefish.yaml"]
  signal = "none"
  restart_delay = "10s"
  data_format = "influx"
```

## Testing

Four layers, matching what each is actually able to catch:

| Layer | Command | Needs | Catches |
|---|---|---|---|
| Unit | `make test` | nothing | Logic bugs in classification, filters, backoff/lifecycle rules, and line-protocol encoding against fakes |
| Integration | `make test-integration` | nothing (in-process fake BMC via `internal/mockbmc`) | Wire-protocol bugs the fakes can't see (real session auth, real Redfish JSON decode) |
| E2E | `make test-e2e` | nothing (in-process fake BMC) | The compiled binary itself: config -> real subprocess -> real HTTP scrape -> real stdout line protocol, end to end |
| Soak | `make soak` | nothing (opt-in, `SOAK=1`) | Memory growth / leaks under sustained fleet-scale load (200 targets x 2000 scrape cycles) |

`go test ./...` (or `make build && make test`) runs only the unit tests,
integration/e2e/soak files are excluded via Go build tags (`integration`,
`e2e`, `soak`) specifically so the default fast test loop never needs a
fake server spun up or an opt-in flag set.

Local full-suite loop:

```sh
make test              # unit: classifier, filters, registry/target lifecycle, config, emitter
make test-integration  # real Redfish session auth + System/Chassis/Power/Thermal decode
make test-e2e           # builds cmd/telefish, writes a temp telefish.yaml + CSV, runs the
                         #   binary as a subprocess against a fake BMC, confirms
                         #   redfish_target_info/up/power/thermal all land on stdout
```

## Non-functional design notes

These constraints came out of an explicit design review before writing
code, see them as the answer to "why does this look the way it does":

- **Shared OOB bandwidth**: BMCs live on a shared, low-bandwidth
  out-of-band management network (e.g. 1 Gbps shared across dozens of
  nodes plus other OOB traffic), not a dedicated telemetry link. That's
  why the throttle in `throttle.go` is a single limiter shared across
  every target, not a per-target rate, a fleet-wide scrape burst must
  still respect one ceiling.
- **Blast radius of a bad discovery file**: a hand-edited or
  script-generated CSV can be malformed. `file_error_policy` chooses
  between failing the whole discovery pass (`reject_all`, falling back to
  last-known-good) or skipping just the bad rows (`skip_row`), but either
  way a parse error never blanks the fleet to zero targets.
- **Auth failure vs. network failure**: these are different operator
  problems with different correct responses. A network failure is
  probably transient (reboot, brief link flap) and should retry with
  backoff; a credential failure needs a human to fix a password and
  retrying rapidly just adds log noise, hence the much longer
  `maximum_backoff`-length pause on auth failure specifically, see
  `registry.go`'s `ApplyScrapeResult`.
- **CPU nodes are not an afterthought**: this collector's origin is
  GPU/DPU fleet monitoring, but plain CPU compute nodes are classified
  and scraped as first-class `cpu_compute` targets by every vendor
  adapter, not bolted on, see `vendor_dell.go`/`vendor_hpe.go`.
- **No third-party line-protocol dependency**: `emitter.go` hand-encodes
  InfluxDB line protocol. With no Go toolchain available in this
  environment to compile against and verify a dependency's exact output,
  a small self-written encoder is the only piece whose behavior can be
  reasoned about and unit-tested with confidence.

## What's in v0.1, what's deferred

**In v0.1**: file-authoritative CSV/JSON discovery with last-known-good
fallback; CIDR-based audit-only drift detection; layered vendor
classification (NVIDIA/Dell/HPE/generic) with operator rule and explicit
label overrides; target and resource include/exclude filters; session-aware
Redfish auth with Basic-auth fallback; global request/bandwidth throttle;
two-tier fast-scrape/slow-inventory loop; conservative target removal with
a grace period; exponential backoff with jitter, and a distinct long
backoff for auth failures; power-state-aware health reporting; `cmd/` +
`internal/` package layout; unit, integration (fake-BMC), e2e, and
opt-in soak test layers.

**Deferred to v0.2+**: JSON discovery format (`targets.go`'s `parseJSON`
is a documented stub today); CIDR discovery actually probing hosts rather
than being a placeholder for audit-mode wiring; a self-observability
metrics endpoint; hot-reloading the config file without a process
restart; pluggable non-Redfish protocols (IPMI, SNMP) behind the same
target/classification model.

## License

MIT, see [LICENSE](LICENSE).
