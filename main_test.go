package main

import (
	"context"
	"errors"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/seanmcadam/PingPal/config"
	"github.com/seanmcadam/PingPal/latency"
)

func TestPickVersion(t *testing.T) {
	cases := []struct {
		name          string
		stamped       string
		moduleVersion string
		fromVCS       bool
		want          string
	}{
		{name: "stamped tag wins", stamped: "v0.1.0", moduleVersion: "v9.9.9", want: "v0.1.0"},
		{name: "dev falls back to installed module version", stamped: "dev", moduleVersion: "v1.2.3", want: "v1.2.3"},
		{name: "empty stamped falls back to installed module version", stamped: "", moduleVersion: "v1.2.3", want: "v1.2.3"},
		{name: "devel module falls back to dev", stamped: "dev", moduleVersion: "(devel)", want: "dev"},
		{name: "empty module falls back to dev", stamped: "dev", moduleVersion: "", want: "dev"},
		{name: "empty stamped and devel module fall back to dev", stamped: "", moduleVersion: "(devel)", want: "dev"},
		{name: "local vcs build falls back to dev", stamped: "dev", moduleVersion: "v0.0.0-20261228175955-daf6a14d80d5+dirty", fromVCS: true, want: "dev"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pickVersion(tc.stamped, tc.moduleVersion, tc.fromVCS); got != tc.want {
				t.Fatalf("pickVersion(%q, %q, %v) = %q, want %q", tc.stamped, tc.moduleVersion, tc.fromVCS, got, tc.want)
			}
		})
	}
}

func TestResolveVersionUsesStampedBuildValue(t *testing.T) {
	orig := version
	t.Cleanup(func() { version = orig })
	version = "v0.1.0"
	if got := resolveVersion(version); got != "v0.1.0" {
		t.Fatalf("resolveVersion = %q, want v0.1.0", got)
	}
}

func TestResolveVersionFallsBackWhenUnstamped(t *testing.T) {
	if got := resolveVersion("dev"); got != "dev" {
		t.Fatalf("resolveVersion(dev) = %q, want dev", got)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	orig := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = orig }()

	fn()

	if err := w.Close(); err != nil {
		t.Fatalf("close stdout pipe: %v", err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read stdout: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("close stdout reader: %v", err)
	}
	return string(out)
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

func TestRunVersionPrintsAndExitsZero(t *testing.T) {
	origArgs := os.Args
	t.Cleanup(func() { os.Args = origArgs })
	os.Args = []string{"pingpal", "-version"}

	var code int
	out := captureStdout(t, func() {
		code = run()
	})
	if code != 0 {
		t.Fatalf("run() = %d, want 0", code)
	}
	want := "PingPal " + resolveVersion(version)
	if !strings.Contains(out, want) {
		t.Fatalf("stdout = %q, want %q", out, want)
	}
}

func stubRunDeps(t *testing.T) {
	t.Helper()
	origParse := parseFlags
	origICMP := icmpAvailable
	origMonitor := monitorLatency
	origScreen := updateScreen
	t.Cleanup(func() {
		parseFlags = origParse
		icmpAvailable = origICMP
		monitorLatency = origMonitor
		updateScreen = origScreen
	})
}

func TestBuiltFromVCS(t *testing.T) {
	if builtFromVCS(&debug.BuildInfo{}) {
		t.Fatal("empty settings reported VCS")
	}
	info := &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "vcs", Value: "git"}}}
	if !builtFromVCS(info) {
		t.Fatal("vcs setting was not detected")
	}
	info = &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "GOARCH", Value: "amd64"}}}
	if builtFromVCS(info) {
		t.Fatal("non-vcs setting reported VCS")
	}
}

func TestRunRejectsInvalidFlags(t *testing.T) {
	origArgs := os.Args
	t.Cleanup(func() { os.Args = origArgs })
	os.Args = []string{"pingpal"}

	var code int
	errOut := captureStderr(t, func() {
		code = run()
	})
	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
	if !strings.Contains(errOut, "Error parsing input flags") {
		t.Fatalf("stderr = %q, want parse error", errOut)
	}
}

func TestRunReportsICMPFailure(t *testing.T) {
	stubRunDeps(t)
	origArgs := os.Args
	t.Cleanup(func() { os.Args = origArgs })
	os.Args = []string{"pingpal", "127.0.0.1"}
	icmpAvailable = func() error { return errors.New("no icmp") }

	var code int
	errOut := captureStderr(t, func() {
		code = run()
	})
	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
	if !strings.Contains(errOut, "Error opening ICMP socket") {
		t.Fatalf("stderr = %q, want ICMP error", errOut)
	}
}

func TestRunReportsScreenFailure(t *testing.T) {
	stubRunDeps(t)
	origArgs := os.Args
	t.Cleanup(func() { os.Args = origArgs })
	os.Args = []string{"pingpal", "-window", "5s", "-l", "1", "127.0.0.1"}
	icmpAvailable = func() error { return nil }
	monitorLatency = func(ctx context.Context, ipAddr string, packets *latency.AddressRecord, sessConfig *config.SessionSettings) {
		<-ctx.Done()
	}
	updateScreen = func(ctx context.Context, cancel context.CancelFunc, session map[string]*latency.AddressRecord, sessConfig *config.SessionSettings) error {
		if session["127.0.0.1"] == nil || session["127.0.0.1"].Samples == nil {
			t.Errorf("session record was not initialized")
		}
		if session["127.0.0.1"].Samples.Cap() != 5 {
			t.Errorf("sample cap = %d, want 5", session["127.0.0.1"].Samples.Cap())
		}
		return errors.New("screen failed")
	}

	var code int
	errOut := captureStderr(t, func() {
		code = run()
	})
	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
	if !strings.Contains(errOut, "screen failed") {
		t.Fatalf("stderr = %q, want screen error", errOut)
	}
}

func TestRunStartsMonitorsAndExitsZero(t *testing.T) {
	stubRunDeps(t)
	origArgs := os.Args
	t.Cleanup(func() { os.Args = origArgs })
	os.Args = []string{"pingpal", "1.1.1.1", "192.168.100.200"}
	icmpAvailable = func() error { return nil }
	started := make(chan string, 2)
	monitorLatency = func(ctx context.Context, ipAddr string, packets *latency.AddressRecord, sessConfig *config.SessionSettings) {
		started <- ipAddr
		<-ctx.Done()
	}
	updateScreen = func(ctx context.Context, cancel context.CancelFunc, session map[string]*latency.AddressRecord, sessConfig *config.SessionSettings) error {
		for i := 0; i < 2; i++ {
			select {
			case <-started:
			case <-ctx.Done():
				t.Errorf("monitor did not start")
			}
		}
		if len(session) != 2 {
			t.Errorf("session hosts = %d, want 2", len(session))
		}
		cancel()
		return nil
	}

	if code := run(); code != 0 {
		t.Fatalf("run() = %d, want 0", code)
	}
}

func TestRunHelpPrintsVersionAndExitsZero(t *testing.T) {
	origArgs := os.Args
	t.Cleanup(func() { os.Args = origArgs })
	os.Args = []string{"pingpal", "-h"}

	var code int
	usage := captureStderr(t, func() {
		code = run()
	})
	if code != 0 {
		t.Fatalf("run() = %d, want 0", code)
	}
	want := resolveVersion(version)
	if !strings.Contains(usage, want) {
		t.Fatalf("usage = %q, want version %q", usage, want)
	}
}
