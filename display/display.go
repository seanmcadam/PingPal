package display

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/gbin/goncurses"
	"github.com/seanmcadam/PingPal/config"
	"github.com/seanmcadam/PingPal/latency"
)

func GenOutputString(address string, record *latency.AddressRecord) string {
	record.Lock.Lock()
	defer record.Lock.Unlock()

	latest, avg, loss, ok := windowStats(record.PacketDQ)
	if !ok {
		return address
	}
	return fmt.Sprintf("%s Latency: %f Avg Latency: %f Loss: %f%%", address, latest, avg, loss)
}

func windowStats(packets []latency.PacketRecord) (latest, avg, loss float64, ok bool) {
	var sent, dropped, samples int
	var sum float64
	for _, p := range packets {
		if p.Dropped {
			dropped++
			sent++
			continue
		}
		if p.Latency > 0 {
			sent++
			sum += p.Latency
			samples++
		}
	}
	if sent == 0 {
		return 0, 0, 0, false
	}
	latest = packets[len(packets)-1].Latency
	if samples > 0 {
		avg = sum / float64(samples)
	}
	loss = 100 * float64(dropped) / float64(sent)
	return latest, avg, loss, true
}

func orderedAddresses(session map[string]*latency.AddressRecord) []string {
	addrs := make([]string, 0, len(session))
	for addr := range session {
		addrs = append(addrs, addr)
	}
	sort.Strings(addrs)
	return addrs
}

func UpdateScreen(ctx context.Context, cancel context.CancelFunc, SessionAddresses *map[string]*latency.AddressRecord, stdscr *goncurses.Window, sessConfig *config.SessionSettings) {
	stdscr.Timeout(100)
	refreshEvery := time.Duration(sessConfig.DisplayRefreshTimeS * uint64(time.Second))
	nextRefresh := time.Time{}

	for {
		if ctx.Err() != nil {
			return
		}

		now := time.Now()
		if !now.Before(nextRefresh) {
			stdscr.Clear()
			for _, addr := range orderedAddresses(*SessionAddresses) {
				stdscr.Println(GenOutputString(addr, (*SessionAddresses)[addr]))
				stdscr.Refresh()
			}
			nextRefresh = now.Add(refreshEvery)
		}

		switch stdscr.GetChar() {
		case 'q', 'Q':
			cancel()
			return
		}
	}
}
