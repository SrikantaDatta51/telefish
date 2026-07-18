// Package mockbmc implements just enough of the Redfish API surface that
// internal/telefish's httpclient.go speaks (SessionService/Sessions,
// Systems/{id}, Chassis/{id}/Power, Chassis/{id}/Thermal) to drive
// integration and e2e tests against a real HTTP server, without needing a
// real BMC or a third-party Redfish emulator dependency.
package mockbmc

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
)

// Options configures the fake BMC's identity and behavior. Zero-value
// fields fall back to sensible defaults in NewServer.
type Options struct {
	Manufacturer   string
	Model          string
	SerialNumber   string
	PowerState     string // "On" or "Off"
	ProcessorCount int
	ProcessorModel string

	RequireAuth bool
	Username    string
	Password    string

	PowerWatts     float64
	ThermalCelsius float64
	FanRPM         float64

	// NotFoundResources marks resource paths ("power", "thermal") that
	// should 404, for exercising the "absent resource is not an error"
	// path in collectPower/collectThermal.
	NotFoundResources map[string]bool
}

// Server is a fake Redfish BMC. RequestCount tracks total requests served,
// for tests asserting on session-reuse (one session call, many GETs).
type Server struct {
	*httptest.Server
	opts         Options
	RequestCount int64
	token        string
}

func NewServer(opts Options) *Server {
	if opts.Manufacturer == "" {
		opts.Manufacturer = "Dell Inc."
	}
	if opts.Model == "" {
		opts.Model = "PowerEdge R750"
	}
	if opts.SerialNumber == "" {
		opts.SerialNumber = "SN-MOCK-0001"
	}
	if opts.PowerState == "" {
		opts.PowerState = "On"
	}
	if opts.ProcessorCount == 0 {
		opts.ProcessorCount = 2
	}
	if opts.PowerWatts == 0 {
		opts.PowerWatts = 450
	}
	if opts.ThermalCelsius == 0 {
		opts.ThermalCelsius = 42
	}
	if opts.FanRPM == 0 {
		opts.FanRPM = 8000
	}

	s := &Server{opts: opts, token: "mock-session-token"}
	mux := http.NewServeMux()
	mux.HandleFunc("/redfish/v1/SessionService/Sessions", s.handleSession)
	mux.HandleFunc("/redfish/v1/Systems/", s.handleSystem)
	mux.HandleFunc("/redfish/v1/Chassis/", s.handleChassis)
	s.Server = httptest.NewTLSServer(mux)
	return s
}

func (s *Server) authorized(r *http.Request) bool {
	if !s.opts.RequireAuth {
		return true
	}
	if tok := r.Header.Get("X-Auth-Token"); tok != "" {
		return tok == s.token
	}
	user, pass, ok := r.BasicAuth()
	return ok && user == s.opts.Username && pass == s.opts.Password
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	atomic.AddInt64(&s.RequestCount, 1)
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var creds struct{ UserName, Password string }
	_ = json.NewDecoder(r.Body).Decode(&creds)
	if s.opts.RequireAuth && (creds.UserName != s.opts.Username || creds.Password != s.opts.Password) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.Header().Set("X-Auth-Token", s.token)
	w.WriteHeader(http.StatusCreated)
	w.Write([]byte(`{}`))
}

func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request) {
	atomic.AddInt64(&s.RequestCount, 1)
	if !s.authorized(r) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	resp := map[string]interface{}{
		"PowerState":   s.opts.PowerState,
		"SerialNumber": s.opts.SerialNumber,
		"Manufacturer": s.opts.Manufacturer,
		"Model":        s.opts.Model,
		"ProcessorSummary": map[string]interface{}{
			"Count": s.opts.ProcessorCount,
			"Model": s.opts.ProcessorModel,
		},
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleChassis(w http.ResponseWriter, r *http.Request) {
	atomic.AddInt64(&s.RequestCount, 1)
	if !s.authorized(r) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	switch {
	case hasSuffix(r.URL.Path, "/Power"):
		if s.opts.NotFoundResources["power"] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		resp := map[string]interface{}{
			"PowerControl": []map[string]interface{}{
				{"Name": "PowerControl", "PowerConsumedWatts": s.opts.PowerWatts},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	case hasSuffix(r.URL.Path, "/Thermal"):
		if s.opts.NotFoundResources["thermal"] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		resp := map[string]interface{}{
			"Temperatures": []map[string]interface{}{
				{"Name": "CPU1", "ReadingCelsius": s.opts.ThermalCelsius},
			},
			"Fans": []map[string]interface{}{
				{"Name": "FAN1", "Reading": s.opts.FanRPM},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func hasSuffix(s, suffix string) bool {
	return len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix
}
