SHELL := /bin/bash
GO ?= go

.PHONY: build vet test test-integration test-e2e soak clean

build:
	$(GO) build ./...

vet:
	$(GO) vet ./...

# Fast unit tests only — no network. This is what `go test ./...` runs by
# default since integration/e2e/soak files are excluded by build tags.
test:
	$(GO) test ./...

# Exercises the real Redfish scrape path (session auth, System/Chassis
# Power/Thermal decoding) against an in-process httptest fake BMC — no
# external service or Docker required.
test-integration:
	$(GO) test -tags integration ./internal/telefish/... -run Integration -v

# Builds the real cmd/telefish binary and drives it as a subprocess
# end-to-end, reading a generated telefish.yaml and scraping a fake BMC,
# asserting on the line protocol it writes to stdout.
test-e2e:
	$(GO) test -tags e2e ./test/e2e/... -v

# Opt-in sustained-load / heap-growth check (internal/telefish/soak_test.go).
soak:
	SOAK=1 $(GO) test -run TestSoak -v ./internal/telefish/...

clean:
	rm -rf bin
