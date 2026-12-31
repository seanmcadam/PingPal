package latency

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func TestSampleCapacity(t *testing.T) {
	cases := []struct {
		window, interval time.Duration
		want             int
	}{
		{window: 2 * time.Minute, interval: 5 * time.Second, want: 24},
		{window: 10 * time.Second, interval: 1 * time.Second, want: 10},
		{window: 5 * time.Second, interval: 5 * time.Second, want: 1},
		{window: 3 * time.Second, interval: 5 * time.Second, want: 1},
		{window: 0, interval: time.Second, want: 1},
		{window: time.Second, interval: 0, want: 1},
		{window: -time.Second, interval: time.Second, want: 1},
	}
	for _, tc := range cases {
		if got := SampleCapacity(tc.window, tc.interval); got != tc.want {
			t.Fatalf("SampleCapacity(%s, %s) = %d, want %d", tc.window, tc.interval, got, tc.want)
		}
	}
}

func TestChartCapacity(t *testing.T) {
	if got := ChartCapacity(2*time.Minute, 5*time.Second, 10); got != 24 {
		t.Fatalf("window larger than chart = %d, want 24", got)
	}
	if got := ChartCapacity(10*time.Second, time.Second, 40); got != 40 {
		t.Fatalf("chart wider than window = %d, want 40", got)
	}
	if got := ChartCapacity(10*time.Second, time.Second, 0); got != 10 {
		t.Fatalf("zero chart width = %d, want 10", got)
	}
}

func TestSampleRingGrowKeepsSamples(t *testing.T) {
	r := NewSampleRing(3)
	base := time.Date(2026, 12, 30, 18, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		r.Push(Sample{At: base.Add(time.Duration(i) * time.Second), RTT: time.Duration(i+1) * time.Millisecond})
	}
	r.Grow(3)
	r.Grow(2)
	if r.Cap() != 3 {
		t.Fatalf("Grow smaller changed cap to %d", r.Cap())
	}
	r.Grow(6)
	if r.Cap() != 6 {
		t.Fatalf("Cap after grow = %d, want 6", r.Cap())
	}
	got := r.Snapshot()
	if len(got) != 3 {
		t.Fatalf("len after grow = %d, want 3", len(got))
	}
	for i, wantRTT := range []time.Duration{3 * time.Millisecond, 4 * time.Millisecond, 5 * time.Millisecond} {
		if got[i].RTT != wantRTT {
			t.Fatalf("sample %d RTT = %s, want %s", i, got[i].RTT, wantRTT)
		}
	}
	r.Push(Sample{RTT: 6 * time.Millisecond})
	if r.Len() != 4 {
		t.Fatalf("len after push into grown ring = %d, want 4", r.Len())
	}

	partial := NewSampleRing(4)
	partial.Push(Sample{RTT: time.Millisecond})
	partial.Push(Sample{RTT: 2 * time.Millisecond})
	partial.Grow(8)
	got = partial.Snapshot()
	if len(got) != 2 || got[0].RTT != time.Millisecond || got[1].RTT != 2*time.Millisecond {
		t.Fatalf("partial grow snapshot = %+v", got)
	}

	var nilRing *SampleRing
	nilRing.Grow(8)
}

func TestSampleRingConcurrentGrowPushAndSnapshot(t *testing.T) {
	r := NewSampleRing(8)
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < 500; i++ {
			r.Push(Sample{At: time.Now(), RTT: time.Duration(i) * time.Microsecond})
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 500; i++ {
			_ = r.Snapshot()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			r.Grow(8 + i)
		}
	}()
	wg.Wait()
	if r.Cap() < 8 {
		t.Fatalf("Cap = %d, want at least 8", r.Cap())
	}
}

func TestNewSampleRingMinimumCapacity(t *testing.T) {
	r := NewSampleRing(0)
	if r.Cap() != 1 {
		t.Fatalf("Cap = %d, want 1", r.Cap())
	}
	if NewSampleRing(-3).Cap() != 1 {
		t.Fatal("negative capacity was not raised to 1")
	}
}

func TestSampleRingPushSnapshotAndWrap(t *testing.T) {
	r := NewSampleRing(3)
	if r.Len() != 0 {
		t.Fatalf("Len = %d, want 0", r.Len())
	}
	if snap := r.Snapshot(); snap != nil {
		t.Fatalf("empty snapshot = %v, want nil", snap)
	}

	base := time.Date(2026, 12, 30, 18, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		r.Push(Sample{At: base.Add(time.Duration(i) * time.Second), RTT: time.Duration(i+1) * time.Millisecond})
	}
	if r.Len() != 3 {
		t.Fatalf("Len after wrap = %d, want 3", r.Len())
	}
	got := r.Snapshot()
	if len(got) != 3 {
		t.Fatalf("snapshot len = %d, want 3", len(got))
	}
	for i, wantRTT := range []time.Duration{3 * time.Millisecond, 4 * time.Millisecond, 5 * time.Millisecond} {
		if got[i].RTT != wantRTT {
			t.Fatalf("sample %d RTT = %s, want %s", i, got[i].RTT, wantRTT)
		}
		if !got[i].At.Equal(base.Add(time.Duration(i+2) * time.Second)) {
			t.Fatalf("sample %d At = %s, want oldest-first wrap order", i, got[i].At)
		}
	}

	got[0].RTT = 0
	if r.Snapshot()[0].RTT != 3*time.Millisecond {
		t.Fatal("Snapshot did not return a copy")
	}
}

func TestSampleRingNilSafe(t *testing.T) {
	var r *SampleRing
	r.Push(Sample{Dropped: true})
	if r.Cap() != 0 || r.Len() != 0 || r.Snapshot() != nil {
		t.Fatal("nil ring methods were not safe")
	}
}

func TestSampleRingConcurrentPushAndSnapshot(t *testing.T) {
	r := NewSampleRing(32)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			r.Push(Sample{At: time.Now(), RTT: time.Duration(i) * time.Microsecond, Dropped: i%7 == 0})
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			snap := r.Snapshot()
			if len(snap) > r.Cap() {
				t.Errorf("snapshot len %d exceeds cap %d", len(snap), r.Cap())
				return
			}
		}
	}()
	wg.Wait()
	if r.Len() != 32 {
		t.Fatalf("Len = %d, want 32 after filling the ring", r.Len())
	}
}

func TestRecordProbeWritesChartSamples(t *testing.T) {
	now := time.Date(2026, 12, 30, 18, 0, 0, 0, time.UTC)
	rec := NewAddressRecord(4)
	recordProbe(rec, PacketRecord{TimeSent: now, Latency: 12.5}, 10, now)
	recordProbe(rec, PacketRecord{TimeSent: now.Add(time.Second), Dropped: true}, 10, now.Add(time.Second))
	recordProbe(rec, PacketRecord{TimeSent: now.Add(2 * time.Second), Latency: 0}, 10, now.Add(2*time.Second))

	got := rec.Samples.Snapshot()
	if len(got) != 3 {
		t.Fatalf("samples = %d, want 3", len(got))
	}
	if got[0].Dropped || got[0].RTT != 12500*time.Microsecond {
		t.Fatalf("success sample = %+v", got[0])
	}
	if !got[1].Dropped {
		t.Fatal("timeout was not stored as dropped")
	}
	if !got[2].Dropped {
		t.Fatal("zero-latency probe was not stored as dropped")
	}
}

func TestSampleFromPacketTreatsErrorsAsDropped(t *testing.T) {
	got := sampleFromPacket(PacketRecord{Latency: 8, Err: errors.New("boom")})
	if !got.Dropped || got.RTT != 0 {
		t.Fatalf("error sample = %+v, want dropped", got)
	}
}

func TestRecordProbeAndSnapshotConcurrent(t *testing.T) {
	rec := NewAddressRecord(16)
	now := time.Now()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 500; i++ {
			recordProbe(rec, PacketRecord{TimeSent: now, Latency: float64(i%20) + 1}, 300, now)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 500; i++ {
			rec.Lock.Lock()
			_ = rec.Samples.Snapshot()
			rec.Lock.Unlock()
		}
	}()
	wg.Wait()
	if rec.Samples.Len() != 16 {
		t.Fatalf("Len = %d, want 16", rec.Samples.Len())
	}
}

func TestNewAddressRecordHoldsSampleCap(t *testing.T) {
	rec := NewAddressRecord(7)
	if rec.Samples.Cap() != 7 {
		t.Fatalf("Cap = %d, want 7", rec.Samples.Cap())
	}
}
