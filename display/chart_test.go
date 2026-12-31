package display

import (
	"strings"
	"testing"
	"time"

	"github.com/seanmcadam/PingPal/latency"
)

func sampleRTT(ms int) latency.Sample {
	return latency.Sample{RTT: time.Duration(ms) * time.Millisecond}
}

func sampleRTTTenths(tenths int) latency.Sample {
	return latency.Sample{RTT: time.Duration(tenths) * 100 * time.Microsecond}
}

func droppedSample() latency.Sample {
	return latency.Sample{Dropped: true}
}

func asciiStyle() sparkStyle {
	return sparkStyle{ascii: true, threshold: 100 * time.Millisecond}
}

func utf8Style() sparkStyle {
	return sparkStyle{threshold: 100 * time.Millisecond}
}

func TestRenderSparklineASCIIGolden(t *testing.T) {
	ramp := []latency.Sample{
		sampleRTT(10), sampleRTT(20), sampleRTT(30),
		sampleRTT(40), sampleRTT(50), sampleRTT(60),
	}

	ring := latency.NewSampleRing(4)
	for i := 1; i <= 6; i++ {
		ring.Push(sampleRTT(i * 10))
	}

	tests := []struct {
		name    string
		samples []latency.Sample
		width   int
		scale   time.Duration
		want    string
	}{
		{name: "empty buffer", samples: nil, width: 8, want: "        "},
		{name: "single sample", samples: []latency.Sample{sampleRTT(12)}, width: 5, want: "    #"},
		{name: "all drops", samples: []latency.Sample{droppedSample(), droppedSample(), droppedSample()}, width: 3, want: "XXX"},
		{name: "all equal", samples: []latency.Sample{sampleRTT(15), sampleRTT(15), sampleRTT(15)}, width: 3, want: "###"},
		{name: "large outliers", samples: []latency.Sample{sampleRTT(1), sampleRTT(2), sampleRTT(100)}, width: 3, want: "__#"},
		{name: "mixed drops", samples: []latency.Sample{sampleRTT(10), droppedSample(), sampleRTT(60), droppedSample()}, width: 4, want: "_X#X"},
		{name: "ramp uses all levels", samples: ramp, width: 6, want: "_.-=^#"},
		{name: "wrap-around after more than capacity samples", samples: ring.Snapshot(), width: 4, want: "-=^#"},
		{name: "width 0", samples: ramp, width: 0, want: ""},
		{name: "width 1", samples: ramp, width: 1, want: "#"},
		{name: "width smaller than sample count", samples: ramp, width: 3, want: "=^#"},
		{name: "zero max successful rtt", samples: []latency.Sample{{RTT: 0}, {RTT: 0}}, width: 2, want: "__"},
		{name: "explicit scale", samples: []latency.Sample{sampleRTT(10), sampleRTT(20)}, width: 2, scale: 40 * time.Millisecond, want: ".-"},
		{name: "negative width", samples: ramp, width: -1, want: ""},
		{name: "fewer samples than columns pad left", samples: []latency.Sample{sampleRTT(10), sampleRTT(60)}, width: 6, want: "    _#"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := renderSparkline(tt.samples, tt.width, tt.scale, asciiStyle())
			if got != tt.want {
				t.Fatalf("renderSparkline = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRenderSparklineUTF8Golden(t *testing.T) {
	ramp := []latency.Sample{
		sampleRTT(1), sampleRTT(2), sampleRTT(3), sampleRTT(4),
		sampleRTT(5), sampleRTT(6), sampleRTT(7), sampleRTT(8),
	}

	tests := []struct {
		name    string
		samples []latency.Sample
		width   int
		want    string
	}{
		{name: "empty buffer", samples: nil, width: 4, want: "    "},
		{name: "single sample", samples: []latency.Sample{sampleRTT(12)}, width: 5, want: "    █"},
		{name: "all drops", samples: []latency.Sample{droppedSample(), droppedSample()}, width: 2, want: "××"},
		{name: "ramp uses all eight levels", samples: ramp, width: 8, want: "▁▂▃▄▅▆▇█"},
		{name: "mixed drops", samples: []latency.Sample{sampleRTT(1), droppedSample(), sampleRTT(8)}, width: 3, want: "▁×█"},
		{name: "fewer samples pad left", samples: []latency.Sample{sampleRTT(8)}, width: 4, want: "   █"},
		{name: "width smaller than sample count", samples: ramp, width: 3, want: "▆▇█"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := renderSparkline(tt.samples, tt.width, 0, utf8Style())
			if got != tt.want {
				t.Fatalf("renderSparkline = %q, want %q", got, tt.want)
			}
			if visibleWidth(got) != tt.width && tt.width > 0 {
				t.Fatalf("visible width = %d, want %d", visibleWidth(got), tt.width)
			}
		})
	}
}

func TestRenderSparklineColorRunsAndThreshold(t *testing.T) {
	samples := []latency.Sample{
		sampleRTTTenths(1000), // 100.0 ms, default foreground
		sampleRTTTenths(1001), // 100.1 ms, yellow
		droppedSample(),
		droppedSample(),
		sampleRTTTenths(500),
	}
	style := sparkStyle{color: true, threshold: 100 * time.Millisecond}
	got := renderSparkline(samples, 5, 0, style)
	want := "\x1b[39m▇\x1b[33m█\x1b[31m××\x1b[39m▄"
	if got != want {
		t.Fatalf("colored sparkline = %q, want %q", got, want)
	}
	if visibleWidth(got) != 5 {
		t.Fatalf("visible width = %d, want 5 in %q", visibleWidth(got), got)
	}
	if strings.Contains(got, "\x1b[0m") {
		t.Fatal("sparkline helper should leave the row-level reset to the caller")
	}

	custom := renderSparkline([]latency.Sample{sampleRTT(60)}, 1, 0, sparkStyle{color: true, threshold: 50 * time.Millisecond})
	if custom != "\x1b[33m█" {
		t.Fatalf("custom threshold sparkline = %q, want yellow", custom)
	}
	plain := renderSparkline(samples, 5, 0, utf8Style())
	if strings.Contains(plain, "\x1b[") {
		t.Fatalf("color off still emitted escapes: %q", plain)
	}
}

func TestSparkCharGuards(t *testing.T) {
	if got := sparkChar(droppedSample(), 10*time.Millisecond, true); got != 'X' {
		t.Fatalf("ascii dropped = %q, want X", got)
	}
	if got := sparkChar(droppedSample(), 10*time.Millisecond, false); got != '×' {
		t.Fatalf("utf8 dropped = %q, want ×", got)
	}
	if got := sparkChar(sampleRTT(5), 0, true); got != '_' {
		t.Fatalf("ascii zero max = %q, want _", got)
	}
	if got := sparkChar(sampleRTT(5), 0, false); got != '▁' {
		t.Fatalf("utf8 zero max = %q, want ▁", got)
	}
	if got := sparkChar(latency.Sample{RTT: 0}, 10*time.Millisecond, true); got != '_' {
		t.Fatalf("zero rtt = %q, want _", got)
	}
	if got := sparkChar(sampleRTT(20), 10*time.Millisecond, true); got != '#' {
		t.Fatalf("ascii above scale = %q, want #", got)
	}
	if got := sparkChar(sampleRTT(20), 10*time.Millisecond, false); got != '█' {
		t.Fatalf("utf8 above scale = %q, want █", got)
	}
	if got := sparkChar(latency.Sample{RTT: -time.Millisecond}, 10*time.Millisecond, false); got != '▁' {
		t.Fatalf("negative rtt = %q, want ▁", got)
	}
}

func TestMaxSuccessfulRTTIgnoresDrops(t *testing.T) {
	got := maxSuccessfulRTT([]latency.Sample{sampleRTT(4), droppedSample(), sampleRTT(9)})
	if got != 9*time.Millisecond {
		t.Fatalf("max = %s, want 9ms", got)
	}
	if got := maxSuccessfulRTT([]latency.Sample{droppedSample()}); got != 0 {
		t.Fatalf("all drops max = %s, want 0", got)
	}
}

func TestPaintSparklineEmptyAndSGRDefault(t *testing.T) {
	if got := paintSparkline(nil, true); got != "" {
		t.Fatalf("empty paint = %q", got)
	}
	if got := sgr(0); got != colorReset {
		t.Fatalf("sgr(0) = %q, want reset", got)
	}
	if got := sgr(colorNormal); got != "\x1b[39m" {
		t.Fatalf("sgr(colorNormal) = %q, want default foreground", got)
	}
}
