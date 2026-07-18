package telefish

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

var requiredHeaders = []string{
	"address", "computer_system_id", "credential_profile", "node_id", "target_type", "enabled",
}

// fileProvider is the file-authoritative discovery source: a hand-maintained
// CSV (or JSON) watched for changes. On a parse failure it falls back to the
// last-known-good candidate set rather than returning an empty fleet, so a
// bad hand-edit never blanks the fleet.
type fileProvider struct {
	cfg  DiscoveryConfig
	log  Logger
	last []Candidate
}

func newFileProvider(cfg DiscoveryConfig, log Logger) *fileProvider {
	return &fileProvider{cfg: cfg, log: log}
}

func (p *fileProvider) Name() string      { return p.cfg.Name }
func (p *fileProvider) Mode() ProviderMode { return ModeAuthoritative }

func (p *fileProvider) Discover(ctx context.Context) ([]Candidate, error) {
	f, err := os.Open(p.cfg.Path)
	if err != nil {
		return p.retainLastGood(fmt.Errorf("opening discovery file %s: %w", p.cfg.Path, err))
	}
	defer f.Close()

	var cands []Candidate
	switch p.cfg.Format {
	case "json":
		cands, err = p.parseJSON(f)
	default:
		cands, err = p.parseCSV(f)
	}
	if err != nil {
		return p.retainLastGood(err)
	}

	p.store(cands)
	return cands, nil
}

func (p *fileProvider) parseCSV(f io.Reader) ([]Candidate, error) {
	r := csv.NewReader(f)
	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("reading CSV header: %w", err)
	}
	idx, err := indexHeader(header)
	if err != nil {
		return nil, err
	}

	var cands []Candidate
	seenAddr := map[string]bool{}

	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if p.cfg.FileErrorPolicy == "skip_row" {
				if p.log != nil {
					p.log.Warnf("skipping malformed row in %s: %v", p.cfg.Path, err)
				}
				continue
			}
			return nil, fmt.Errorf("parsing row: %w", err)
		}

		c, err := rowToCandidate(rec, idx, p.cfg.Scheme)
		if err != nil {
			if p.cfg.FileErrorPolicy == "skip_row" {
				if p.log != nil {
					p.log.Warnf("skipping invalid row in %s: %v", p.cfg.Path, err)
				}
				continue
			}
			return nil, err
		}

		norm := normalizeAddress(c.Address)
		if seenAddr[norm] {
			if p.cfg.FileErrorPolicy == "skip_row" {
				if p.log != nil {
					p.log.Warnf("skipping duplicate address %s in %s", c.Address, p.cfg.Path)
				}
				continue
			}
			return nil, fmt.Errorf("duplicate address %s in %s", c.Address, p.cfg.Path)
		}
		seenAddr[norm] = true

		cands = append(cands, c)
	}

	return cands, nil
}

func (p *fileProvider) parseJSON(f io.Reader) ([]Candidate, error) {
	return nil, fmt.Errorf("json discovery format not yet implemented")
}

func indexHeader(header []string) (map[string]int, error) {
	idx := map[string]int{}
	for i, h := range header {
		idx[strings.TrimSpace(strings.ToLower(h))] = i
	}
	for _, req := range requiredHeaders {
		if _, ok := idx[req]; !ok {
			return nil, fmt.Errorf("missing required CSV column %q", req)
		}
	}
	return idx, nil
}

func rowToCandidate(rec []string, idx map[string]int, scheme string) (Candidate, error) {
	get := func(col string) string {
		i, ok := idx[col]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}

	addr := get("address")
	if addr == "" {
		return Candidate{}, fmt.Errorf("row missing address")
	}

	enabled := true
	if raw := get("enabled"); raw != "" {
		var err error
		enabled, err = strconv.ParseBool(raw)
		if err != nil {
			return Candidate{}, fmt.Errorf("invalid enabled value %q for address %s: %w", raw, addr, err)
		}
	}

	return Candidate{
		Address:           bmcURL(addr, scheme),
		ComputerSystemID:  get("computer_system_id"),
		CredentialProfile: get("credential_profile"),
		NodeID:            get("node_id"),
		TargetType:        get("target_type"),
		Datacenter:        get("datacenter"),
		AZ:                get("az"),
		Rack:              get("rack"),
		Enabled:           enabled,
	}, nil
}

func (p *fileProvider) store(cands []Candidate) {
	p.last = cands
}

func (p *fileProvider) retainLastGood(err error) ([]Candidate, error) {
	if p.log != nil {
		p.log.Warnf("discovery source %s falling back to last-known-good (%d targets): %v", p.cfg.Name, len(p.last), err)
	}
	return p.last, err
}

func bmcURL(raw, scheme string) string {
	if scheme == "" {
		scheme = "https"
	}
	if i := strings.Index(raw, "://"); i != -1 {
		raw = raw[i+3:]
	}
	return scheme + "://" + raw
}

func normalizeAddress(addr string) string {
	addr = strings.ToLower(addr)
	addr = strings.TrimSuffix(addr, ":443")
	return addr
}
