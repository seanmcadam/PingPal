package display

import (
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/seanmcadam/PingPal/latency"
)

func TestGenOutputStringUsesWindowPercentageAndAverage(t *testing.T) {
	timeoutErr := fmt.Errorf("error receiving ICMP reply: %w", os.ErrDeadlineExceeded)
	permErr := errors.New("error creating ICMP listener: socket: operation not permitted")
	longErr := errors.New("error resolving IP address: " + strings.Repeat("x", 80))

	tests := []struct {
		name    string
		address string
		record  *latency.AddressRecord
		want    string
	}{
		{
			name:    "trailing drop shows timeout and keeps the successful average",
			address: "1.2.3.4",
			record: &latency.AddressRecord{
				PacketDQ: []latency.PacketRecord{
					{Latency: 10},
					{Dropped: true, Err: timeoutErr},
				},
			},
			want: "1.2.3.4 Latency: timeout Avg Latency: 10.0 ms Loss: 50.0%",
		},
		{
			name:    "average covers replies in the window",
			address: "8.8.8.8",
			record: &latency.AddressRecord{
				PacketDQ: []latency.PacketRecord{
					{Latency: 10},
					{Latency: 20},
					{Latency: 30},
				},
			},
			want: "8.8.8.8 Latency: 30.0 ms Avg Latency: 20.0 ms Loss: 0.0%",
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
			want: "9.9.9.9 Latency: 30.0 ms Avg Latency: 20.0 ms Loss: 33.3%",
		},
		{
			name:    "two thirds loss rounds to one decimal",
			address: "9.9.9.8",
			record: &latency.AddressRecord{
				PacketDQ: []latency.PacketRecord{
					{Latency: 10},
					{Dropped: true},
					{Dropped: true},
				},
			},
			want: "9.9.9.8 Latency: timeout Avg Latency: 10.0 ms Loss: 66.7%",
		},
		{
			name:    "every retained packet dropped",
			address: "4.4.4.4",
			record: &latency.AddressRecord{
				PacketDQ: []latency.PacketRecord{
					{Dropped: true, Err: timeoutErr},
					{Dropped: true, Err: timeoutErr},
				},
			},
			want: "4.4.4.4 Latency: timeout Avg Latency: n/a Loss: 100.0%",
		},
		{
			name:    "all dropped without stored errors still reports timeout",
			address: "4.4.4.5",
			record: &latency.AddressRecord{
				PacketDQ: []latency.PacketRecord{
					{Dropped: true},
					{Dropped: true},
				},
			},
			want: "4.4.4.5 Latency: timeout Avg Latency: n/a Loss: 100.0%",
		},
		{
			name:    "empty window with no records yet",
			address: "10.0.0.1",
			record:  &latency.AddressRecord{},
			want:    "10.0.0.1",
		},
		{
			name:    "failed sends are not samples",
			address: "10.0.0.2",
			record: &latency.AddressRecord{
				PacketDQ: []latency.PacketRecord{
					{Latency: 0},
				},
			},
			want: "10.0.0.2",
		},
		{
			name:    "error without drop flag still reports the probe error",
			address: "10.0.0.6",
			record: &latency.AddressRecord{
				PacketDQ: []latency.PacketRecord{
					{Err: permErr},
				},
			},
			want: "10.0.0.6 Latency: error creating ICMP listener: socket: operation not permitted Avg Latency: n/a Loss: 0.0%",
		},
		{
			name:    "probe error is shown on the row",
			address: "10.0.0.3",
			record: &latency.AddressRecord{
				PacketDQ: []latency.PacketRecord{
					{Dropped: true, Err: permErr},
				},
			},
			want: "10.0.0.3 Latency: error creating ICMP listener: socket: operation not permitted Avg Latency: n/a Loss: 100.0%",
		},
		{
			name:    "latest probe error replaces a prior success",
			address: "10.0.0.4",
			record: &latency.AddressRecord{
				PacketDQ: []latency.PacketRecord{
					{Latency: 12.5},
					{Dropped: true, Err: permErr},
				},
			},
			want: "10.0.0.4 Latency: error creating ICMP listener: socket: operation not permitted Avg Latency: 12.5 ms Loss: 50.0%",
		},
		{
			name:    "long probe errors are truncated",
			address: "10.0.0.5",
			record: &latency.AddressRecord{
				PacketDQ: []latency.PacketRecord{
					{Dropped: true, Err: longErr},
				},
			},
			want: "10.0.0.5 Latency: error resolving IP address: xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx... Avg Latency: n/a Loss: 100.0%",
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

func TestCompactErrAndClipLine(t *testing.T) {
	if got := compactErr(errors.New("short")); got != "short" {
		t.Fatalf("compactErr short = %q", got)
	}
	if got := clipLine("abcdef", 4); got != "abcd" {
		t.Fatalf("clipLine = %q, want abcd", got)
	}
	if got := clipLine("ab", 4); got != "ab" {
		t.Fatalf("clipLine short = %q", got)
	}
	if got := clipLine("abc", 0); got != "" {
		t.Fatalf("clipLine zero width = %q", got)
	}
}

func TestGenOutputStringFormatsLatencyWithOneDecimal(t *testing.T) {
	record := &latency.AddressRecord{
		PacketDQ: []latency.PacketRecord{
			{Latency: 12.349},
			{Latency: 12.35},
		},
	}
	got := GenOutputString("1.1.1.1", record)
	want := "1.1.1.1 Latency: 12.4 ms Avg Latency: 12.3 ms Loss: 0.0%"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestDrawFrameShowsFormattedLatencyRow(t *testing.T) {
	ok := latency.NewAddressRecord(4)
	ok.PacketDQ = []latency.PacketRecord{{Latency: 12.349}, {Latency: 12.35}}
	ok.Samples.Push(latency.Sample{RTT: 12349 * time.Microsecond})
	ok.Samples.Push(latency.Sample{RTT: 12350 * time.Microsecond})

	timeout := latency.NewAddressRecord(4)
	timeout.PacketDQ = []latency.PacketRecord{{Dropped: true}}
	timeout.Samples.Push(latency.Sample{Dropped: true})

	session := map[string]*latency.AddressRecord{
		"1.1.1.1":   ok,
		"192.0.2.1": timeout,
	}

	var buf strings.Builder
	if err := drawFrame(&buf, session, 90, 4); err != nil {
		t.Fatalf("drawFrame: %v", err)
	}
	rows := visibleRows(buf.String())
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2: %q", len(rows), buf.String())
	}

	wantOK := "1.1.1.1 Latency: 12.4 ms Avg Latency: 12.3 ms Loss: 0.0%"
	wantTimeout := "192.0.2.1 Latency: timeout Avg Latency: n/a Loss: 100.0%"
	if !strings.HasPrefix(rows[0], wantOK) {
		t.Fatalf("success row = %q, want prefix %q", rows[0], wantOK)
	}
	if !strings.HasPrefix(rows[1], wantTimeout) {
		t.Fatalf("timeout row = %q, want prefix %q", rows[1], wantTimeout)
	}

	statsWidth := len([]rune(wantTimeout))
	if n := len([]rune(wantOK)); n > statsWidth {
		statsWidth = n
	}
	if []rune(rows[0])[statsWidth] != ' ' || []rune(rows[1])[statsWidth] != ' ' {
		t.Fatalf("formatted rows lost sparkline padding: %q", rows)
	}
}

func TestDrawFrameFullScreenOmitsTrailingNewline(t *testing.T) {
	session := map[string]*latency.AddressRecord{
		"9.9.9.9": {
			PacketDQ: []latency.PacketRecord{{Latency: 12.5}},
		},
		"1.1.1.1": {},
		"8.8.8.8": {
			PacketDQ: []latency.PacketRecord{{Dropped: true}},
		},
	}

	var buf strings.Builder
	if err := drawFrame(&buf, session, 20, 2); err != nil {
		t.Fatalf("drawFrame: %v", err)
	}
	got := buf.String()
	want := "\x1b[H" +
		clipLine(GenOutputString("1.1.1.1", session["1.1.1.1"]), 20) + "\x1b[K\r\n" +
		clipLine(GenOutputString("8.8.8.8", session["8.8.8.8"]), 20) + "\x1b[K"
	if got != want {
		t.Fatalf("drawFrame =\n%q\nwant\n%q", got, want)
	}
	if strings.Contains(got, "9.9.9.9") {
		t.Fatalf("drawFrame included a row past the terminal height: %q", got)
	}
	if strings.HasSuffix(got, "\r\n") {
		t.Fatalf("full-screen frame ended with \\r\\n: %q", got)
	}
	if strings.Contains(got, "\x1b[J") {
		t.Fatalf("full-screen frame cleared below the last row: %q", got)
	}
}

func TestDrawFramePartialScreenClearsRowsBelow(t *testing.T) {
	session := map[string]*latency.AddressRecord{
		"1.1.1.1": {},
		"8.8.8.8": {
			PacketDQ: []latency.PacketRecord{{Dropped: true}},
		},
	}

	var buf strings.Builder
	if err := drawFrame(&buf, session, 40, 4); err != nil {
		t.Fatalf("drawFrame: %v", err)
	}
	got := buf.String()
	want := "\x1b[H" +
		clipLine(GenOutputString("1.1.1.1", session["1.1.1.1"]), 40) + "\x1b[K\r\n" +
		clipLine(GenOutputString("8.8.8.8", session["8.8.8.8"]), 40) + "\x1b[K\r\n" +
		"\x1b[J"
	if got != want {
		t.Fatalf("drawFrame =\n%q\nwant\n%q", got, want)
	}
}

func TestDrawFrameShowsSparklineAndOmitsTrailingNewlineWhenFull(t *testing.T) {
	ok := latency.NewAddressRecord(6)
	ok.PacketDQ = []latency.PacketRecord{{Latency: 10}, {Latency: 20}, {Latency: 30}}
	ok.Samples.Push(latency.Sample{RTT: 10 * time.Millisecond})
	ok.Samples.Push(latency.Sample{RTT: 20 * time.Millisecond})
	ok.Samples.Push(latency.Sample{RTT: 30 * time.Millisecond})

	drop := latency.NewAddressRecord(6)
	drop.PacketDQ = []latency.PacketRecord{{Dropped: true}, {Dropped: true}}
	drop.Samples.Push(latency.Sample{Dropped: true})
	drop.Samples.Push(latency.Sample{Dropped: true})

	session := map[string]*latency.AddressRecord{
		"1.1.1.1": ok,
		"8.8.8.8": drop,
	}

	var buf strings.Builder
	if err := drawFrame(&buf, session, 80, 2); err != nil {
		t.Fatalf("drawFrame: %v", err)
	}
	got := buf.String()
	statsWidth := len([]rune(GenOutputString("8.8.8.8", session["8.8.8.8"])))
	if n := len([]rune(GenOutputString("1.1.1.1", session["1.1.1.1"]))); n > statsWidth {
		statsWidth = n
	}
	sparkW := frameSparkWidth(statsWidth, 6, 80)
	want := "\x1b[H" +
		clipLine(padRight(GenOutputString("1.1.1.1", session["1.1.1.1"]), statsWidth)+" "+renderSparkline(ok.Samples.Snapshot(), sparkW, 0), 80) + "\x1b[K\r\n" +
		clipLine(padRight(GenOutputString("8.8.8.8", session["8.8.8.8"]), statsWidth)+" "+renderSparkline(drop.Samples.Snapshot(), sparkW, 0), 80) + "\x1b[K"
	if got != want {
		t.Fatalf("drawFrame =\n%q\nwant\n%q", got, want)
	}
	successSpark := renderSparkline(ok.Samples.Snapshot(), 6, 0)
	dropSpark := renderSparkline(drop.Samples.Snapshot(), 6, 0)
	if !strings.Contains(got, successSpark) {
		t.Fatalf("drawFrame missing success sparkline %q in %q", successSpark, got)
	}
	if !strings.Contains(got, dropSpark) {
		t.Fatalf("drawFrame missing drop sparkline %q in %q", dropSpark, got)
	}
	if strings.HasSuffix(got, "\r\n") {
		t.Fatalf("full-screen frame ended with \\r\\n: %q", got)
	}
	if strings.Contains(got, "\x1b[J") {
		t.Fatalf("full-screen frame cleared below the last row: %q", got)
	}
}

func visibleRows(frame string) []string {
	frame = strings.TrimPrefix(frame, "\x1b[H")
	frame = strings.TrimSuffix(frame, "\x1b[J")
	frame = strings.ReplaceAll(frame, "\x1b[K", "")
	frame = strings.TrimSuffix(frame, "\r\n")
	if frame == "" {
		return nil
	}
	return strings.Split(frame, "\r\n")
}

func TestDrawFrameAlignsSparklinesAcrossHosts(t *testing.T) {
	short := latency.NewAddressRecord(6)
	short.PacketDQ = []latency.PacketRecord{{Latency: 1}, {Latency: 2}}
	short.Samples.Push(latency.Sample{RTT: 1 * time.Millisecond})
	short.Samples.Push(latency.Sample{RTT: 2 * time.Millisecond})

	long := latency.NewAddressRecord(6)
	long.PacketDQ = []latency.PacketRecord{{Dropped: true}, {Latency: 40.5}}
	long.Samples.Push(latency.Sample{Dropped: true})
	long.Samples.Push(latency.Sample{RTT: 40500 * time.Microsecond})

	session := map[string]*latency.AddressRecord{
		"1.1.1.1":         short,
		"192.168.100.200": long,
	}

	var buf strings.Builder
	if err := drawFrame(&buf, session, 120, 4); err != nil {
		t.Fatalf("drawFrame: %v", err)
	}
	rows := visibleRows(buf.String())
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2: %q", len(rows), buf.String())
	}

	statsWidth := 0
	for _, addr := range []string{"1.1.1.1", "192.168.100.200"} {
		if n := len([]rune(GenOutputString(addr, session[addr]))); n > statsWidth {
			statsWidth = n
		}
	}
	sparkW := frameSparkWidth(statsWidth, 6, 120)
	if sparkW <= 0 {
		t.Fatal("expected a positive sparkline width")
	}

	var starts []int
	var widths []int
	for _, row := range rows {
		runes := []rune(row)
		if len(runes) < statsWidth+1+sparkW {
			t.Fatalf("row %q shorter than aligned stats+sparkline", row)
		}
		starts = append(starts, statsWidth+1)
		widths = append(widths, sparkW)
		spark := string(runes[statsWidth+1 : statsWidth+1+sparkW])
		if len([]rune(spark)) != sparkW {
			t.Fatalf("sparkline %q width %d, want %d", spark, len([]rune(spark)), sparkW)
		}
		if runes[statsWidth] != ' ' {
			t.Fatalf("row %q missing pad before sparkline", row)
		}
	}
	if starts[0] != starts[1] {
		t.Fatalf("sparkline starts = %v, want the same column", starts)
	}
	if widths[0] != widths[1] {
		t.Fatalf("sparkline widths = %v, want equal widths", widths)
	}

	var narrow strings.Builder
	if err := drawFrame(&narrow, session, statsWidth, 4); err != nil {
		t.Fatalf("narrow drawFrame: %v", err)
	}
	narrowRows := visibleRows(narrow.String())
	wantNarrow := []string{
		clipLine(GenOutputString("1.1.1.1", session["1.1.1.1"]), statsWidth),
		clipLine(GenOutputString("192.168.100.200", session["192.168.100.200"]), statsWidth),
	}
	if !slices.Equal(narrowRows, wantNarrow) {
		t.Fatalf("narrow rows = %q, want stats only %q", narrowRows, wantNarrow)
	}
}

func TestSnapshotChartAndPadHelpers(t *testing.T) {
	if samples, cap := snapshotChart(nil); samples != nil || cap != 0 {
		t.Fatalf("nil record snapshot = %v, %d", samples, cap)
	}
	if samples, cap := snapshotChart(&latency.AddressRecord{}); samples != nil || cap != 0 {
		t.Fatalf("record without ring snapshot = %v, %d", samples, cap)
	}
	if got := padRight("ab", 4); got != "ab  " {
		t.Fatalf("padRight = %q", got)
	}
	if got := padRight("abcd", 2); got != "abcd" {
		t.Fatalf("padRight longer = %q", got)
	}
	if got := frameSparkWidth(10, 0, 80); got != 0 {
		t.Fatalf("zero cap spark width = %d", got)
	}
	if got := frameSparkWidth(10, 6, 10); got != 0 {
		t.Fatalf("no remaining width = %d", got)
	}
	if got := frameSparkWidth(10, 6, 80); got != 6 {
		t.Fatalf("capped spark width = %d, want 6", got)
	}
	if got := frameSparkWidth(10, 20, 16); got != 5 {
		t.Fatalf("remaining spark width = %d, want 5", got)
	}
}

func TestDrawFrameConcurrentProbeWrites(t *testing.T) {
	rec := latency.NewAddressRecord(8)
	session := map[string]*latency.AddressRecord{"1.1.1.1": rec}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			rec.Lock.Lock()
			rec.PacketDQ = append(rec.PacketDQ, latency.PacketRecord{Latency: float64(i%9) + 1})
			rec.Lock.Unlock()
			rec.Samples.Push(latency.Sample{RTT: time.Duration(i%9+1) * time.Millisecond})
		}
	}()
	for i := 0; i < 200; i++ {
		var buf strings.Builder
		if err := drawFrame(&buf, session, 80, 4); err != nil {
			t.Fatalf("drawFrame: %v", err)
		}
	}
	<-done
}

func TestProbeStatusAndTimeoutHelpers(t *testing.T) {
	if got := probeStatus(latency.PacketRecord{}); got != "n/a" {
		t.Fatalf("probeStatus empty = %q, want n/a", got)
	}
	if isTimeoutErr(nil) {
		t.Fatal("nil error reported as timeout")
	}
	if !isTimeoutErr(timeoutOnlyError{}) {
		t.Fatal("Timeout() error was not treated as timeout")
	}
	if !isTimeoutErr(netTimeoutError{}) {
		t.Fatal("net.Error timeout was not treated as timeout")
	}
	if isTimeoutErr(errors.New("plain")) {
		t.Fatal("plain error reported as timeout")
	}
	if got := clipLine("abc", -1); got != "" {
		t.Fatalf("clipLine negative width = %q", got)
	}
}

type timeoutOnlyError struct{}

func (timeoutOnlyError) Error() string { return "slow" }
func (timeoutOnlyError) Timeout() bool { return true }

type netTimeoutError struct{}

func (netTimeoutError) Error() string   { return "i/o timeout" }
func (netTimeoutError) Timeout() bool   { return true }
func (netTimeoutError) Temporary() bool { return true }

var _ net.Error = netTimeoutError{}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestDrawFrameWriteError(t *testing.T) {
	err := drawFrame(errWriter{}, map[string]*latency.AddressRecord{"1.1.1.1": {}}, 80, 4)
	if err == nil {
		t.Fatal("expected write error")
	}
}

func TestDrawFrameNegativeHeightClearsScreen(t *testing.T) {
	var buf strings.Builder
	if err := drawFrame(&buf, map[string]*latency.AddressRecord{"1.1.1.1": {}}, 80, -3); err != nil {
		t.Fatalf("drawFrame: %v", err)
	}
	if got, want := buf.String(), "\x1b[H\x1b[J"; got != want {
		t.Fatalf("drawFrame = %q, want %q", got, want)
	}
}

func TestDrawFrameZeroSizeClearsScreen(t *testing.T) {
	session := map[string]*latency.AddressRecord{
		"1.1.1.1": {},
	}
	var buf strings.Builder
	if err := drawFrame(&buf, session, 0, 0); err != nil {
		t.Fatalf("drawFrame: %v", err)
	}
	if got, want := buf.String(), "\x1b[H\x1b[J"; got != want {
		t.Fatalf("drawFrame = %q, want %q", got, want)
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
