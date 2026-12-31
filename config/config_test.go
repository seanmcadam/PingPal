package config

import (
	"errors"
	"flag"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func parseArgs(t *testing.T, args ...string) (*Input, error) {
	t.Helper()
	return parseArgsVersion(t, "dev", args...)
}

func parseArgsVersion(t *testing.T, version string, args ...string) (*Input, error) {
	t.Helper()
	orig := os.Args
	t.Cleanup(func() { os.Args = orig })
	os.Args = append([]string{"pingpal"}, args...)
	return ParseFlagsWithValidation(version)
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	orig := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = orig }()

	fn()

	if err := w.Close(); err != nil {
		t.Fatalf("close stderr pipe: %v", err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read stderr: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("close stderr reader: %v", err)
	}
	return string(out)
}

func TestDefaultConnectionTimeoutIsTwoSeconds(t *testing.T) {
	input, err := parseArgs(t, "127.0.0.1")
	if err != nil {
		t.Fatalf("ParseFlagsWithValidation: %v", err)
	}
	if input.Settings.ConnectionTimeoutS != 2 {
		t.Fatalf("ConnectionTimeoutS = %d, want 2", input.Settings.ConnectionTimeoutS)
	}
}

func TestParseFlagsAcceptsDashA(t *testing.T) {
	input, err := parseArgs(t, "-a", "1.1.1.1", "-a", "8.8.8.8")
	if err != nil {
		t.Fatalf("ParseFlagsWithValidation: %v", err)
	}
	want := []string{"1.1.1.1", "8.8.8.8"}
	if !slices.Equal(input.Addresses, want) {
		t.Fatalf("Addresses = %v, want %v", input.Addresses, want)
	}
}

func TestParseFlagsAcceptsPositionalArgs(t *testing.T) {
	input, err := parseArgs(t, "1.2.3.4", "2.3.4.5")
	if err != nil {
		t.Fatalf("ParseFlagsWithValidation: %v", err)
	}
	want := []string{"1.2.3.4", "2.3.4.5"}
	if !slices.Equal(input.Addresses, want) {
		t.Fatalf("Addresses = %v, want %v", input.Addresses, want)
	}
}

func TestParseFlagsCombinesDashAAndPositionalArgs(t *testing.T) {
	input, err := parseArgs(t, "-a", "1.1.1.1", "-a", "9.9.9.9", "8.8.8.8")
	if err != nil {
		t.Fatalf("ParseFlagsWithValidation: %v", err)
	}
	want := []string{"1.1.1.1", "9.9.9.9", "8.8.8.8"}
	if !slices.Equal(input.Addresses, want) {
		t.Fatalf("Addresses = %v, want %v", input.Addresses, want)
	}
}

func TestParseFlagsRejectsEmptyTargetList(t *testing.T) {
	_, err := parseArgs(t)
	if err == nil {
		t.Fatal("expected error for empty target list")
	}
	if !strings.Contains(err.Error(), "no targets specified") {
		t.Fatalf("error = %q, want empty-target message", err)
	}
}

func TestParseFlagsHelpReturnsErrHelp(t *testing.T) {
	var err error
	usage := captureStderr(t, func() {
		_, err = parseArgsVersion(t, "v0.1.0", "-h")
	})
	if !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("error = %v, want flag.ErrHelp", err)
	}
	if !strings.Contains(usage, "v0.1.0") {
		t.Fatalf("usage = %q, want version v0.1.0", usage)
	}
	if !strings.Contains(usage, "PingPal v0.1.0") {
		t.Fatalf("usage = %q, want PingPal v0.1.0", usage)
	}

	usage = captureStderr(t, func() {
		_, err = parseArgsVersion(t, "v0.1.0", "--help")
	})
	if !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("--help error = %v, want flag.ErrHelp", err)
	}
	if !strings.Contains(usage, "v0.1.0") {
		t.Fatalf("--help usage = %q, want version v0.1.0", usage)
	}
}

func TestParseFlagsVersionSucceedsWithNoTargets(t *testing.T) {
	input, err := parseArgs(t, "-version")
	if err != nil {
		t.Fatalf("ParseFlagsWithValidation: %v", err)
	}
	if !input.ShowVersion {
		t.Fatal("ShowVersion = false, want true")
	}
	if len(input.Addresses) != 0 {
		t.Fatalf("Addresses = %v, want none", input.Addresses)
	}
}

func TestDefaultChartWindowIsTwoMinutes(t *testing.T) {
	input, err := parseArgs(t, "127.0.0.1")
	if err != nil {
		t.Fatalf("ParseFlagsWithValidation: %v", err)
	}
	if input.Settings.ChartWindow != 2*time.Minute {
		t.Fatalf("ChartWindow = %s, want 2m", input.Settings.ChartWindow)
	}
}

func TestParseFlagsAcceptsChartWindow(t *testing.T) {
	input, err := parseArgs(t, "-window", "30s", "-l", "5", "127.0.0.1")
	if err != nil {
		t.Fatalf("ParseFlagsWithValidation: %v", err)
	}
	if input.Settings.ChartWindow != 30*time.Second {
		t.Fatalf("ChartWindow = %s, want 30s", input.Settings.ChartWindow)
	}
}

func TestParseFlagsAcceptsChartWindowEqualToInterval(t *testing.T) {
	input, err := parseArgs(t, "-window", "5s", "-l", "5", "127.0.0.1")
	if err != nil {
		t.Fatalf("ParseFlagsWithValidation: %v", err)
	}
	if input.Settings.ChartWindow != 5*time.Second {
		t.Fatalf("ChartWindow = %s, want 5s", input.Settings.ChartWindow)
	}
}

func TestParseFlagsRejectsInvalidChartWindow(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{name: "zero", args: []string{"-window", "0", "127.0.0.1"}, want: "greater than 0"},
		{name: "negative", args: []string{"-window", "-1s", "127.0.0.1"}, want: "greater than 0"},
		{name: "shorter than interval", args: []string{"-window", "1s", "-l", "5", "127.0.0.1"}, want: "probe interval"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseArgs(t, tc.args...)
			if err == nil {
				t.Fatalf("expected error for %v", tc.args)
			}
			if !strings.Contains(err.Error(), "-window") {
				t.Fatalf("error = %q, want mention of -window", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want %q", err, tc.want)
			}
		})
	}
}

func TestDefaultThresholdAndASCII(t *testing.T) {
	input, err := parseArgs(t, "127.0.0.1")
	if err != nil {
		t.Fatalf("ParseFlagsWithValidation: %v", err)
	}
	if input.Settings.Threshold != 100*time.Millisecond {
		t.Fatalf("Threshold = %s, want 100ms", input.Settings.Threshold)
	}
	if input.Settings.ChartASCII {
		t.Fatal("ChartASCII defaulted to true")
	}
}

func TestParseFlagsAcceptsThresholdAndASCII(t *testing.T) {
	input, err := parseArgs(t, "-threshold", "50ms", "-ascii", "127.0.0.1")
	if err != nil {
		t.Fatalf("ParseFlagsWithValidation: %v", err)
	}
	if input.Settings.Threshold != 50*time.Millisecond {
		t.Fatalf("Threshold = %s, want 50ms", input.Settings.Threshold)
	}
	if !input.Settings.ChartASCII {
		t.Fatal("ChartASCII = false, want true")
	}
}

func TestParseFlagsRejectsInvalidThreshold(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{name: "zero", args: []string{"-threshold", "0", "127.0.0.1"}},
		{name: "negative", args: []string{"-threshold", "-1ms", "127.0.0.1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseArgs(t, tc.args...)
			if err == nil {
				t.Fatalf("expected error for %v", tc.args)
			}
			if !strings.Contains(err.Error(), "-threshold") {
				t.Fatalf("error = %q, want mention of -threshold", err)
			}
			if !strings.Contains(err.Error(), "greater than 0") {
				t.Fatalf("error = %q, want greater than 0", err)
			}
		})
	}
}

func TestParseFlagsRejectsZeroIntervals(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{name: "display refresh", args: []string{"-d", "0", "127.0.0.1"}, want: "-d"},
		{name: "probe interval", args: []string{"-l", "0", "127.0.0.1"}, want: "-l"},
		{name: "connection timeout", args: []string{"-c", "0", "127.0.0.1"}, want: "-c"},
		{name: "averaging window", args: []string{"-p", "0", "127.0.0.1"}, want: "-p"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseArgs(t, tc.args...)
			if err == nil {
				t.Fatalf("expected error for %v", tc.args)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want mention of %s", err, tc.want)
			}
			if !strings.Contains(err.Error(), "greater than 0") {
				t.Fatalf("error = %q, want zero-value rejection", err)
			}
		})
	}
}
