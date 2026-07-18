#!/usr/bin/env python3
"""
redfish-discover.py — ad-hoc Redfish fleet probe → authoritative CSV generator.

Run this occasionally (not as a service) to probe a set of BMC IPs or a CIDR,
identify which ones speak Redfish, classify them (node vs DPU, vendor, model,
serial), and emit the CSV that the Telegraf `inputs.redfish` file provider
consumes. A human reviews/commits the CSV — the plugin then treats it as the
source of truth. Keeps blind scanning OUT of the live telemetry path.

Pure stdlib (urllib/ssl/concurrent.futures) — no pip install required.

OOB-friendly by design: bounded workers + a global request-rate limit so probing
does not saturate the shared 1G management network.

Examples:
  # Probe a CIDR, self-signed BMC certs, write CSV
  ./redfish-discover.py --cidr 10.40.10.0/24 --insecure \\
      --username "$BMC_USER" --password "$BMC_PASS" \\
      --credential-profile node-bmc --datacenter dc1 --az az2 \\
      --workers 16 --rate 40 --output redfish-targets.csv

  # Probe an explicit host list (one host/IP per line, no scheme)
  ./redfish-discover.py --targets hosts.txt --insecure -o targets.csv

Exit codes: 0 ok, 2 usage error.
"""
import argparse
import base64
import csv
import ipaddress
import json
import os
import ssl
import sys
import threading
import time
import urllib.request
import urllib.error
from concurrent.futures import ThreadPoolExecutor, as_completed

DEFAULT_HEADERS = {"Accept": "application/json", "Accept-Encoding": "gzip"}
CSV_FIELDS = ["address", "computer_system_id", "credential_profile",
              "node_id", "target_type", "datacenter", "az", "rack", "enabled"]


class RateLimiter:
    """Simple global token-bucket: at most `rps` requests/sec across all workers.
    Protects the shared OOB network. rps<=0 disables limiting."""
    def __init__(self, rps: float):
        self.rps = rps
        self.lock = threading.Lock()
        self.next_slot = time.monotonic()

    def acquire(self):
        if self.rps <= 0:
            return
        with self.lock:
            now = time.monotonic()
            wait = self.next_slot - now
            if wait > 0:
                time.sleep(wait)
                now = time.monotonic()
            self.next_slot = max(now, self.next_slot) + 1.0 / self.rps


def build_opener(insecure: bool) -> urllib.request.OpenerDirector:
    ctx = ssl.create_default_context()
    if insecure:
        ctx.check_hostname = False
        ctx.verify_mode = ssl.CERT_NONE
    return urllib.request.build_opener(urllib.request.HTTPSHandler(context=ctx))


def get_json(opener, limiter, url, auth_header, timeout):
    limiter.acquire()
    req = urllib.request.Request(url, headers=dict(DEFAULT_HEADERS))
    if auth_header:
        req.add_header("Authorization", auth_header)
    with opener.open(req, timeout=timeout) as resp:
        raw = resp.read()
        if resp.headers.get("Content-Encoding") == "gzip":
            import gzip
            raw = gzip.decompress(raw)
        return json.loads(raw.decode("utf-8", "replace"))


def classify(manufacturer: str, model: str) -> tuple:
    """Return (target_type, node_type, platform_family) from standard fields.
    Mirrors the plugin's heuristic layer; the plugin refines further via rules."""
    m, md = manufacturer.lower(), model.lower()
    if "bluefield" in md or (("nvidia" in m or "mellanox" in m) and "dpu" in md):
        return "dpu_bmc", "dpu", "BlueField"
    if "dgx" in md:
        return "node_bmc", "gpu_compute", "DGX"
    if "hgx" in md:
        return "node_bmc", "gpu_compute", "HGX"
    if "dell" in m or "poweredge" in md:
        return "node_bmc", "cpu_compute", "PowerEdge"
    if "hpe" in m or "hewlett" in m or "proliant" in md:
        return "node_bmc", "cpu_compute", "ProLiant"
    return "node_bmc", "unknown", "generic"


def probe_host(host, opener, limiter, auth_header, timeout, scheme):
    """Probe one BMC. Returns a list of CSV row dicts (one per ComputerSystem),
    or [] if unreachable / not Redfish."""
    base = f"{scheme}://{host}"
    try:
        root = get_json(opener, limiter, f"{base}/redfish/v1", auth_header, timeout)
    except Exception as e:
        return [], f"{host}: unreachable/not-redfish ({type(e).__name__})"

    systems_uri = root.get("Systems", {}).get("@odata.id", "/redfish/v1/Systems")
    try:
        coll = get_json(opener, limiter, f"{base}{systems_uri}", auth_header, timeout)
    except Exception as e:
        return [], f"{host}: redfish ok but Systems failed ({type(e).__name__})"

    rows = []
    for member in coll.get("Members", []):
        sid = member.get("@odata.id", "")
        try:
            sysobj = get_json(opener, limiter, f"{base}{sid}", auth_header, timeout)
        except Exception:
            continue
        manufacturer = sysobj.get("Manufacturer", "") or ""
        model = sysobj.get("Model", "") or ""
        serial = sysobj.get("SerialNumber", "") or ""
        csid = sysobj.get("Id", "") or ""
        target_type, node_type, _fam = classify(manufacturer, model)
        node_id = (serial or sysobj.get("HostName") or host).strip()
        rows.append({
            "address": host,                 # BARE host, no scheme (plugin adds it)
            "computer_system_id": csid,      # pin the system id we discovered
            "credential_profile": "",        # filled from --credential-profile below
            "node_id": node_id,
            "target_type": target_type,
            "datacenter": "", "az": "", "rack": "",
            "enabled": "true",
        })
    if not rows:
        return [], f"{host}: redfish ok but no ComputerSystem members"
    return rows, f"{host}: {len(rows)} system(s) [{manufacturer} {model}]"


def expand_targets(args):
    hosts = []
    if args.cidr:
        net = ipaddress.ip_network(args.cidr, strict=False)
        if not net.is_private:
            sys.exit("refusing non-private CIDR; probe private OOB ranges only")
        if net.num_addresses > args.max_hosts:
            sys.exit(f"CIDR has {net.num_addresses} hosts > --max-hosts {args.max_hosts}")
        hosts += [str(ip) for ip in net.hosts()]
    if args.targets:
        with open(args.targets) as f:
            hosts += [ln.strip() for ln in f if ln.strip() and not ln.startswith("#")]
    hosts += args.hosts
    # de-dup, strip any pasted scheme
    seen, out = set(), []
    for h in hosts:
        h = h.replace("https://", "").replace("http://", "").rstrip("/")
        if h and h not in seen:
            seen.add(h); out.append(h)
    return out


def main():
    ap = argparse.ArgumentParser(description="Ad-hoc Redfish probe → CSV generator")
    src = ap.add_argument_group("targets")
    src.add_argument("--cidr", help="private CIDR to probe, e.g. 10.40.10.0/24")
    src.add_argument("--targets", help="file of hosts/IPs (one per line, no scheme)")
    src.add_argument("hosts", nargs="*", help="explicit hosts/IPs")
    ap.add_argument("--max-hosts", type=int, default=1024)
    auth = ap.add_argument_group("auth")
    auth.add_argument("--username", default=os.environ.get("REDFISH_USER", ""))
    auth.add_argument("--password", default=os.environ.get("REDFISH_PASS", ""))
    ap.add_argument("--scheme", default="https")
    ap.add_argument("--insecure", action="store_true", help="skip TLS verify (self-signed BMCs)")
    ap.add_argument("--timeout", type=float, default=8.0)
    ap.add_argument("--workers", type=int, default=16, help="bounded concurrency (OOB-friendly)")
    ap.add_argument("--rate", type=float, default=40.0, help="global max requests/sec (0=unlimited)")
    ap.add_argument("--credential-profile", default="node-bmc")
    ap.add_argument("--datacenter", default="")
    ap.add_argument("--az", default="")
    ap.add_argument("--rack", default="")
    ap.add_argument("-o", "--output", default="-", help="CSV output path ('-' = stdout)")
    args = ap.parse_args()

    hosts = expand_targets(args)
    if not hosts:
        ap.error("no targets: provide --cidr, --targets, or positional hosts")

    auth_header = None
    if args.username:
        token = base64.b64encode(f"{args.username}:{args.password}".encode()).decode()
        auth_header = f"Basic {token}"

    opener = build_opener(args.insecure)
    limiter = RateLimiter(args.rate)

    print(f"# probing {len(hosts)} hosts, workers={args.workers}, rate={args.rate}/s",
          file=sys.stderr)
    all_rows, reachable = [], 0
    with ThreadPoolExecutor(max_workers=args.workers) as ex:
        futs = {ex.submit(probe_host, h, opener, limiter, auth_header,
                          args.timeout, args.scheme): h for h in hosts}
        for fut in as_completed(futs):
            rows, msg = fut.result()
            print(f"#   {msg}", file=sys.stderr)
            if rows:
                reachable += 1
                for r in rows:
                    r["credential_profile"] = args.credential_profile
                    r["datacenter"] = args.datacenter
                    r["az"] = args.az
                    r["rack"] = args.rack
                all_rows += rows

    all_rows.sort(key=lambda r: (r["address"], r["computer_system_id"]))
    out = sys.stdout if args.output == "-" else open(args.output, "w", newline="")
    try:
        w = csv.DictWriter(out, fieldnames=CSV_FIELDS)
        w.writeheader()
        w.writerows(all_rows)
    finally:
        if out is not sys.stdout:
            out.close()
    print(f"# done: {reachable}/{len(hosts)} redfish hosts, {len(all_rows)} systems → "
          f"{args.output}", file=sys.stderr)


if __name__ == "__main__":
    main()
