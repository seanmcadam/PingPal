package display

import (
	"strings"
	"time"

	"github.com/seanmcadam/PingPal/latency"
)

const sparkLevels = "_.-=^#"

// renderSparkline draws one ASCII column per sample, newest on the right.
// Unfilled slots are spaces. Dropped probes are X. Successful RTTs map
// onto _.-=^# using scale as the high end; a scale of 0 auto-scales to
// the max successful RTT in samples. The result is clipped to width.
func renderSparkline(samples []latency.Sample, width int, scale time.Duration) string {
	if width <= 0 {
		return ""
	}

	n := len(samples)
	if n > width {
		samples = samples[n-width:]
		n = width
	}

	maxRTT := scale
	if maxRTT <= 0 {
		maxRTT = maxSuccessfulRTT(samples)
	}

	var b strings.Builder
	b.Grow(width)
	for i := 0; i < width-n; i++ {
		b.WriteByte(' ')
	}
	for _, s := range samples {
		b.WriteByte(sparkChar(s, maxRTT))
	}
	return b.String()
}

func maxSuccessfulRTT(samples []latency.Sample) time.Duration {
	var maxRTT time.Duration
	for _, s := range samples {
		if s.Dropped {
			continue
		}
		if s.RTT > maxRTT {
			maxRTT = s.RTT
		}
	}
	return maxRTT
}

func sparkChar(s latency.Sample, maxRTT time.Duration) byte {
	if s.Dropped {
		return 'X'
	}
	if maxRTT <= 0 || s.RTT <= 0 {
		return sparkLevels[0]
	}
	if s.RTT >= maxRTT {
		return sparkLevels[len(sparkLevels)-1]
	}
	level := int((int64(s.RTT) * int64(len(sparkLevels)-1)) / int64(maxRTT))
	return sparkLevels[level]
}
