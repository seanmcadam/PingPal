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

	tenths := math.Round(ms * 10)
	if math.IsInf(tenths, 0) {
		// ms*10 overflowed; keep a millisecond unit even if the
		// magnitude can no longer carry a meaningful tenth.
		return strconv.FormatFloat(ms, 'f', 1, 64) + " ms"
	}

	digits := strconv.FormatFloat(tenths, 'f', 0, 64)
	if len(digits) == 1 {
		return "0." + digits + " ms"
	}
	return digits[:len(digits)-1] + "." + digits[len(digits)-1:] + " ms"
}
