package display

import (
	"math"
	"strconv"
)

// formatLatency renders a round-trip time stored as milliseconds.
// The result always uses milliseconds with exactly one decimal place,
// for example "12.3 ms". Values are rounded to the nearest tenth
// (half away from zero), not truncated.
//
// Negative values are clamped to 0 and shown as "0.0 ms". NaN and
// ±Inf are not valid latencies and are shown as "n/a".
func formatLatency(ms float64) string {
	if math.IsNaN(ms) || math.IsInf(ms, 0) {
		return "n/a"
	}
	if ms <= 0 {
		// Also maps -0 to +0 so FormatFloat cannot emit "-0".
		ms = 0
	}
	return formatTenths(ms) + " ms"
}

// formatLoss renders a packet-loss percentage with exactly one decimal
// place, for example "33.3%". Rounding matches formatLatency: nearest
// tenth, half away from zero.
//
// Negative values are clamped to 0.0%. Values above 100 are clamped to
// 100.0%. NaN and ±Inf are shown as "n/a".
func formatLoss(pct float64) string {
	if math.IsNaN(pct) || math.IsInf(pct, 0) {
		return "n/a"
	}
	if pct <= 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return formatTenths(pct) + "%"
}

// formatTenths renders a finite, non-negative value with exactly one
// decimal place after rounding to the nearest tenth.
func formatTenths(v float64) string {
	tenths := math.Round(v * 10)
	if math.IsInf(tenths, 0) {
		// v*10 overflowed; keep one decimal even if the magnitude
		// can no longer carry a meaningful tenth.
		return strconv.FormatFloat(v, 'f', 1, 64)
	}

	digits := strconv.FormatFloat(tenths, 'f', 0, 64)
	if len(digits) == 1 {
		return "0." + digits
	}
	return digits[:len(digits)-1] + "." + digits[len(digits)-1:]
}
