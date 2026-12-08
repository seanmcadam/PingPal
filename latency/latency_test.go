package latency

import (
	"testing"
	"time"
)

func TestTrimPacketWindow(t *testing.T) {
	now := time.Date(2026, 12, 8, 19, 0, 0, 0, time.UTC)
	const window uint64 = 10

	expired := now.Add(-11 * time.Second)
	// Age equal to the window is not after the cutoff, so it is dropped.
	boundary := now.Add(-10 * time.Second)
	inside := now.Add(-9 * time.Second)
	fresh := now.Add(-time.Second)

	cases := []struct {
		name   string
		window uint64
		in     []PacketRecord
		want   []PacketRecord
	}{
		{
			name:   "all expired",
			window: window,
			in: []PacketRecord{
				{TimeSent: expired, Latency: 1, Dropped: true},
				{TimeSent: boundary, Latency: 2},
			},
		},
		{
			name:   "only record expired",
			window: window,
			in:     []PacketRecord{{TimeSent: expired, Latency: 8, Dropped: true}},
		},
		{
			name:   "empty",
			window: window,
		},
		{
			name:   "keeps records inside the window",
			window: window,
			in: []PacketRecord{
				{TimeSent: expired, Latency: 1, Dropped: true},
				{TimeSent: boundary, Latency: 2},
				{TimeSent: inside, Latency: 3},
				{TimeSent: fresh, Latency: 4, Dropped: true},
			},
			want: []PacketRecord{
				{TimeSent: inside, Latency: 3},
				{TimeSent: fresh, Latency: 4, Dropped: true},
			},
		},
		{
			name:   "all inside",
			window: window,
			in: []PacketRecord{
				{TimeSent: inside, Latency: 3},
				{TimeSent: fresh, Latency: 4},
			},
			want: []PacketRecord{
				{TimeSent: inside, Latency: 3},
				{TimeSent: fresh, Latency: 4},
			},
		},
		{
			name:   "window disabled",
			window: 0,
			in: []PacketRecord{
				{TimeSent: expired, Latency: 1, Dropped: true},
				{TimeSent: inside, Latency: 3},
			},
			want: []PacketRecord{
				{TimeSent: expired, Latency: 1, Dropped: true},
				{TimeSent: inside, Latency: 3},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := trimPacketWindow(append([]PacketRecord(nil), tc.in...), tc.window, now)
			if len(got) != len(tc.want) {
				t.Fatalf("len = %d, want %d; got %+v", len(got), len(tc.want), got)
			}
			for i := range got {
				if !got[i].TimeSent.Equal(tc.want[i].TimeSent) || got[i].Latency != tc.want[i].Latency || got[i].Dropped != tc.want[i].Dropped {
					t.Fatalf("record %d = %+v, want %+v", i, got[i], tc.want[i])
				}
			}
		})
	}
}
