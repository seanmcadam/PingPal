package latency

import (
	"sync"
	"time"
)

// Sample is one probe result stored in a host's chart ring buffer.
type Sample struct {
	At      time.Time
	RTT     time.Duration
	Dropped bool
}

// SampleRing is a fixed-size ring of the most recent probe samples.
// It is safe for concurrent Push and Snapshot calls.
type SampleRing struct {
	mu   sync.Mutex
	buf  []Sample
	next int
	n    int
}

// SampleCapacity is window/interval, with a minimum of 1.
func SampleCapacity(window, interval time.Duration) int {
	if interval <= 0 || window <= 0 {
		return 1
	}
	n := int(window / interval)
	if n < 1 {
		return 1
	}
	return n
}

// ChartCapacity is the ring size needed to fill a sparkline of chartWidth
// columns while still retaining at least window/interval samples.
func ChartCapacity(window, interval time.Duration, chartWidth int) int {
	n := SampleCapacity(window, interval)
	if chartWidth > n {
		return chartWidth
	}
	return n
}

// NewSampleRing returns a ring that holds capacity samples. Capacity
// below 1 is treated as 1.
func NewSampleRing(capacity int) *SampleRing {
	if capacity < 1 {
		capacity = 1
	}
	return &SampleRing{buf: make([]Sample, capacity)}
}

// Cap is the ring's fixed length.
func (r *SampleRing) Cap() int {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.buf)
}

// Len is the number of samples currently stored.
func (r *SampleRing) Len() int {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.n
}

// Push records s, overwriting the oldest sample when the ring is full.
func (r *SampleRing) Push(s Sample) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf[r.next] = s
	r.next = (r.next + 1) % len(r.buf)
	if r.n < len(r.buf) {
		r.n++
	}
}

// Snapshot returns stored samples oldest-first. The returned slice is a copy.
func (r *SampleRing) Snapshot() []Sample {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshotLocked()
}

func (r *SampleRing) snapshotLocked() []Sample {
	if r.n == 0 {
		return nil
	}
	out := make([]Sample, r.n)
	start := 0
	if r.n == len(r.buf) {
		start = r.next
	}
	for i := 0; i < r.n; i++ {
		out[i] = r.buf[(start+i)%len(r.buf)]
	}
	return out
}

// Grow increases the ring to capacity, keeping existing samples.
// A capacity that is not larger than the current size is ignored.
func (r *SampleRing) Grow(capacity int) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if capacity <= len(r.buf) {
		return
	}
	snap := r.snapshotLocked()
	r.buf = make([]Sample, capacity)
	copy(r.buf, snap)
	r.n = len(snap)
	r.next = r.n % capacity
}

func sampleFromPacket(rec PacketRecord) Sample {
	dropped := rec.Dropped || rec.Err != nil || rec.Latency <= 0
	var rtt time.Duration
	if !dropped {
		rtt = time.Duration(rec.Latency * float64(time.Millisecond))
	}
	return Sample{At: rec.TimeSent, RTT: rtt, Dropped: dropped}
}
