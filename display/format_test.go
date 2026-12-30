package display

import (
	"math"
	"testing"
)

func TestFormatLatency(t *testing.T) {
	tests := []struct {
		name string
		ms   float64
		want string
	}{
		{name: "zero", ms: 0, want: "0.0 ms"},
		{name: "negative zero", ms: math.Copysign(0, -1), want: "0.0 ms"},
		{name: "under 0.05 rounds to 0.0", ms: 0.049, want: "0.0 ms"},
		{name: "just under 0.05", ms: 0.049999, want: "0.0 ms"},
		{name: "exactly 0.05 rounds up", ms: 0.05, want: "0.1 ms"},
		{name: "0.04 stays 0.0", ms: 0.04, want: "0.0 ms"},
		{name: "12.349 rounds down", ms: 12.349, want: "12.3 ms"},
		{name: "12.35 rounds up", ms: 12.35, want: "12.4 ms"},
		{name: "one decimal already", ms: 12.3, want: "12.3 ms"},
		{name: "integer milliseconds", ms: 12, want: "12.0 ms"},
		{name: "half away from zero at 1.25", ms: 1.25, want: "1.3 ms"},
		{name: "half away from zero at 12.25", ms: 12.25, want: "12.3 ms"},
		{name: "one second stays in ms", ms: 1000, want: "1000.0 ms"},
		{name: "above one second stays in ms", ms: 1234.5, want: "1234.5 ms"},
		{name: "large value with rounding", ms: 1234.56, want: "1234.6 ms"},
		{name: "negative clamped to zero", ms: -1, want: "0.0 ms"},
		{name: "small negative clamped to zero", ms: -0.04, want: "0.0 ms"},
		{name: "negative half still clamped", ms: -0.05, want: "0.0 ms"},
		{name: "NaN is n/a", ms: math.NaN(), want: "n/a"},
		{name: "positive Inf is n/a", ms: math.Inf(1), want: "n/a"},
		{name: "negative Inf is n/a", ms: math.Inf(-1), want: "n/a"},
		{name: "smallest positive float rounds to 0.0", ms: math.SmallestNonzeroFloat64, want: "0.0 ms"},
		{name: "max float64 still uses ms", ms: math.MaxFloat64, want: "179769313486231570814527423731704356798070567525844996598917476803157260780028538760589558632766878171540458953514382464234321326889464182768467546703537516986049910576551282076245490090389328944075868508455133942304583236903222948165808559332123348274797826204144723168738177180919299881250404026184124858368.0 ms"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatLatency(tt.ms)
			if got != tt.want {
				t.Fatalf("formatLatency(%v) = %q, want %q", tt.ms, got, tt.want)
			}
		})
	}
}

func TestFormatLatencyNegativeIsClampedNotRejected(t *testing.T) {
	// Negative durations are not physically meaningful RTTs. The helper
	// clamps them to zero rather than rejecting them, so every numeric
	// call site still receives a one-decimal millisecond string.
	if got := formatLatency(-12.34); got != "0.0 ms" {
		t.Fatalf("negative latency = %q, want 0.0 ms (clamped)", got)
	}
}

func TestFormatLatencyMaxFloatOverflowPath(t *testing.T) {
	got := formatLatency(math.MaxFloat64)
	if got == "n/a" {
		t.Fatal("finite MaxFloat64 should not be treated as n/a")
	}
	if len(got) < 4 || got[len(got)-3:] != " ms" {
		t.Fatalf("MaxFloat64 format = %q, want a millisecond unit", got)
	}
}

func TestFormatLoss(t *testing.T) {
	tests := []struct {
		name string
		pct  float64
		want string
	}{
		{name: "zero", pct: 0, want: "0.0%"},
		{name: "negative zero", pct: math.Copysign(0, -1), want: "0.0%"},
		{name: "one hundred", pct: 100, want: "100.0%"},
		{name: "one third", pct: 100.0 / 3.0, want: "33.3%"},
		{name: "two thirds", pct: 200.0 / 3.0, want: "66.7%"},
		{name: "under 0.05 rounds to 0.0", pct: 0.049, want: "0.0%"},
		{name: "just under 0.05", pct: 0.049999, want: "0.0%"},
		{name: "exactly 0.05 rounds up", pct: 0.05, want: "0.1%"},
		{name: "12.349 rounds down", pct: 12.349, want: "12.3%"},
		{name: "12.35 rounds up", pct: 12.35, want: "12.4%"},
		{name: "tiny value", pct: 0.04, want: "0.0%"},
		{name: "negative clamped to zero", pct: -1, want: "0.0%"},
		{name: "small negative clamped to zero", pct: -0.04, want: "0.0%"},
		{name: "above 100 clamped", pct: 100.1, want: "100.0%"},
		{name: "far above 100 clamped", pct: 250, want: "100.0%"},
		{name: "NaN is n/a", pct: math.NaN(), want: "n/a"},
		{name: "positive Inf is n/a", pct: math.Inf(1), want: "n/a"},
		{name: "negative Inf is n/a", pct: math.Inf(-1), want: "n/a"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatLoss(tt.pct)
			if got != tt.want {
				t.Fatalf("formatLoss(%v) = %q, want %q", tt.pct, got, tt.want)
			}
		})
	}
}

func TestFormatLossNegativeAndOverflowAreClamped(t *testing.T) {
	// Loss is a percentage of probes. Values outside 0-100 are clamped
	// rather than rejected so the row still shows a one-decimal percent.
	if got := formatLoss(-12.34); got != "0.0%" {
		t.Fatalf("negative loss = %q, want 0.0%% (clamped)", got)
	}
	if got := formatLoss(133.3); got != "100.0%" {
		t.Fatalf("loss above 100 = %q, want 100.0%% (clamped)", got)
	}
}
