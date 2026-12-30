package latency

import (
	"context"
	"fmt"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/seanmcadam/PingPal/config"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

type AddressRecord struct {
	Lock     sync.Mutex
	PacketDQ []PacketRecord
	Samples  *SampleRing
}

// NewAddressRecord returns a host record whose chart ring holds sampleCap
// probes. sampleCap below 1 is treated as 1.
func NewAddressRecord(sampleCap int) *AddressRecord {
	return &AddressRecord{Samples: NewSampleRing(sampleCap)}
}

type PacketRecord struct {
	TimeSent time.Time
	Err      error
	Latency  float64
	Dropped  bool
}

type icmpConn interface {
	Close() error
	LocalAddr() net.Addr
	ReadFrom([]byte) (int, net.Addr, error)
	SetDeadline(time.Time) error
	WriteTo([]byte, net.Addr) (int, error)
}

type prober struct {
	conn     icmpConn
	datagram bool
	id       int
	seq      int
}

var nextEchoID atomic.Uint32

func init() {
	nextEchoID.Store(uint32(os.Getpid() & 0xffff))
}

func allocEchoID() int {
	for {
		id := int(nextEchoID.Add(1) & 0xffff)
		if id != 0 {
			return id
		}
	}
}

func listenICMP() (icmpConn, bool, error) {
	conn, err := icmp.ListenPacket("udp4", "0.0.0.0")
	if err == nil {
		return conn, true, nil
	}
	udpErr := err

	conn, err = icmp.ListenPacket("ip4:icmp", "0.0.0.0")
	if err == nil {
		return conn, false, nil
	}
	return nil, false, fmt.Errorf("unable to open ICMP socket (udp4: %v; ip4:icmp: %w)", udpErr, err)
}

func listenProber() (*prober, error) {
	conn, datagram, err := listenICMP()
	if err != nil {
		return nil, err
	}
	id := allocEchoID()
	if datagram {
		if ua, ok := conn.LocalAddr().(*net.UDPAddr); ok && ua.Port != 0 {
			id = ua.Port & 0xffff
		}
	}
	return &prober{conn: conn, datagram: datagram, id: id}, nil
}

func ICMPAvailable() error {
	p, err := listenProber()
	if err != nil {
		return err
	}
	return p.Close()
}

func (p *prober) Close() error {
	if p == nil || p.conn == nil {
		return nil
	}
	return p.conn.Close()
}

func MonitorLatency(ctx context.Context, ipAddr string, packets *AddressRecord, sessConfig *config.SessionSettings) {
	monitorLatency(ctx, ipAddr, packets, sessConfig, listenProber)
}

func monitorLatency(ctx context.Context, ipAddr string, packets *AddressRecord, sessConfig *config.SessionSettings, listen func() (*prober, error)) {
	timeout := time.Duration(sessConfig.ConnectionTimeoutS * uint64(time.Second))
	p, listenErr := listen()
	if listenErr != nil {
		listenErr = fmt.Errorf("error creating ICMP listener: %w", listenErr)
	} else {
		defer p.Close()
	}

	interval := time.Duration(sessConfig.LatencyCheckIntervalS * uint64(time.Second))
	for {
		if ctx.Err() != nil {
			return
		}

		var (
			latency  float64
			sentTime time.Time
			dropped  bool
			err      error
		)
		if p == nil {
			latency, sentTime, dropped, err = 0, time.Now(), true, listenErr
		} else {
			latency, sentTime, dropped, err = p.probe(ctx, ipAddr, timeout)
		}
		if ctx.Err() != nil {
			return
		}
		recordProbe(packets, PacketRecord{TimeSent: sentTime, Err: err, Latency: latency, Dropped: dropped}, sessConfig.PktDropTimeS, time.Now())

		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return
		case <-timer.C:
		}
	}
}

func recordProbe(packets *AddressRecord, rec PacketRecord, pktDropTimeS uint64, now time.Time) {
	packets.Lock.Lock()
	defer packets.Lock.Unlock()

	packets.PacketDQ = append(packets.PacketDQ, rec)
	packets.PacketDQ = trimPacketWindow(packets.PacketDQ, pktDropTimeS, now)
	if packets.Samples != nil {
		packets.Samples.Push(sampleFromPacket(rec))
	}
}

// trimPacketWindow drops records sent at or before now-pktDropTimeS.
// The queue is oldest-first. A zero window keeps every record. When no
// record is newer than the cutoff, the result is empty.
func trimPacketWindow(dq []PacketRecord, pktDropTimeS uint64, now time.Time) []PacketRecord {
	if pktDropTimeS == 0 {
		return dq
	}
	validAfter := now.Add(-time.Duration(pktDropTimeS * uint64(time.Second)))
	// Oldest records are at the front. Begin past the end so a queue with
	// no record inside the window is cleared.
	firstValid := len(dq)
	for i, rec := range dq {
		if rec.TimeSent.Compare(validAfter) > 0 {
			firstValid = i
			break
		}
	}
	return dq[firstValid:]
}

func CheckLatencyICMP(ipAddr string, timeout time.Duration) (float64, time.Time, bool, error) {
	p, err := listenProber()
	if err != nil {
		return 0, time.Now(), true, fmt.Errorf("error creating ICMP listener: %w", err)
	}
	defer p.Close()
	return p.Probe(ipAddr, timeout)
}

func (p *prober) Probe(ipAddr string, timeout time.Duration) (float64, time.Time, bool, error) {
	return p.probe(context.Background(), ipAddr, timeout)
}

func (p *prober) probe(ctx context.Context, ipAddr string, timeout time.Duration) (float64, time.Time, bool, error) {
	dst, err := net.ResolveIPAddr("ip4", ipAddr)
	if err != nil {
		return 0, time.Now(), true, fmt.Errorf("error resolving IP address: %w", err)
	}

	p.seq++
	if p.seq > 0xffff {
		p.seq = 1
	}
	seq := p.seq

	msg := icmp.Message{
		Type: ipv4.ICMPTypeEcho,
		Code: 0,
		Body: &icmp.Echo{
			ID:   p.id,
			Seq:  seq,
			Data: []byte("ping test"),
		},
	}

	msgBytes, err := msg.Marshal(nil)
	if err != nil {
		return 0, time.Now(), true, fmt.Errorf("error marshaling ICMP message: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return 0, time.Now(), false, err
	}

	if err := p.conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return 0, time.Now(), true, fmt.Errorf("error setting deadline: %w", err)
	}

	stop := context.AfterFunc(ctx, func() {
		_ = p.conn.SetDeadline(time.Unix(0, 0))
	})
	defer stop()

	// AfterFunc may have expired the deadline before SetDeadline above.
	if ctx.Err() != nil {
		_ = p.conn.SetDeadline(time.Unix(0, 0))
		return 0, time.Now(), false, ctx.Err()
	}

	var destAddr net.Addr = dst
	if p.datagram {
		destAddr = &net.UDPAddr{IP: dst.IP}
	}

	startTime := time.Now()
	if _, err := p.conn.WriteTo(msgBytes, destAddr); err != nil {
		if ctx.Err() != nil {
			return 0, startTime, false, ctx.Err()
		}
		return 0, startTime, true, fmt.Errorf("error sending ICMP packet: %w", err)
	}

	reply := make([]byte, 1500)
	for {
		n, peer, err := p.conn.ReadFrom(reply)
		if err != nil {
			if ctx.Err() != nil {
				return 0, startTime, false, ctx.Err()
			}
			return 0, startTime, true, fmt.Errorf("error receiving ICMP reply: %w", err)
		}

		parsedMsg, err := icmp.ParseMessage(ipv4.ICMPTypeEcho.Protocol(), reply[:n])
		if err != nil {
			continue
		}
		if !echoReplyMatches(parsedMsg, peer, dst.IP, p.id, seq) {
			continue
		}

		elapsed := time.Since(startTime)
		return float64(elapsed.Microseconds()) / 1000.0, startTime, false, nil
	}
}

func echoReplyMatches(msg *icmp.Message, peer net.Addr, dst net.IP, id, seq int) bool {
	if msg == nil || msg.Type != ipv4.ICMPTypeEchoReply {
		return false
	}
	echo, ok := msg.Body.(*icmp.Echo)
	if !ok || echo.ID != id || echo.Seq != seq {
		return false
	}
	return sameIP(peerIP(peer), dst)
}

func peerIP(peer net.Addr) net.IP {
	switch a := peer.(type) {
	case *net.IPAddr:
		return a.IP
	case *net.UDPAddr:
		return a.IP
	case nil:
		return nil
	default:
		host, _, err := net.SplitHostPort(peer.String())
		if err != nil {
			return net.ParseIP(peer.String())
		}
		return net.ParseIP(host)
	}
}

func sameIP(a, b net.IP) bool {
	if a4, b4 := a.To4(), b.To4(); a4 != nil && b4 != nil {
		return a4.Equal(b4)
	}
	return a.Equal(b)
}
