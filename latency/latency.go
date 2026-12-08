package latency

import (
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"github.com/seanmcadam/PingPal/config"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

type AddressRecord struct {
	Lock               sync.Mutex
	PacketsSentSuccess uint64
	PacketsDropped     uint64
	PacketDQ           []PacketRecord
}

type PacketRecord struct {
	TimeSent time.Time
	Err      error
	Latency  float64
	Dropped  bool
}

func MonitorLatency(ipAddr string, packets *AddressRecord, sessConfig *config.SessionSettings) {
	for true {
		latency, sentTime, dropped, err := CheckLatencyICMP(ipAddr, time.Duration(sessConfig.ConnectionTimeoutS*uint64(time.Second)))
		packets.Lock.Lock()

		packets.PacketDQ = append(packets.PacketDQ, PacketRecord{TimeSent: sentTime, Err: err, Latency: latency, Dropped: dropped})

		if latency > 0 || dropped {
			packets.PacketsSentSuccess++
		}
		if dropped {
			packets.PacketsDropped++
		}

		packets.PacketDQ = trimPacketWindow(packets.PacketDQ, sessConfig.PktDropTimeS, time.Now())

		packets.Lock.Unlock()

		time.Sleep(time.Duration(sessConfig.LatencyCheckIntervalS * uint64(time.Second)))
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
	// On most systems, you need to run as root/administrator to use raw sockets
	conn, err := icmp.ListenPacket("ip4:icmp", "0.0.0.0")
	if err != nil {
		return 0, time.Now(), false, fmt.Errorf("error creating ICMP listener: %w", err)
	}
	defer conn.Close()

	dst, err := net.ResolveIPAddr("ip4", ipAddr)
	if err != nil {
		return 0, time.Now(), false, fmt.Errorf("error resolving IP address: %w", err)
	}

	msg := icmp.Message{
		Type: ipv4.ICMPTypeEcho,
		Code: 0,
		Body: &icmp.Echo{
			ID:   os.Getpid() & 0xffff,
			Seq:  1,
			Data: []byte("ping test"),
		},
	}

	msgBytes, err := msg.Marshal(nil)
	if err != nil {
		return 0, time.Now(), false, fmt.Errorf("error marshaling ICMP message: %w", err)
	}

	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return 0, time.Now(), false, fmt.Errorf("error setting deadline: %w", err)
	}

	startTime := time.Now()

	_, err = conn.WriteTo(msgBytes, dst)
	if err != nil {
		return 0, time.Now(), false, fmt.Errorf("error sending ICMP packet: %w", err)
	}

	reply := make([]byte, 1500)
	n, _, err := conn.ReadFrom(reply)
	if err != nil {
		return 0, startTime, true, fmt.Errorf("error receiving ICMP reply: %w", err)
	}

	elapsed := time.Since(startTime)

	parsedMsg, err := icmp.ParseMessage(ipv4.ICMPTypeEcho.Protocol(), reply[:n])
	if err != nil {
		return 0, startTime, false, fmt.Errorf("error parsing ICMP reply: %w", err)
	}

	if parsedMsg.Type != ipv4.ICMPTypeEchoReply {
		return 0, startTime, false, fmt.Errorf("received non-echo reply message: %v", parsedMsg.Type)
	}

	return float64(elapsed.Microseconds()) / 1000.0, startTime, false, nil // Return latency in milliseconds
}
