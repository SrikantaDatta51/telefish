// Command telefish is a standalone Redfish/BMC fleet collector, run by
// Telegraf via inputs.execd. It reads its own YAML config, discovers and
// scrapes BMC targets over Redfish, and writes InfluxDB line protocol
// metrics to stdout. All logging goes to stderr - see internal/telefish
// for why that separation is load-bearing, not stylistic.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/SrikantaDatta51/telefish/internal/telefish"
)

func main() {
	configPath := flag.String("config", "telefish.yaml", "path to YAML config file")
	scrapeInterval := flag.Duration("scrape-interval", 10*time.Second, "interval between scrape passes")
	flag.Parse()

	if err := run(*configPath, *scrapeInterval); err != nil {
		fmt.Fprintf(os.Stderr, "telefish: %v\n", err)
		os.Exit(1)
	}
}

func run(configPath string, scrapeInterval time.Duration) error {
	cfg, err := telefish.LoadConfig(configPath)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	log := telefish.NewStderrLogger("telefish", cfg.LogLevel)
	emit := telefish.NewLineProtocolEmitter(os.Stdout)

	collector, err := telefish.NewCollector(cfg, emit, log)
	if err != nil {
		return fmt.Errorf("building collector: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := collector.Run(ctx, scrapeInterval, emit); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("collector exited: %w", err)
	}
	return nil
}
