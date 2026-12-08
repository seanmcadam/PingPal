package display

import (
	"slices"
	"testing"

	"github.com/seanmcadam/PingPal/latency"
)

func TestGenOutputStringUsesWindowPercentageAndAverage(t *testing.T) {
	tests := []struct {
		name    string
		address string
		record  *latency.AddressRecord
		want    string
	}{
		{
			name:    "half the retained window lost is fifty percent",
			address: "1.2.3.4",
			record: &latency.AddressRecord{
				PacketsSentSuccess: 1000,
				PacketsDropped:     1,
				PacketDQ: []latency.PacketRecord{
					{Latency: 10},
					{Dropped: true},
				},
			},
			want: "1.2.3.4 Latency: 0.000000 Avg Latency: 10.000000 Loss: 50.000000%",
		},
		{
			name:    "average covers replies in the window and ignores lifetime loss",
			address: "8.8.8.8",
			record: &latency.AddressRecord{
				PacketsSentSuccess: 4,
				PacketsDropped:     2,
				PacketDQ: []latency.PacketRecord{
					{Latency: 10},
					{Latency: 20},
					{Latency: 30},
				},
			},
			want: "8.8.8.8 Latency: 30.000000 Avg Latency: 20.000000 Loss: 0.000000%",
		},
		{
			name:    "drops are excluded from the average",
			address: "9.9.9.9",
			record: &latency.AddressRecord{
				PacketDQ: []latency.PacketRecord{
					{Latency: 10},
					{Dropped: true},
					{Latency: 30},
				},
			},
			want: "9.9.9.9 Latency: 30.000000 Avg Latency: 20.000000 Loss: 33.333333%",
		},
		{
			name:    "every retained packet dropped",
			address: "4.4.4.4",
			record: &latency.AddressRecord{
				PacketDQ: []latency.PacketRecord{
					{Dropped: true},
					{Dropped: true},
				},
			},
			want: "4.4.4.4 Latency: 0.000000 Avg Latency: 0.000000 Loss: 100.000000%",
		},
		{
			name:    "empty window ignores lifetime counters",
			address: "10.0.0.1",
			record: &latency.AddressRecord{
				PacketsSentSuccess: 10,
				PacketsDropped:     5,
			},
			want: "10.0.0.1",
		},
		{
			name:    "failed sends are not samples",
			address: "10.0.0.2",
			record: &latency.AddressRecord{
				PacketsSentSuccess: 8,
				PacketsDropped:     8,
				PacketDQ: []latency.PacketRecord{
					{Latency: 0},
				},
			},
			want: "10.0.0.2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := GenOutputString(tt.address, tt.record)
			if got != tt.want {
				t.Fatalf("got %q want %q", got, tt.want)
			}
		})
	}
}

func TestOrderedAddresses(t *testing.T) {
	session := map[string]*latency.AddressRecord{
		"9.9.9.9": {},
		"1.1.1.1": {},
		"8.8.8.8": {},
	}
	want := []string{"1.1.1.1", "8.8.8.8", "9.9.9.9"}
	for i := 0; i < 20; i++ {
		got := orderedAddresses(session)
		if !slices.Equal(got, want) {
			t.Fatalf("iteration %d: got %v want %v", i, got, want)
		}
	}
}
