package config

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

func ParseFlagsWithValidation(version string) (*Input, error) {
	settings := &SessionSettings{}
	var aFlag StringSliceFlag
	var showVersion bool

	fs := flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	fs.Usage = func() {
		out := fs.Output()
		fmt.Fprintf(out, "PingPal %s\n", version)
		fmt.Fprintf(out, "Usage of %s:\n", fs.Name())
		fs.PrintDefaults()
	}

	fs.Uint64Var(&settings.DisplayRefreshTimeS, "d", 1, "Display refresh rate in seconds (uint64)")
	fs.Uint64Var(&settings.PktDropTimeS, "p", 300, "Time to average latency and packet loss across in seconds (uint64)")
	fs.Uint64Var(&settings.LatencyCheckIntervalS, "l", 5, "Latency check interval seconds (uint64)")
	fs.Uint64Var(&settings.ConnectionTimeoutS, "c", 2, "Connection timeout in seconds (uint64)")
	fs.DurationVar(&settings.ChartWindow, "window", 2*time.Minute, "Latency chart window (duration)")
	fs.DurationVar(&settings.Threshold, "threshold", 100*time.Millisecond, "Latency color threshold (duration)")
	fs.BoolVar(&settings.ChartASCII, "ascii", false, "Use ASCII sparkline characters")
	fs.Var(&aFlag, "a", "IP address to monitor (string, repeatable)")
	fs.BoolVar(&showVersion, "version", false, "Print version and exit")

	if err := fs.Parse(os.Args[1:]); err != nil {
		return nil, err
	}

	if showVersion {
		return &Input{ShowVersion: true}, nil
	}

	addresses := append([]string{}, aFlag...)
	addresses = append(addresses, fs.Args()...)
	if len(addresses) == 0 {
		return nil, fmt.Errorf("no targets specified; provide hosts as arguments or with -a")
	}

	if err := requirePositive("-d", "display refresh interval", settings.DisplayRefreshTimeS); err != nil {
		return nil, err
	}
	if err := requirePositive("-l", "probe interval", settings.LatencyCheckIntervalS); err != nil {
		return nil, err
	}
	if err := requirePositive("-c", "connection timeout", settings.ConnectionTimeoutS); err != nil {
		return nil, err
	}
	if err := requirePositive("-p", "averaging window", settings.PktDropTimeS); err != nil {
		return nil, err
	}
	if err := requirePositiveWindow(settings.ChartWindow, settings.LatencyCheckIntervalS); err != nil {
		return nil, err
	}
	if err := requirePositiveDuration("-threshold", "latency color threshold", settings.Threshold); err != nil {
		return nil, err
	}

	return &Input{Addresses: addresses, Settings: *settings}, nil
}

func requirePositiveWindow(window time.Duration, intervalS uint64) error {
	if window <= 0 {
		return fmt.Errorf("chart window (-window) must be greater than 0")
	}
	interval := time.Duration(intervalS) * time.Second
	if window < interval {
		return fmt.Errorf("chart window (-window) must be at least the probe interval (-l)")
	}
	return nil
}

func requirePositive(flagName, label string, value uint64) error {
	if value == 0 {
		return fmt.Errorf("%s (%s) must be greater than 0", label, flagName)
	}
	return nil
}

func requirePositiveDuration(flagName, label string, value time.Duration) error {
	if value <= 0 {
		return fmt.Errorf("%s (%s) must be greater than 0", label, flagName)
	}
	return nil
}

type Input struct {
	Settings    SessionSettings
	Addresses   []string
	ShowVersion bool
}

type SessionSettings struct {
	DisplayRefreshTimeS   uint64
	PktDropTimeS          uint64
	LatencyCheckIntervalS uint64
	ConnectionTimeoutS    uint64
	ChartWindow           time.Duration
	Threshold             time.Duration
	ChartASCII            bool
}

type StringSliceFlag []string

func (s *StringSliceFlag) String() string {
	return strings.Join(*s, ", ")
}

// This is called each time the flag appears on the command line
func (s *StringSliceFlag) Set(value string) error {
	*s = append(*s, value)
	return nil
}
