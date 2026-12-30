package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"sync"
	"syscall"

	"time"

	"github.com/seanmcadam/PingPal/config"
	"github.com/seanmcadam/PingPal/display"
	"github.com/seanmcadam/PingPal/latency"
)

var (
	parseFlags     = config.ParseFlagsWithValidation
	icmpAvailable  = latency.ICMPAvailable
	monitorLatency = latency.MonitorLatency
	updateScreen   = display.UpdateScreen
)

// version is stamped at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	os.Exit(run())
}

func resolveVersion(v string) string {
	moduleVersion := ""
	fromVCS := false
	if info, ok := debug.ReadBuildInfo(); ok {
		moduleVersion = info.Main.Version
		fromVCS = builtFromVCS(info)
	}
	return pickVersion(v, moduleVersion, fromVCS)
}

func builtFromVCS(info *debug.BuildInfo) bool {
	for _, s := range info.Settings {
		if s.Key == "vcs" {
			return true
		}
	}
	return false
}

func pickVersion(stamped, moduleVersion string, fromVCS bool) string {
	if stamped != "" && stamped != "dev" {
		return stamped
	}
	// Local go build stamps a VCS pseudo-version; keep the default "dev".
	// go install module@version records a real module version and no VCS data.
	if !fromVCS && moduleVersion != "" && moduleVersion != "(devel)" {
		return moduleVersion
	}
	return "dev"
}

func run() int {
	ver := resolveVersion(version)
	input, err := parseFlags(ver)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(os.Stderr, "Error parsing input flags: %v\n", err)
		return 1
	}

	if input.ShowVersion {
		fmt.Printf("PingPal %s\n", ver)
		return 0
	}

	if err := icmpAvailable(); err != nil {
		fmt.Fprintf(os.Stderr, "Error opening ICMP socket: %v\n", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	sessAddr := map[string]*latency.AddressRecord{}
	sampleCap := latency.SampleCapacity(input.Settings.ChartWindow, time.Duration(input.Settings.LatencyCheckIntervalS)*time.Second)

	for _, a := range input.Addresses {
		sessAddr[a] = latency.NewAddressRecord(sampleCap)
	}

	var wg sync.WaitGroup
	for k, v := range sessAddr {
		wg.Add(1)
		go func() {
			defer wg.Done()
			monitorLatency(ctx, k, v, &input.Settings)
		}()
	}

	if err := updateScreen(ctx, cancel, sessAddr, &input.Settings); err != nil {
		cancel()
		wg.Wait()
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	cancel()
	wg.Wait()
	return 0
}
