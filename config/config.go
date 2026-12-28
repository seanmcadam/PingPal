package config

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

func ParseFlagsWithValidation() (*Input, error) {
	settings := &SessionSettings{}
	var aFlag StringSliceFlag

	fs := flag.NewFlagSet(os.Args[0], flag.ContinueOnError)

	fs.Uint64Var(&settings.DisplayRefreshTimeS, "d", 1, "Display refresh rate in seconds (uint64)")
	fs.Uint64Var(&settings.PktDropTimeS, "p", 300, "Time to average latency and packet loss across in seconds (uint64)")
	fs.Uint64Var(&settings.LatencyCheckIntervalS, "l", 5, "Latency check interval seconds (uint64)")
	fs.Uint64Var(&settings.ConnectionTimeoutS, "c", 2, "Connection timeout in seconds (uint64)")
	fs.Var(&aFlag, "a", "IP address to monitor (string, repeatable)")

	if err := fs.Parse(os.Args[1:]); err != nil {
		return nil, err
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

	return &Input{Addresses: addresses, Settings: *settings}, nil
}

func requirePositive(flagName, label string, value uint64) error {
	if value == 0 {
		return fmt.Errorf("%s (%s) must be greater than 0", label, flagName)
	}
	return nil
}

type Input struct {
	Settings  SessionSettings
	Addresses []string
}

type SessionSettings struct {
	DisplayRefreshTimeS   uint64
	PktDropTimeS          uint64
	LatencyCheckIntervalS uint64
	ConnectionTimeoutS    uint64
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
