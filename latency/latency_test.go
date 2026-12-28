package latency

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/seanmcadam/PingPal/config"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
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

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

type fakePacket struct {
	payload []byte
	peer    net.Addr
}

type fakeConn struct {
	mu       sync.Mutex
	packets  []fakePacket
	writeErr error
}

func (c *fakeConn) Close() error { return nil }

func (c *fakeConn) LocalAddr() net.Addr {
	return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9}
}

func (c *fakeConn) SetDeadline(time.Time) error { return nil }

func (c *fakeConn) WriteTo(b []byte, dst net.Addr) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.writeErr != nil {
		return 0, c.writeErr
	}
	return len(b), nil
}

func (c *fakeConn) ReadFrom(b []byte) (int, net.Addr, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.packets) == 0 {
		return 0, nil, timeoutError{}
	}
	pkt := c.packets[0]
	c.packets = c.packets[1:]
	n := copy(b, pkt.payload)
	return n, pkt.peer, nil
}

func marshalICMP(t *testing.T, typ ipv4.ICMPType, id, seq int) []byte {
	t.Helper()
	msg := icmp.Message{
		Type: typ,
		Code: 0,
		Body: &icmp.Echo{ID: id, Seq: seq, Data: []byte("ping test")},
	}
	b, err := msg.Marshal(nil)
	if err != nil {
		t.Fatalf("marshal ICMP: %v", err)
	}
	return b
}

func TestProbeSkipsUnrelatedPacketsAndAcceptsMatchingReply(t *testing.T) {
	const id, seq = 42, 1
	dst := &net.IPAddr{IP: net.ParseIP("127.0.0.1")}
	conn := &fakeConn{
		packets: []fakePacket{
			{payload: marshalICMP(t, ipv4.ICMPTypeEcho, id, seq), peer: dst},
			{payload: marshalICMP(t, ipv4.ICMPTypeEchoReply, id+1, seq), peer: dst},
			{payload: marshalICMP(t, ipv4.ICMPTypeEchoReply, id, seq+1), peer: dst},
			{payload: marshalICMP(t, ipv4.ICMPTypeEchoReply, id, seq), peer: &net.IPAddr{IP: net.ParseIP("1.2.3.4")}},
			{payload: []byte{0xff, 0x00}, peer: dst},
			{payload: marshalICMP(t, ipv4.ICMPTypeEchoReply, id, seq), peer: dst},
		},
	}
	p := &prober{conn: conn, id: id}

	latency, sent, dropped, err := p.Probe("127.0.0.1", time.Second)
	if err != nil {
		t.Fatalf("Probe error: %v", err)
	}
	if dropped {
		t.Fatal("matching reply was treated as dropped")
	}
	if latency < 0 {
		t.Fatalf("latency = %f, want >= 0", latency)
	}
	if sent.IsZero() {
		t.Fatal("sent time was zero")
	}
	if len(conn.packets) != 0 {
		t.Fatalf("unread packets left: %d", len(conn.packets))
	}
}

func TestProbeTimesOutWhenNoMatchingReplyArrives(t *testing.T) {
	const id = 7
	dst := &net.IPAddr{IP: net.ParseIP("127.0.0.1")}
	conn := &fakeConn{
		packets: []fakePacket{
			{payload: marshalICMP(t, ipv4.ICMPTypeEcho, id, 1), peer: dst},
			{payload: marshalICMP(t, ipv4.ICMPTypeEchoReply, id, 99), peer: dst},
		},
	}
	p := &prober{conn: conn, id: id}

	latency, _, dropped, err := p.Probe("127.0.0.1", 50*time.Millisecond)
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if !dropped {
		t.Fatal("timeout was not recorded as dropped")
	}
	if latency != 0 {
		t.Fatalf("latency = %f, want 0", latency)
	}
}

func TestProbeRecordsSendAndResolveErrorsAsDropped(t *testing.T) {
	t.Run("resolve", func(t *testing.T) {
		p := &prober{conn: &fakeConn{}, id: 1}
		_, _, dropped, err := p.Probe("not-an-ip", time.Second)
		if err == nil {
			t.Fatal("expected resolve error")
		}
		if !dropped {
			t.Fatal("resolve error was not recorded as dropped")
		}
	})

	t.Run("send", func(t *testing.T) {
		p := &prober{conn: &fakeConn{writeErr: errors.New("send failed")}, id: 1}
		_, _, dropped, err := p.Probe("127.0.0.1", time.Second)
		if err == nil {
			t.Fatal("expected send error")
		}
		if !dropped {
			t.Fatal("send error was not recorded as dropped")
		}
	})
}

func TestRecordProbeCountsTimeoutsAndErrors(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	rec := &AddressRecord{}
	timeoutErr := fmt.Errorf("error receiving ICMP reply: %w", timeoutError{})

	recordProbe(rec, PacketRecord{TimeSent: now, Latency: 1.5}, 10, now)
	recordProbe(rec, PacketRecord{TimeSent: now, Err: timeoutErr, Dropped: true}, 10, now)
	recordProbe(rec, PacketRecord{TimeSent: now, Err: errors.New("error sending ICMP packet: boom"), Dropped: true}, 10, now)

	if rec.PacketsSentSuccess != 3 {
		t.Fatalf("PacketsSentSuccess = %d, want 3", rec.PacketsSentSuccess)
	}
	if rec.PacketsDropped != 2 {
		t.Fatalf("PacketsDropped = %d, want 2", rec.PacketsDropped)
	}
	if len(rec.PacketDQ) != 3 {
		t.Fatalf("queue len = %d, want 3", len(rec.PacketDQ))
	}
	if rec.PacketDQ[1].Err == nil || rec.PacketDQ[2].Err == nil {
		t.Fatal("timeout and send errors were not stored on the packet records")
	}
}

func TestCheckLatencyICMPLocalhost(t *testing.T) {
	if err := ICMPAvailable(); err != nil {
		t.Skipf("ICMP sockets unavailable: %v", err)
	}

	latency, sent, dropped, err := CheckLatencyICMP("127.0.0.1", 2*time.Second)
	if err != nil {
		t.Fatalf("localhost probe failed: %v", err)
	}
	if dropped {
		t.Fatal("localhost probe dropped")
	}
	if latency <= 0 {
		t.Fatalf("latency = %f, want > 0", latency)
	}
	if sent.IsZero() {
		t.Fatal("sent time was zero")
	}
}

func TestConcurrentProbesDoNotCrosstalk(t *testing.T) {
	if err := ICMPAvailable(); err != nil {
		t.Skipf("ICMP sockets unavailable: %v", err)
	}

	const n = 8
	errCh := make(chan error, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			latency, _, dropped, err := CheckLatencyICMP("127.0.0.1", 2*time.Second)
			if err != nil {
				errCh <- err
				return
			}
			if dropped {
				errCh <- errors.New("probe dropped")
				return
			}
			if latency <= 0 {
				errCh <- fmt.Errorf("latency = %f, want > 0", latency)
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("concurrent probe: %v", err)
	}
}

func TestReusedProberIncrementsSequence(t *testing.T) {
	if err := ICMPAvailable(); err != nil {
		t.Skipf("ICMP sockets unavailable: %v", err)
	}

	p, err := listenProber()
	if err != nil {
		t.Fatalf("listenProber: %v", err)
	}
	defer p.Close()

	for i := 0; i < 3; i++ {
		latency, _, dropped, err := p.Probe("127.0.0.1", 2*time.Second)
		if err != nil {
			t.Fatalf("probe %d: %v", i, err)
		}
		if dropped || latency <= 0 {
			t.Fatalf("probe %d dropped=%v latency=%f", i, dropped, latency)
		}
	}
	if p.seq != 3 {
		t.Fatalf("seq = %d, want 3", p.seq)
	}
}

func TestCheckLatencyICMPUnreachableTimesOut(t *testing.T) {
	if err := ICMPAvailable(); err != nil {
		t.Skipf("ICMP sockets unavailable: %v", err)
	}

	start := time.Now()
	latency, _, dropped, err := CheckLatencyICMP("192.0.2.1", 300*time.Millisecond)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected timeout probing TEST-NET address")
	}
	if !dropped {
		t.Fatal("timeout was not recorded as dropped")
	}
	if latency != 0 {
		t.Fatalf("latency = %f, want 0", latency)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("timeout took %s, want around 300ms", elapsed)
	}
}

func TestMonitorLatencyStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	rec := &AddressRecord{}
	settings := &config.SessionSettings{
		ConnectionTimeoutS:    1,
		LatencyCheckIntervalS: 30,
		PktDropTimeS:          10,
	}

	done := make(chan struct{})
	go func() {
		MonitorLatency(ctx, "127.0.0.1", rec, settings)
		close(done)
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("MonitorLatency did not stop after context cancel")
	}
}

func TestAllocEchoIDUniqueNonZeroWraparound(t *testing.T) {
	orig := nextEchoID.Load()
	t.Cleanup(func() { nextEchoID.Store(orig) })

	nextEchoID.Store(0)
	seen := make(map[int]struct{}, 512)
	for i := 0; i < 512; i++ {
		id := allocEchoID()
		if id < 1 || id > 0xffff {
			t.Fatalf("id = %d, want 1..0xffff", id)
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate id %d", id)
		}
		seen[id] = struct{}{}
	}

	nextEchoID.Store(0xfffe)
	first := allocEchoID()
	wrappedZero := allocEchoID()
	afterWrap := allocEchoID()
	if first != 0xffff {
		t.Fatalf("pre-wrap id = %d, want 0xffff", first)
	}
	if wrappedZero == 0 || afterWrap == 0 {
		t.Fatalf("wrap produced zero id: %d then %d", wrappedZero, afterWrap)
	}
	if wrappedZero != 1 || afterWrap != 2 {
		t.Fatalf("wrap ids = %d, %d, want 1, 2", wrappedZero, afterWrap)
	}
	if first == wrappedZero || wrappedZero == afterWrap {
		t.Fatal("wrap ids were not unique")
	}
}
