package display

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/gbin/goncurses"
	"github.com/seanmcadam/PingPal/config"
	"github.com/seanmcadam/PingPal/latency"
)

const maxErrRunes = 64

type rowStats struct {
	latest string
	avg    string
	loss   float64
}

func GenOutputString(address string, record *latency.AddressRecord) string {
	record.Lock.Lock()
	defer record.Lock.Unlock()

	stats, ok := windowStats(record.PacketDQ)
	if !ok {
		return address
	}
	return fmt.Sprintf("%s Latency: %s Avg Latency: %s Loss: %f%%", address, stats.latest, stats.avg, stats.loss)
}

func windowStats(packets []latency.PacketRecord) (rowStats, bool) {
	if len(packets) == 0 {
		return rowStats{}, false
	}

	var sent, dropped, samples int
	var sum, lastOK float64
	haveOK := false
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
			lastOK = p.Latency
			haveOK = true
		}
	}

	last := packets[len(packets)-1]
	if sent == 0 {
		if last.Err == nil {
			return rowStats{}, false
		}
		return rowStats{latest: probeStatus(last), avg: "n/a"}, true
	}

	avg := "n/a"
	if samples > 0 {
		avg = fmt.Sprintf("%f", sum/float64(samples))
	}
	return rowStats{
		latest: formatLatest(last, lastOK, haveOK),
		avg:    avg,
		loss:   100 * float64(dropped) / float64(sent),
	}, true
}

func formatLatest(last latency.PacketRecord, lastOK float64, haveOK bool) string {
	if probeFailed(last) {
		if last.Err != nil && !isTimeoutErr(last.Err) {
			return probeStatus(last)
		}
		if haveOK {
			return fmt.Sprintf("%f", lastOK)
		}
		return probeStatus(last)
	}
	return fmt.Sprintf("%f", last.Latency)
}

func probeFailed(p latency.PacketRecord) bool {
	return p.Dropped || p.Err != nil || p.Latency <= 0
}

func probeStatus(p latency.PacketRecord) string {
	if p.Err != nil && !isTimeoutErr(p.Err) {
		return compactErr(p.Err)
	}
	if p.Dropped || isTimeoutErr(p.Err) {
		return "timeout"
	}
	return "n/a"
}

func isTimeoutErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	var te interface{ Timeout() bool }
	return errors.As(err, &te) && te.Timeout()
}

func compactErr(err error) string {
	msg := strings.Join(strings.Fields(err.Error()), " ")
	runes := []rune(msg)
	if len(runes) <= maxErrRunes {
		return msg
	}
	return string(runes[:maxErrRunes-3]) + "..."
}

func clipLine(s string, width int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= width {
		return s
	}
	return string(runes[:width])
}

func orderedAddresses(session map[string]*latency.AddressRecord) []string {
	addrs := make([]string, 0, len(session))
	for addr := range session {
		addrs = append(addrs, addr)
	}
	sort.Strings(addrs)
	return addrs
}

func drawFrame(stdscr *goncurses.Window, session map[string]*latency.AddressRecord) {
	stdscr.Erase()
	height, width := stdscr.MaxYX()
	row := 0
	for _, addr := range orderedAddresses(session) {
		if row >= height {
			break
		}
		stdscr.MovePrint(row, 0, clipLine(GenOutputString(addr, session[addr]), width))
		stdscr.ClearToEOL()
		row++
	}
	if row < height {
		stdscr.Move(row, 0)
		stdscr.ClearToBottom()
	}
	stdscr.Refresh()
}

func handleResize(stdscr *goncurses.Window) {
	height, width := stdscr.MaxYX()
	_ = goncurses.ResizeTerm(height, width)
	stdscr.Clear()
}

func UpdateScreen(ctx context.Context, cancel context.CancelFunc, SessionAddresses *map[string]*latency.AddressRecord, stdscr *goncurses.Window, sessConfig *config.SessionSettings) {
	stdscr.Timeout(100)
	refreshEvery := time.Duration(sessConfig.DisplayRefreshTimeS * uint64(time.Second))
	nextRefresh := time.Time{}

	redraw := func() {
		drawFrame(stdscr, *SessionAddresses)
		nextRefresh = time.Now().Add(refreshEvery)
	}

	for {
		if ctx.Err() != nil {
			return
		}

		if !time.Now().Before(nextRefresh) {
			redraw()
		}

		switch stdscr.GetChar() {
		case 'q', 'Q':
			cancel()
			return
		case goncurses.KEY_RESIZE:
			handleResize(stdscr)
			redraw()
		}
	}
}
