//go:build e2e

// Package e2e builds and runs the real cmd/telefish binary as a subprocess
// against a fake Redfish BMC (internal/mockbmc), and asserts on the line
// protocol it actually writes to stdout - the only test layer that
// exercises main.go's flag parsing, config loading, and the collector's
// full discover -> classify -> scrape -> emit loop end to end.
package e2e

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SrikantaDatta51/telefish/internal/mockbmc"
)

func buildBinary(t *testing.T, dir string) string {
	t.Helper()
	bin := filepath.Join(dir, "telefish")
	cmd := exec.Command("go", "build", "-o", bin, "./../../cmd/telefish")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("building telefish: %v\n%s", err, out)
	}
	return bin
}

func TestE2E_DiscoverClassifyScrapeEmit(t *testing.T) {
	srv := mockbmc.NewServer(mockbmc.Options{
		Manufacturer: "NVIDIA",
		Model:        "DGX B200",
		SerialNumber: "SN-E2E-001",
		PowerState:   "On",
		RequireAuth:  true,
		Username:     "telefish",
		Password:     "s3cret",
		PowerWatts:   6100,
	})
	defer srv.Close()

	dir := t.TempDir()
	bin := buildBinary(t, dir)

	csvPath := filepath.Join(dir, "targets.csv")
	csv := "address,computer_system_id,credential_profile,node_id,target_type,datacenter,az,rack,enabled\n" +
		srv.URL + ",,node-bmc,dgx-e2e-001,node_bmc,dc1,az1,rack1,true\n"
	if err := os.WriteFile(csvPath, []byte(csv), 0o644); err != nil {
		t.Fatalf("writing targets.csv: %v", err)
	}

	cfgPath := filepath.Join(dir, "telefish.yaml")
	cfg := fmt.Sprintf(`
discovery:
  - name: e2e
    mode: authoritative
    path: %s
    format: csv
credentials:
  node-bmc:
    username: telefish
    password: s3cret
insecure_skip_verify: true
discovery_interval: 30s
inventory_refresh_interval: 30s
per_target_timeout: 5s
log_level: debug
`, csvPath)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		t.Fatalf("writing telefish.yaml: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, "-config", cfgPath, "-scrape-interval", "300ms")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		t.Fatalf("starting telefish: %v", err)
	}
	defer cmd.Process.Kill()

	seen := map[string]bool{}
	want := []string{"redfish_target_info", "redfish_target_up", "redfish_power", "redfish_thermal"}

	scanner := bufio.NewScanner(stdout)
	deadline := time.Now().Add(10 * time.Second)
	for scanner.Scan() && time.Now().Before(deadline) {
		line := scanner.Text()
		for _, m := range want {
			if strings.HasPrefix(line, m+",") || strings.HasPrefix(line, m+" ") {
				seen[m] = true
			}
		}
		if len(seen) == len(want) {
			break
		}
	}
	cmd.Process.Kill()

	for _, m := range want {
		if !seen[m] {
			t.Errorf("never saw measurement %q on stdout; stderr:\n%s", m, stderr.String())
		}
	}
}
