package main

import (
	"io"
	"os"
	"strings"
	"testing"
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
