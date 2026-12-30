package display

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/seanmcadam/PingPal/config"
	"github.com/seanmcadam/PingPal/latency"
	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

const (
	maxErrRunes     = 64
	enterScreen     = "\x1b[?1049h\x1b[?25l"
	leaveScreen     = "\x1b[?25h\x1b[?1049l"
	keyPollInterval = 100 * time.Millisecond
)

var (
	termMakeRaw  = term.MakeRaw
	termRestore  = term.Restore
	termGetSize  = term.GetSize
	screenStdin  = func() *os.File { return os.Stdin }
	screenStdout = func() io.Writer { return os.Stdout }
	openWakePipe = os.Pipe
)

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
	return fmt.Sprintf("%s Latency: %s Avg Latency: %s Loss: %s", address, stats.latest, stats.avg, formatLoss(stats.loss))
}

func snapshotChart(record *latency.AddressRecord) ([]latency.Sample, int) {
	if record == nil || record.Samples == nil {
		return nil, 0
	}
	return record.Samples.Snapshot(), record.Samples.Cap()
}

func padRight(s string, width int) string {
	n := len([]rune(s))
	if n >= width {
		return s
	}
	return s + strings.Repeat(" ", width-n)
}

func frameSparkWidth(statsWidth, ringCap, termWidth int) int {
	if ringCap <= 0 {
		return 0
	}
	sparkW := termWidth - statsWidth - 1
	if sparkW <= 0 {
		return 0
	}
	if ringCap < sparkW {
		return ringCap
	}
	return sparkW
}

func windowStats(packets []latency.PacketRecord) (rowStats, bool) {
	if len(packets) == 0 {
		return rowStats{}, false
	}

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

	last := packets[len(packets)-1]
	if sent == 0 {
		if last.Err == nil {
			return rowStats{}, false
		}
		return rowStats{latest: probeStatus(last), avg: "n/a"}, true
	}

	avg := "n/a"
	if samples > 0 {
		avg = formatLatency(sum / float64(samples))
	}
	return rowStats{
		latest: formatLatest(last),
		avg:    avg,
		loss:   100 * float64(dropped) / float64(sent),
	}, true
}

func formatLatest(last latency.PacketRecord) string {
	if probeFailed(last) {
		return probeStatus(last)
	}
	return formatLatency(last.Latency)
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

type frameRow struct {
	stats   string
	samples []latency.Sample
	cap     int
}

func drawFrame(w io.Writer, session map[string]*latency.AddressRecord, width, height int) error {
	addrs := orderedAddresses(session)
	if height < 0 {
		height = 0
	}
	if height < len(addrs) {
		addrs = addrs[:height]
	}

	rows := make([]frameRow, 0, len(addrs))
	statsWidth := 0
	ringCap := 0
	for _, addr := range addrs {
		stats := GenOutputString(addr, session[addr])
		samples, cap := snapshotChart(session[addr])
		rows = append(rows, frameRow{stats: stats, samples: samples, cap: cap})
		if n := len([]rune(stats)); n > statsWidth {
			statsWidth = n
		}
		if cap > 0 && (ringCap == 0 || cap < ringCap) {
			ringCap = cap
		}
	}
	sparkW := frameSparkWidth(statsWidth, ringCap, width)

	var buf bytes.Buffer
	buf.WriteString("\x1b[H")
	for i, row := range rows {
		if i > 0 {
			buf.WriteString("\r\n")
		}
		line := row.stats
		if sparkW > 0 {
			line = padRight(row.stats, statsWidth) + " " + renderSparkline(row.samples, sparkW, 0)
		}
		buf.WriteString(clipLine(line, width))
		buf.WriteString("\x1b[K")
	}
	if len(rows) == 0 {
		buf.WriteString("\x1b[J")
	} else if len(rows) < height {
		buf.WriteString("\r\n\x1b[J")
	}
	_, err := w.Write(buf.Bytes())
	return err
}

func terminalSize() (width, height int) {
	width, height, err := termGetSize(int(os.Stdout.Fd()))
	if err != nil || width <= 0 || height <= 0 {
		return 80, 24
	}
	return width, height
}

func readKeys(ctx context.Context, stdinFD int, keys chan<- byte) {
	wakeR, wakeW, err := openWakePipe()
	if err != nil {
		return
	}
	defer wakeR.Close()
	defer wakeW.Close()

	go func() {
		<-ctx.Done()
		_, _ = wakeW.Write([]byte{0})
	}()

	buf := make([]byte, 1)
	for {
		if ctx.Err() != nil {
			return
		}
		pfds := []unix.PollFd{
			{Fd: int32(stdinFD), Events: unix.POLLIN},
			{Fd: int32(wakeR.Fd()), Events: unix.POLLIN},
		}
		_, err := unix.Poll(pfds, int(keyPollInterval.Milliseconds()))
		if err != nil {
			if err == unix.EINTR {
				continue
			}
			return
		}
		if pfds[1].Revents&unix.POLLIN != 0 || ctx.Err() != nil {
			return
		}
		if pfds[0].Revents&(unix.POLLERR|unix.POLLNVAL) != 0 {
			return
		}
		if pfds[0].Revents&(unix.POLLIN|unix.POLLHUP) == 0 {
			continue
		}
		n, err := unix.Read(stdinFD, buf)
		if n > 0 {
			select {
			case keys <- buf[0]:
			case <-ctx.Done():
				return
			}
		}
		if err != nil && err != unix.EAGAIN && err != unix.EINTR {
			return
		}
	}
}

func restoreTerminal(fd int, state *term.State, stdout io.Writer) {
	_, _ = io.WriteString(stdout, leaveScreen)
	if state != nil {
		_ = termRestore(fd, state)
	}
}

// UpdateScreen draws the monitor until ctx is canceled or the user quits.
func UpdateScreen(ctx context.Context, cancel context.CancelFunc, session map[string]*latency.AddressRecord, sessConfig *config.SessionSettings) error {
	stdin := screenStdin()
	stdout := screenStdout()
	fd := int(stdin.Fd())

	state, err := termMakeRaw(fd)
	if err != nil {
		return fmt.Errorf("enable raw terminal: %w", err)
	}
	defer restoreTerminal(fd, state, stdout)

	if _, err := io.WriteString(stdout, enterScreen); err != nil {
		return fmt.Errorf("enter alternate screen: %w", err)
	}

	resize := make(chan os.Signal, 1)
	signal.Notify(resize, syscall.SIGWINCH)
	defer signal.Stop(resize)

	defer cancel()

	keys := make(chan byte, 8)
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		readKeys(ctx, fd, keys)
	}()
	defer func() {
		cancel()
		<-readerDone
	}()

	refreshEvery := time.Duration(sessConfig.DisplayRefreshTimeS * uint64(time.Second))
	ticker := time.NewTicker(refreshEvery)
	defer ticker.Stop()

	redraw := func() error {
		width, height := terminalSize()
		return drawFrame(stdout, session, width, height)
	}
	if err := redraw(); err != nil {
		return err
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-resize:
			if err := redraw(); err != nil {
				return err
			}
		case <-ticker.C:
			if err := redraw(); err != nil {
				return err
			}
		case k := <-keys:
			switch k {
			case 'q', 'Q', 0x03:
				cancel()
				return nil
			}
		}
	}
}
