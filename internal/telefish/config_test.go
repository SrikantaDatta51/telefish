package telefish

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "telefish.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("writing test config: %v", err)
	}
	return path
}

func TestLoadConfig_FleetModeAppliesDefaults(t *testing.T) {
	path := writeConfig(t, `
discovery:
  - name: node-bmcs
    mode: authoritative
    path: /etc/telefish/targets.csv
`)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.DiscoveryInterval.Duration() != 2*time.Minute {
		t.Errorf("DiscoveryInterval = %v, want 2m default", cfg.DiscoveryInterval.Duration())
	}
	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want info default", cfg.LogLevel)
	}
	if cfg.MaxConcurrentScrapes != 16 {
		t.Errorf("MaxConcurrentScrapes = %d, want 16 default", cfg.MaxConcurrentScrapes)
	}
	if cfg.Discovery[0].Scheme != "https" || cfg.Discovery[0].Format != "csv" || cfg.Discovery[0].FileErrorPolicy != "reject_all" {
		t.Errorf("discovery source defaults not applied: %+v", cfg.Discovery[0])
	}
}

func TestLoadConfig_LegacyModeRequiresNoDiscovery(t *testing.T) {
	path := writeConfig(t, `
address: "https://10.0.0.5"
username: telefish
password: secret
`)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.isLegacy() {
		t.Error("expected legacy mode with address set and no discovery sources")
	}
}

func TestLoadConfig_MissingAddressAndDiscoveryFails(t *testing.T) {
	path := writeConfig(t, "log_level: debug\n")
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("expected an error when neither address nor discovery is set")
	}
}

func TestLoadConfig_AuditModeRequiresCIDRs(t *testing.T) {
	path := writeConfig(t, `
discovery:
  - name: subnet-audit
    mode: audit
`)
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("expected an error when audit mode has no cidrs")
	}
}

func TestLoadConfig_AuthoritativeModeRequiresPath(t *testing.T) {
	path := writeConfig(t, `
discovery:
  - name: node-bmcs
    mode: authoritative
`)
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("expected an error when authoritative mode has no path")
	}
}

func TestLoadConfig_PasswordExpandedFromEnv(t *testing.T) {
	t.Setenv("TELEFISH_TEST_PASS", "s3cret-from-env")
	path := writeConfig(t, `
address: "https://10.0.0.5"
username: telefish
password: "$TELEFISH_TEST_PASS"
credentials:
  node-bmc:
    username: telefish
    password: "$TELEFISH_TEST_PASS"
`)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Password != "s3cret-from-env" {
		t.Errorf("Password = %q, want expanded env value", cfg.Password)
	}
	if cfg.Credentials["node-bmc"].Password != "s3cret-from-env" {
		t.Errorf("credential profile password = %q, want expanded env value", cfg.Credentials["node-bmc"].Password)
	}
}

func TestDuration_YAMLRoundTrip(t *testing.T) {
	path := writeConfig(t, `
address: "https://10.0.0.5"
per_target_timeout: 3s
`)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.PerTargetTimeout.Duration() != 3*time.Second {
		t.Errorf("PerTargetTimeout = %v, want 3s", cfg.PerTargetTimeout.Duration())
	}
}
