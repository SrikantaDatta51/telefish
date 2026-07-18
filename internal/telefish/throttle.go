package telefish

import (
	"context"
	"time"

	"golang.org/x/time/rate"
)

// Throttle is a GLOBAL cap on outbound Redfish traffic, shared across every
// target. Real deployments run BMCs on a shared, low-bandwidth
// out-of-band management LAN (e.g. 1 Gbps shared across ~60 nodes plus
// other OOB traffic), so per-target rate limiting isn't enough - the fleet
// as a whole must stay under a conservative ceiling.
type Throttle struct {
	requests *rate.Limiter
	bytes    *rate.Limiter
}

func NewThrottle(requestsPerSecond, bandwidthMbps float64) *Throttle {
	if requestsPerSecond <= 0 {
		requestsPerSecond = 100
	}
	if bandwidthMbps <= 0 {
		bandwidthMbps = 50
	}
	bytesPerSecond := bandwidthMbps * 1e6 / 8

	return &Throttle{
		requests: rate.NewLimiter(rate.Limit(requestsPerSecond), maxInt(1, int(requestsPerSecond))),
		bytes:    rate.NewLimiter(rate.Limit(bytesPerSecond), maxInt(1, int(bytesPerSecond))),
	}
}

func (t *Throttle) AcquireRequest(ctx context.Context) error {
	return t.requests.Wait(ctx)
}

// AccountBytes is accounting-only: it never blocks the caller, it just
// draws down the byte-rate token bucket so subsequent AcquireRequest calls
// reflect actual bandwidth consumption.
func (t *Throttle) AccountBytes(n int) {
	burst := t.bytes.Burst()
	if n > burst {
		n = burst
	}
	t.bytes.ReserveN(time.Now(), n)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
