package display

import (
	"testing"
	"time"

	"github.com/seanmcadam/PingPal/latency"
)

func sampleRTT(ms int) latency.Sample {
	return latency.Sample{RTT: time.Duration(ms) * time.Millisecond}
}

func droppedSample() latency.Sample {
	return latency.Sample{Dropped: true}
}

func TestRenderSparklineGolden(t *testing.T) {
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
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := renderSparkline(tt.samples, tt.width, tt.scale)
			if got != tt.want {
				t.Fatalf("renderSparkline = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSparkCharGuards(t *testing.T) {
	if got := sparkChar(droppedSample(), 10*time.Millisecond); got != 'X' {
		t.Fatalf("dropped = %q, want X", got)
	}
	if got := sparkChar(sampleRTT(5), 0); got != '_' {
		t.Fatalf("zero max = %q, want _", got)
	}
	if got := sparkChar(latency.Sample{RTT: 0}, 10*time.Millisecond); got != '_' {
		t.Fatalf("zero rtt = %q, want _", got)
	}
	if got := sparkChar(sampleRTT(20), 10*time.Millisecond); got != '#' {
		t.Fatalf("above scale = %q, want #", got)
	}
	if got := sparkChar(latency.Sample{RTT: -time.Millisecond}, 10*time.Millisecond); got != '_' {
		t.Fatalf("negative rtt = %q, want _", got)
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
