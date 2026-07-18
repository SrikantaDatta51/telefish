package telefish

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// Duration wraps time.Duration with YAML string parsing ("2m", "30s"),
// since yaml.v3 has no native duration support.
type Duration time.Duration

func (d Duration) Duration() time.Duration { return time.Duration(d) }

func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	var s string
	if err := node.Decode(&s); err != nil {
		return err
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	*d = Duration(parsed)
	return nil
}

func (d Duration) MarshalYAML() (interface{}, error) {
	return time.Duration(d).String(), nil
}

type CredentialProfile struct {
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

type DiscoveryConfig struct {
	Name             string   `yaml:"name"`
	Mode             string   `yaml:"mode"`
	Path             string   `yaml:"path"`
	Format           string   `yaml:"format"`
	FileErrorPolicy  string   `yaml:"file_error_policy"`
	Scheme           string   `yaml:"scheme"`
	CIDRs            []string `yaml:"cidrs"`
	MaxHosts         int      `yaml:"max_hosts"`
}

// Config is the full standalone-binary configuration, loaded from YAML.
// It supports two discovery modes: legacy (a single Address, for
// backward-compat with the original single-target telegraf plugin design)
// and fleet (one or more Discovery sources).
type Config struct {
	// Legacy single-target fields.
	Address          string `yaml:"address"`
	Username         string `yaml:"username"`
	Password         string `yaml:"password"`
	ComputerSystemID string `yaml:"computer_system_id"`

	IncludeMetrics []string `yaml:"include_metrics"`

	DiscoveryInterval        Duration `yaml:"discovery_interval"`
	InventoryRefreshInterval Duration `yaml:"inventory_refresh_interval"`
	CollectionJitter         Duration `yaml:"collection_jitter"`

	MaxConcurrentDiscovery int      `yaml:"max_concurrent_discovery"`
	MaxConcurrentScrapes   int      `yaml:"max_concurrent_scrapes"`
	PerTargetTimeout       Duration `yaml:"per_target_timeout"`
	ResultBatchSize        int      `yaml:"result_batch_size"`

	MaxRequestsPerSecond float64 `yaml:"max_requests_per_second"`
	MaxBandwidthMbps     float64 `yaml:"max_bandwidth_mbps"`

	RemoveMissingAfter int      `yaml:"remove_missing_after"`
	RemovalGracePeriod Duration `yaml:"removal_grace_period"`
	InitialBackoff     Duration `yaml:"initial_backoff"`
	MaximumBackoff     Duration `yaml:"maximum_backoff"`

	EmitInventoryMetric bool `yaml:"emit_inventory_metric"`
	AddInventoryTags    bool `yaml:"add_inventory_tags"`
	AddSerialNumberTag  bool `yaml:"add_serial_number_tag"`

	UseRedfishSession  bool   `yaml:"use_redfish_session"`
	HTTPGzip           bool   `yaml:"http_gzip"`
	InsecureSkipVerify bool   `yaml:"insecure_skip_verify"`
	TLSCA              string `yaml:"tls_ca"`

	Discovery          []DiscoveryConfig            `yaml:"discovery"`
	Credentials        map[string]CredentialProfile  `yaml:"credentials"`
	ClassificationRules []ClassificationRule         `yaml:"classification_rules"`
	TargetFilters      []FilterRule                  `yaml:"target_filters"`
	ResourceFilters    ResourceFilter                 `yaml:"resource_filters"`

	LogLevel string `yaml:"log_level"`
}

func (c *Config) isLegacy() bool {
	return c.Address != "" && len(c.Discovery) == 0
}

func (c *Config) applyDefaults() {
	if c.DiscoveryInterval == 0 {
		c.DiscoveryInterval = Duration(2 * time.Minute)
	}
	if c.InventoryRefreshInterval == 0 {
		c.InventoryRefreshInterval = Duration(30 * time.Minute)
	}
	if c.CollectionJitter == 0 {
		c.CollectionJitter = Duration(15 * time.Second)
	}
	if c.PerTargetTimeout == 0 {
		c.PerTargetTimeout = Duration(8 * time.Second)
	}
	if c.MaxConcurrentDiscovery == 0 {
		c.MaxConcurrentDiscovery = 4
	}
	if c.MaxConcurrentScrapes == 0 {
		c.MaxConcurrentScrapes = 16
	}
	if c.ResultBatchSize == 0 {
		c.ResultBatchSize = 500
	}
	if c.RemoveMissingAfter == 0 {
		c.RemoveMissingAfter = 3
	}
	if c.RemovalGracePeriod == 0 {
		c.RemovalGracePeriod = Duration(20 * time.Minute)
	}
	if c.InitialBackoff == 0 {
		c.InitialBackoff = Duration(30 * time.Second)
	}
	if c.MaximumBackoff == 0 {
		c.MaximumBackoff = Duration(15 * time.Minute)
	}
	if c.MaxBandwidthMbps == 0 {
		c.MaxBandwidthMbps = 50
	}
	if c.MaxRequestsPerSecond == 0 {
		c.MaxRequestsPerSecond = 100
	}
	if c.LogLevel == "" {
		c.LogLevel = "info"
	}
	for i := range c.Discovery {
		d := &c.Discovery[i]
		if d.Scheme == "" {
			d.Scheme = "https"
		}
		if d.Format == "" {
			d.Format = "csv"
		}
		if d.FileErrorPolicy == "" {
			d.FileErrorPolicy = "reject_all"
		}
		if d.Mode == "" {
			d.Mode = "authoritative"
		}
	}
}

func (c *Config) validate() error {
	if !c.isLegacy() && len(c.Discovery) == 0 {
		return fmt.Errorf("config must set either address (legacy mode) or at least one discovery source")
	}
	for _, d := range c.Discovery {
		switch d.Mode {
		case "authoritative":
			if d.Path == "" {
				return fmt.Errorf("discovery %q: authoritative mode requires path", d.Name)
			}
		case "audit":
			if len(d.CIDRs) == 0 {
				return fmt.Errorf("discovery %q: audit mode requires cidrs", d.Name)
			}
		default:
			return fmt.Errorf("discovery %q: mode must be authoritative or audit, got %q", d.Name, d.Mode)
		}
	}
	if c.MaxConcurrentScrapes < 1 {
		return fmt.Errorf("max_concurrent_scrapes must be >= 1")
	}
	return nil
}

// LoadConfig reads and validates a YAML config file. Passwords (legacy and
// per-credential-profile) are expanded via os.ExpandEnv, standing in for
// telegraf-core's @{secretstore:key} syntax which isn't available to a
// standalone binary.
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config: %w", err)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing config: %w", err)
	}

	cfg.Password = os.ExpandEnv(cfg.Password)
	for name, cred := range cfg.Credentials {
		cred.Password = os.ExpandEnv(cred.Password)
		cfg.Credentials[name] = cred
	}

	cfg.applyDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}
