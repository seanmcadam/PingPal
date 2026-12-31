package display

import (
	"strings"
	"time"

	"github.com/seanmcadam/PingPal/latency"
)

const (
	sparkLevelsUTF8  = "▁▂▃▄▅▆▇█"
	sparkLevelsASCII = "_.-=^#"
	sparkDropUTF8    = '×'
	sparkDropASCII   = 'X'
	colorReset       = "\x1b[0m"
	colorRed         = 31
	colorYellow      = 33
	colorNormal      = 39
)

type sparkStyle struct {
	ascii     bool
	color     bool
	threshold time.Duration
}

type sparkCell struct {
	ch    rune
	color int
}

// renderSparkline draws one column per sample, newest on the right.
// Unfilled slots are spaces. Dropped probes use ×, or X with ascii.
// Successful RTTs map onto ▁▂▃▄▅▆▇█, or _.-=^# with ascii, using scale
// as the high end; a scale of 0 auto-scales to the max successful RTT
// in samples. Color, when enabled, marks drops red, replies above the
// threshold yellow, and replies at or below it in the default terminal
// foreground. Escape sequences are omitted from the returned width.
// The result is clipped to width.
func renderSparkline(samples []latency.Sample, width int, scale time.Duration, style sparkStyle) string {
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

	cells := make([]sparkCell, 0, width)
	for i := 0; i < width-n; i++ {
		cells = append(cells, sparkCell{ch: ' '})
	}
	for _, s := range samples {
		cells = append(cells, sparkCell{ch: sparkChar(s, maxRTT, style.ascii), color: sparkColor(s, style.threshold)})
	}
	return paintSparkline(cells, style.color)
}

func paintSparkline(cells []sparkCell, color bool) string {
	var b strings.Builder
	b.Grow(len(cells) * 2)
	if !color {
		for _, c := range cells {
			b.WriteRune(c.ch)
		}
		return b.String()
	}

	current := 0
	for _, c := range cells {
		if c.ch == ' ' {
			b.WriteByte(' ')
			continue
		}
		if c.color != current {
			b.WriteString(sgr(c.color))
			current = c.color
		}
		b.WriteRune(c.ch)
	}
	return b.String()
}

func sparkColor(s latency.Sample, threshold time.Duration) int {
	if s.Dropped {
		return colorRed
	}
	if s.RTT > threshold {
		return colorYellow
	}
	return colorNormal
}

func sgr(code int) string {
	switch code {
	case colorRed:
		return "\x1b[31m"
	case colorYellow:
		return "\x1b[33m"
	case colorNormal:
		return "\x1b[39m"
	default:
		return colorReset
	}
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

func sparkChar(s latency.Sample, maxRTT time.Duration, ascii bool) rune {
	levels := []rune(sparkLevelsUTF8)
	drop := sparkDropUTF8
	if ascii {
		levels = []rune(sparkLevelsASCII)
		drop = sparkDropASCII
	}
	if s.Dropped {
		return drop
	}
	if maxRTT <= 0 || s.RTT <= 0 {
		return levels[0]
	}
	if s.RTT >= maxRTT {
		return levels[len(levels)-1]
	}
	level := int((int64(s.RTT) * int64(len(levels)-1)) / int64(maxRTT))
	return levels[level]
}
