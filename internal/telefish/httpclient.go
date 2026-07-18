package telefish

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

type session struct {
	token     string
	createdAt time.Time
}

// ClientPool owns the shared *http.Client (tuned for keep-alive reuse
// across many small BMC hosts), the global Throttle, and per-target Redfish
// session tokens so a session is established once and reused across scrapes
// rather than re-authenticating with Basic auth on every call.
type ClientPool struct {
	mu       sync.Mutex
	sessions map[string]session

	httpClient *http.Client
	throttle   *Throttle
	log        Logger
	creds      map[string]CredentialProfile
	useSession bool
	timeout    time.Duration
}

func NewClientPool(cfg *Config, throttle *Throttle, log Logger) *ClientPool {
	transport := &http.Transport{
		MaxIdleConns:        cfg.MaxConcurrentScrapes * 2,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     90 * time.Second,
		ForceAttemptHTTP2:   true,
		DisableCompression:  !cfg.HTTPGzip,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: cfg.InsecureSkipVerify,
		},
	}
	return &ClientPool{
		sessions:   map[string]session{},
		httpClient: &http.Client{Transport: transport},
		throttle:   throttle,
		log:        log,
		creds:      cfg.Credentials,
		useSession: cfg.UseRedfishSession,
		timeout:    cfg.PerTargetTimeout.Duration(),
	}
}

// Client is a ClientPool bound to one target, giving call sites a
// convenient scoped handle without threading *Target through every call.
type Client struct {
	pool   *ClientPool
	target *Target
}

func (p *ClientPool) For(t *Target) *Client {
	return &Client{pool: p, target: t}
}

func (p *ClientPool) credentialFor(profile string) (CredentialProfile, bool) {
	c, ok := p.creds[profile]
	return c, ok
}

type authError struct {
	status int
}

func (e *authError) Error() string {
	return fmt.Sprintf("authentication failed (HTTP %d)", e.status)
}

func isAuthError(err error) bool {
	var ae *authError
	return errors.As(err, &ae)
}

func (p *ClientPool) invalidateSession(targetID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.sessions, targetID)
}

// authHeader returns a closure that applies the right auth to a request:
// a cached/refreshed X-Auth-Token if session auth is enabled, else Basic.
func (c *Client) authHeader(ctx context.Context) (func(*http.Request), error) {
	cred, ok := c.pool.credentialFor(c.target.CredentialProfile)
	if !ok {
		return nil, fmt.Errorf("no credential profile %q for target %s", c.target.CredentialProfile, c.target.TargetID)
	}

	if c.pool.useSession {
		token, err := c.pool.ensureSession(ctx, c.target, cred)
		if err != nil {
			return nil, err
		}
		return func(req *http.Request) { req.Header.Set("X-Auth-Token", token) }, nil
	}

	return func(req *http.Request) { req.SetBasicAuth(cred.Username, cred.Password) }, nil
}

func (p *ClientPool) ensureSession(ctx context.Context, t *Target, cred CredentialProfile) (string, error) {
	p.mu.Lock()
	if s, ok := p.sessions[t.TargetID]; ok {
		p.mu.Unlock()
		return s.token, nil
	}
	p.mu.Unlock()

	if err := p.throttle.AcquireRequest(ctx); err != nil {
		return "", err
	}

	body, _ := json.Marshal(map[string]string{"UserName": cred.Username, "Password": cred.Password})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.Address+"/redfish/v1/SessionService/Sessions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", &authError{status: resp.StatusCode}
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("session create failed: HTTP %d", resp.StatusCode)
	}

	token := resp.Header.Get("X-Auth-Token")
	if token == "" {
		return "", fmt.Errorf("session create response missing X-Auth-Token header")
	}

	p.mu.Lock()
	p.sessions[t.TargetID] = session{token: token, createdAt: time.Now()}
	p.mu.Unlock()

	return token, nil
}

// do executes a throttled, authenticated GET-shaped request against the
// target and returns the raw response body plus its byte length (for
// bandwidth accounting) alongside the decoded status.
func (c *Client) do(ctx context.Context, method, path string) (*http.Response, error) {
	if err := c.pool.throttle.AcquireRequest(ctx); err != nil {
		return nil, err
	}

	applyAuth, err := c.authHeader(ctx)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, method, c.target.Address+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	applyAuth(req)

	resp, err := c.pool.httpClient.Do(req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		resp.Body.Close()
		c.pool.invalidateSession(c.target.TargetID)
		return nil, &authError{status: resp.StatusCode}
	}

	return resp, nil
}

func (c *Client) systemPath() string {
	id := c.target.ComputerSystemID
	if id == "" {
		id = "1"
	}
	return "/redfish/v1/Systems/" + id
}

func (c *Client) chassisID() string {
	id := c.target.ComputerSystemID
	if id == "" {
		id = "1"
	}
	return id
}

type redfishSystem struct {
	PowerState       string `json:"PowerState"`
	SerialNumber     string `json:"SerialNumber"`
	Manufacturer     string `json:"Manufacturer"`
	Model            string `json:"Model"`
	ProcessorSummary struct {
		Count int    `json:"Count"`
		Model string `json:"Model"`
	} `json:"ProcessorSummary"`
}

type redfishPower struct {
	PowerControl []struct {
		Name               string  `json:"Name"`
		PowerConsumedWatts float64 `json:"PowerConsumedWatts"`
	} `json:"PowerControl"`
}

type redfishThermal struct {
	Temperatures []struct {
		Name           string  `json:"Name"`
		ReadingCelsius float64 `json:"ReadingCelsius"`
	} `json:"Temperatures"`
	Fans []struct {
		Name    string  `json:"Name"`
		Reading float64 `json:"Reading"`
	} `json:"Fans"`
}

func (c *Client) PowerState(ctx context.Context) (PowerState, error) {
	resp, err := c.do(ctx, http.MethodGet, c.systemPath())
	if err != nil {
		return PowerUnknown, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return PowerUnknown, err
	}
	c.pool.throttle.AccountBytes(len(body))

	if resp.StatusCode != http.StatusOK {
		return PowerUnknown, fmt.Errorf("GET %s: HTTP %d", c.systemPath(), resp.StatusCode)
	}

	var sys redfishSystem
	if err := json.Unmarshal(body, &sys); err != nil {
		return PowerUnknown, fmt.Errorf("decoding system response: %w", err)
	}

	switch sys.PowerState {
	case "On":
		return PowerOn, nil
	case "Off":
		return PowerOff, nil
	default:
		return PowerUnknown, nil
	}
}

func (c *Client) FetchInventory(ctx context.Context) (*TargetInventory, error) {
	resp, err := c.do(ctx, http.MethodGet, c.systemPath())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	c.pool.throttle.AccountBytes(len(body))

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", c.systemPath(), resp.StatusCode)
	}

	var sys redfishSystem
	if err := json.Unmarshal(body, &sys); err != nil {
		return nil, fmt.Errorf("decoding system response: %w", err)
	}

	return &TargetInventory{
		Manufacturer:          sys.Manufacturer,
		Model:                 sys.Model,
		SerialNumber:          sys.SerialNumber,
		ProcessorCount:        sys.ProcessorSummary.Count,
		ProcessorArchitecture: sys.ProcessorSummary.Model,
		FetchedAt:             time.Now(),
	}, nil
}

// CollectMetric fetches the resource-filter-gated Power and Thermal
// sub-resources and emits one metric per data point, returning how many
// resources were fetched and how many bytes were read (for the caller's
// scrape_stats metric).
func (c *Client) CollectMetric(ctx context.Context, emit Emitter, filters *Filters, now time.Time) (int, int64, error) {
	var resources int
	var totalBytes int64

	if filters.KeepResource("power") {
		n, b, err := c.collectPower(ctx, emit, now)
		if err != nil {
			return resources, totalBytes, err
		}
		resources += n
		totalBytes += b
	}

	if filters.KeepResource("thermal") {
		n, b, err := c.collectThermal(ctx, emit, now)
		if err != nil {
			return resources, totalBytes, err
		}
		resources += n
		totalBytes += b
	}

	return resources, totalBytes, nil
}

func (c *Client) collectPower(ctx context.Context, emit Emitter, now time.Time) (int, int64, error) {
	resp, err := c.do(ctx, http.MethodGet, "/redfish/v1/Chassis/"+c.chassisID()+"/Power")
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		io.Copy(io.Discard, resp.Body)
		return 0, 0, nil
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, 0, err
	}
	c.pool.throttle.AccountBytes(len(body))

	if resp.StatusCode != http.StatusOK {
		return 0, int64(len(body)), fmt.Errorf("GET Power: HTTP %d", resp.StatusCode)
	}

	var power redfishPower
	if err := json.Unmarshal(body, &power); err != nil {
		return 0, int64(len(body)), fmt.Errorf("decoding power response: %w", err)
	}

	tags := map[string]string{"target_id": c.target.TargetID, "address": c.target.Address}
	for _, pc := range power.PowerControl {
		t := map[string]string{"target_id": tags["target_id"], "address": tags["address"], "name": pc.Name}
		emit.Emit("redfish_power", t, map[string]interface{}{"consumed_watts": pc.PowerConsumedWatts}, now)
	}

	return len(power.PowerControl), int64(len(body)), nil
}

func (c *Client) collectThermal(ctx context.Context, emit Emitter, now time.Time) (int, int64, error) {
	resp, err := c.do(ctx, http.MethodGet, "/redfish/v1/Chassis/"+c.chassisID()+"/Thermal")
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		io.Copy(io.Discard, resp.Body)
		return 0, 0, nil
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, 0, err
	}
	c.pool.throttle.AccountBytes(len(body))

	if resp.StatusCode != http.StatusOK {
		return 0, int64(len(body)), fmt.Errorf("GET Thermal: HTTP %d", resp.StatusCode)
	}

	var thermal redfishThermal
	if err := json.Unmarshal(body, &thermal); err != nil {
		return 0, int64(len(body)), fmt.Errorf("decoding thermal response: %w", err)
	}

	targetID := c.target.TargetID
	address := c.target.Address
	count := 0
	for _, t := range thermal.Temperatures {
		tags := map[string]string{"target_id": targetID, "address": address, "name": t.Name}
		emit.Emit("redfish_thermal", tags, map[string]interface{}{"reading_celsius": t.ReadingCelsius}, now)
		count++
	}
	for _, f := range thermal.Fans {
		tags := map[string]string{"target_id": targetID, "address": address, "name": f.Name}
		emit.Emit("redfish_fan", tags, map[string]interface{}{"reading_rpm": f.Reading}, now)
		count++
	}

	return count, int64(len(body)), nil
}
