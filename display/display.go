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
	maxErrRunes      = 64
	enterScreen      = "\x1b[?1049h\x1b[?25l"
	leaveScreen      = "\x1b[?25h\x1b[?1049l"
	keyPollInterval  = 100 * time.Millisecond
	minLWidth        = 7
	minAvLWidth      = 7
	minLossWidth     = 6
	defaultThreshold = 100 * time.Millisecond
)

var (
	termMakeRaw      = term.MakeRaw
	termRestore      = term.Restore
	termGetSize      = term.GetSize
	screenStdin      = func() *os.File { return os.Stdin }
	screenStdout     = func() io.Writer { return os.Stdout }
	openWakePipe     = os.Pipe
	stdoutIsTerminal = func() bool { return term.IsTerminal(int(os.Stdout.Fd())) }
	lookupEnv        = os.LookupEnv
)

type rowStats struct {
	latest    string
	avg       string
	loss      float64
	latestRTT time.Duration
	failed    bool
}

type frameStyle struct {
	color     bool
	threshold time.Duration
}

func GenOutputString(address string, record *latency.AddressRecord) string {
	record.Lock.Lock()
	defer record.Lock.Unlock()

	stats, ok := windowStats(record.PacketDQ)
	if !ok {
		return address
	}
	return fmt.Sprintf("%s L: %s AvL: %s Loss: %s", address, stats.latest, stats.avg, formatLoss(stats.loss))
}

func snapshotRow(record *latency.AddressRecord) (rowStats, bool, []latency.Sample) {
	if record == nil {
		return rowStats{}, false, nil
	}
	record.Lock.Lock()
	defer record.Lock.Unlock()
	stats, ok := windowStats(record.PacketDQ)
	var samples []latency.Sample
	if record.Samples != nil {
		samples = record.Samples.Snapshot()
	}
	return stats, ok, samples
}

func padRight(s string, width int) string {
	n := visibleWidth(s)
	if n >= width {
		return s
	}
	return s + strings.Repeat(" ", width-n)
}

func padLeft(s string, width int) string {
	n := visibleWidth(s)
	if n >= width {
		return s
	}
	return strings.Repeat(" ", width-n) + s
}

func frameSparkWidth(statsWidth, termWidth int) int {
	sparkW := termWidth - statsWidth - 1
	if sparkW <= 0 {
		return 0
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
		return rowStats{latest: probeStatus(last), avg: "n/a", failed: true}, true
	}

	avg := "n/a"
	if samples > 0 {
		avg = formatLatency(sum / float64(samples))
	}
	failed := probeFailed(last)
	var rtt time.Duration
	if !failed {
		rtt = time.Duration(last.Latency * float64(time.Millisecond))
	}
	return rowStats{
		latest:    formatLatest(last),
		avg:       avg,
		loss:      100 * float64(dropped) / float64(sent),
		latestRTT: rtt,
		failed:    failed,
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

func isCSIStart(runes []rune, i int) bool {
	return i+1 < len(runes) && runes[i] == 0x1b && runes[i+1] == '['
}

func csiEnd(runes []rune, i int) int {
	j := i + 2
	for j < len(runes) && (runes[j] < 0x40 || runes[j] > 0x7E) {
		j++
	}
	if j < len(runes) {
		j++
	}
	return j
}

func visibleWidth(s string) int {
	runes := []rune(s)
	n := 0
	for i := 0; i < len(runes); {
		if isCSIStart(runes, i) {
			i = csiEnd(runes, i)
			continue
		}
		n++
		i++
	}
	return n
}

func clipLine(s string, width int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(s)
	var b strings.Builder
	visible := 0
	for i := 0; i < len(runes); {
		if isCSIStart(runes, i) {
			end := csiEnd(runes, i)
			b.WriteString(string(runes[i:end]))
			i = end
			continue
		}
		if visible >= width {
			i++
			continue
		}
		b.WriteRune(runes[i])
		visible++
		i++
	}
	return b.String()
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
	addr     string
	stats    rowStats
	hasStats bool
	samples  []latency.Sample
}

type frameLayout struct {
	rows       []frameRow
	addrWidth  int
	lWidth     int
	avlWidth   int
	lossWidth  int
	statsWidth int
	sparkW     int
}

func collectFrameRows(session map[string]*latency.AddressRecord, height int) []frameRow {
	addrs := orderedAddresses(session)
	if height < 0 {
		height = 0
	}
	if height < len(addrs) {
		addrs = addrs[:height]
	}
	rows := make([]frameRow, 0, len(addrs))
	for _, addr := range addrs {
		stats, ok, samples := snapshotRow(session[addr])
		rows = append(rows, frameRow{addr: addr, stats: stats, hasStats: ok, samples: samples})
	}
	return rows
}

func measureLayout(rows []frameRow, width int) frameLayout {
	layout := frameLayout{rows: rows}
	for _, row := range rows {
		if n := visibleWidth(row.addr); n > layout.addrWidth {
			layout.addrWidth = n
		}
		if !row.hasStats {
			continue
		}
		if n := visibleWidth(row.stats.latest); n > layout.lWidth {
			layout.lWidth = n
		}
		if n := visibleWidth(row.stats.avg); n > layout.avlWidth {
			layout.avlWidth = n
		}
		if n := visibleWidth(formatLoss(row.stats.loss)); n > layout.lossWidth {
			layout.lossWidth = n
		}
	}
	if layout.lWidth < minLWidth {
		layout.lWidth = minLWidth
	}
	if layout.avlWidth < minAvLWidth {
		layout.avlWidth = minAvLWidth
	}
	if layout.lossWidth < minLossWidth {
		layout.lossWidth = minLossWidth
	}
	for _, row := range rows {
		if n := visibleWidth(formatStats(row, layout, frameStyle{})); n > layout.statsWidth {
			layout.statsWidth = n
		}
	}
	layout.sparkW = frameSparkWidth(layout.statsWidth, width)
	return layout
}

func formatStats(row frameRow, layout frameLayout, style frameStyle) string {
	target := padRight(row.addr, layout.addrWidth)
	if !row.hasStats {
		return target
	}
	latest := padLeft(row.stats.latest, layout.lWidth)
	if style.color {
		latest = colorLatest(row.stats, layout.lWidth, style.threshold)
	}
	return target + " L: " + latest + " AvL: " + padLeft(row.stats.avg, layout.avlWidth) + " Loss: " + padLeft(formatLoss(row.stats.loss), layout.lossWidth)
}

func colorLatest(stats rowStats, width int, threshold time.Duration) string {
	code := colorNormal
	if stats.failed {
		code = colorRed
	} else if stats.latestRTT > threshold {
		code = colorYellow
	}
	return sgr(code) + padLeft(stats.latest, width) + colorReset
}

func formatFrameLine(row frameRow, layout frameLayout, style sparkStyle, rowStyle frameStyle) string {
	stats := formatStats(row, layout, rowStyle)
	if layout.sparkW <= 0 {
		return stats
	}
	stats = padRight(stats, layout.statsWidth)
	return stats + " " + renderSparkline(row.samples, layout.sparkW, 0, style)
}

func styleFromSettings(sessConfig *config.SessionSettings) (sparkStyle, frameStyle, time.Duration, time.Duration) {
	threshold := defaultThreshold
	ascii := false
	window := 2 * time.Minute
	interval := 5 * time.Second
	if sessConfig != nil {
		ascii = sessConfig.ChartASCII
		if sessConfig.Threshold > 0 {
			threshold = sessConfig.Threshold
		}
		if sessConfig.ChartWindow > 0 {
			window = sessConfig.ChartWindow
		}
		if sessConfig.LatencyCheckIntervalS > 0 {
			interval = time.Duration(sessConfig.LatencyCheckIntervalS) * time.Second
		}
	}
	color := colorEnabled()
	spark := sparkStyle{ascii: ascii, color: color, threshold: threshold}
	row := frameStyle{color: color, threshold: threshold}
	return spark, row, window, interval
}

func colorEnabled() bool {
	if _, set := lookupEnv("NO_COLOR"); set {
		return false
	}
	termName, set := lookupEnv("TERM")
	if !set || termName == "" || termName == "dumb" {
		return false
	}
	return stdoutIsTerminal()
}

func growChartsForFrame(session map[string]*latency.AddressRecord, width, height int, window, interval time.Duration) {
	rows := collectFrameRows(session, height)
	layout := measureLayout(rows, width)
	need := latency.ChartCapacity(window, interval, layout.sparkW)
	for _, rec := range session {
		if rec != nil && rec.Samples != nil {
			rec.Samples.Grow(need)
		}
	}
}

func drawFrame(w io.Writer, session map[string]*latency.AddressRecord, width, height int, spark sparkStyle, rowStyle frameStyle) error {
	rows := collectFrameRows(session, height)
	layout := measureLayout(rows, width)

	var buf bytes.Buffer
	buf.WriteString("\x1b[H")
	for i, row := range rows {
		if i > 0 {
			buf.WriteString("\r\n")
		}
		line := formatFrameLine(row, layout, spark, rowStyle)
		if rowStyle.color {
			line += colorReset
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

	spark, rowStyle, window, interval := styleFromSettings(sessConfig)
	redraw := func() error {
		width, height := terminalSize()
		growChartsForFrame(session, width, height, window, interval)
		return drawFrame(stdout, session, width, height, spark, rowStyle)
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
