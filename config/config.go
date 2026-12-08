package config

import (
	"flag"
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
	fs.Uint64Var(&settings.ConnectionTimeoutS, "c", 120, "Connection timeout in seconds (uint64)")
	fs.Var(&aFlag, "a", "IP address to monitor (string, repeatable)")

	if err := fs.Parse(os.Args[1:]); err != nil {
		return nil, err
	}

	input := Input{Addresses: []string(aFlag), Settings: *settings}

	return &input, nil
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
