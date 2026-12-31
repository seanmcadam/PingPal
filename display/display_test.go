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

	"github.com/seanmcadam/PingPal/config"
	"github.com/seanmcadam/PingPal/latency"
)

func plainSpark() sparkStyle {
	return sparkStyle{threshold: 100 * time.Millisecond}
}

func plainRow() frameStyle {
	return frameStyle{threshold: 100 * time.Millisecond}
}

func drawTestFrame(w interface{ Write([]byte) (int, error) }, session map[string]*latency.AddressRecord, width, height int) error {
	return drawFrame(w, session, width, height, plainSpark(), plainRow())
}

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
			want: "1.2.3.4 L: timeout AvL: 10.0 ms Loss: 50.0%",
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
			want: "8.8.8.8 L: 30.0 ms AvL: 20.0 ms Loss: 0.0%",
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
			want: "9.9.9.9 L: 30.0 ms AvL: 20.0 ms Loss: 33.3%",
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
			want: "9.9.9.8 L: timeout AvL: 10.0 ms Loss: 66.7%",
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
			want: "4.4.4.4 L: timeout AvL: n/a Loss: 100.0%",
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
			want: "4.4.4.5 L: timeout AvL: n/a Loss: 100.0%",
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
			want: "10.0.0.6 L: error creating ICMP listener: socket: operation not permitted AvL: n/a Loss: 0.0%",
		},
		{
			name:    "probe error is shown on the row",
			address: "10.0.0.3",
			record: &latency.AddressRecord{
				PacketDQ: []latency.PacketRecord{
					{Dropped: true, Err: permErr},
				},
			},
			want: "10.0.0.3 L: error creating ICMP listener: socket: operation not permitted AvL: n/a Loss: 100.0%",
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
			want: "10.0.0.4 L: error creating ICMP listener: socket: operation not permitted AvL: 12.5 ms Loss: 50.0%",
		},
		{
			name:    "long probe errors are truncated",
			address: "10.0.0.5",
			record: &latency.AddressRecord{
				PacketDQ: []latency.PacketRecord{
					{Dropped: true, Err: longErr},
				},
			},
			want: "10.0.0.5 L: error resolving IP address: xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx... AvL: n/a Loss: 100.0%",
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
	colored := "\x1b[31mabc\x1b[0m"
	if got := clipLine(colored, 2); got != "\x1b[31mab\x1b[0m" {
		t.Fatalf("clipLine colored = %q", got)
	}
	if visibleWidth(colored) != 3 {
		t.Fatalf("visibleWidth colored = %d, want 3", visibleWidth(colored))
	}
	if got := clipLine("\x1b[31m", 4); got != "\x1b[31m" {
		t.Fatalf("clipLine incomplete? got %q", got)
	}
	if got := clipLine("\x1b", 4); got != "\x1b" {
		t.Fatalf("clipLine lone escape = %q", got)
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
	want := "1.1.1.1 L: 12.4 ms AvL: 12.3 ms Loss: 0.0%"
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
	if err := drawTestFrame(&buf, session, 90, 4); err != nil {
		t.Fatalf("drawFrame: %v", err)
	}
	rows := visibleRows(buf.String())
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2: %q", len(rows), buf.String())
	}

	wantOK := "1.1.1.1   L: 12.4 ms AvL: 12.3 ms Loss:   0.0%"
	wantTimeout := "192.0.2.1 L: timeout AvL:     n/a Loss: 100.0%"
	if !strings.HasPrefix(rows[0], wantOK) {
		t.Fatalf("success row = %q, want prefix %q", rows[0], wantOK)
	}
	if !strings.HasPrefix(rows[1], wantTimeout) {
		t.Fatalf("timeout row = %q, want prefix %q", rows[1], wantTimeout)
	}

	statsWidth := visibleWidth(wantTimeout)
	if n := visibleWidth(wantOK); n > statsWidth {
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
	if err := drawTestFrame(&buf, session, 20, 2); err != nil {
		t.Fatalf("drawFrame: %v", err)
	}
	got := buf.String()
	rows := visibleRows(got)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2: %q", len(rows), got)
	}
	if visibleWidth(rows[0]) > 20 || visibleWidth(rows[1]) > 20 {
		t.Fatalf("row wider than terminal: %q", rows)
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
	if err := drawTestFrame(&buf, session, 80, 4); err != nil {
		t.Fatalf("drawFrame: %v", err)
	}
	got := buf.String()
	if !strings.HasPrefix(got, "\x1b[H") {
		t.Fatalf("missing home: %q", got)
	}
	if !strings.HasSuffix(got, "\x1b[J") {
		t.Fatalf("partial frame did not clear below: %q", got)
	}
	rows := visibleRows(got)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2: %q", len(rows), got)
	}
	if !strings.HasPrefix(rows[0], "1.1.1.1") {
		t.Fatalf("first row = %q", rows[0])
	}
	if !strings.Contains(rows[1], "timeout") {
		t.Fatalf("second row = %q", rows[1])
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
	if err := drawTestFrame(&buf, session, 80, 2); err != nil {
		t.Fatalf("drawFrame: %v", err)
	}
	got := buf.String()
	rows := visibleRows(got)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2: %q", len(rows), got)
	}
	layout := measureLayout(collectFrameRows(session, 2), 80)
	if layout.sparkW <= 0 {
		t.Fatal("expected a positive sparkline width")
	}
	successSpark := renderSparkline(ok.Samples.Snapshot(), layout.sparkW, 0, plainSpark())
	dropSpark := renderSparkline(drop.Samples.Snapshot(), layout.sparkW, 0, plainSpark())
	if !strings.Contains(rows[0], successSpark) {
		t.Fatalf("drawFrame missing success sparkline %q in %q", successSpark, rows[0])
	}
	if !strings.Contains(rows[1], dropSpark) {
		t.Fatalf("drawFrame missing drop sparkline %q in %q", dropSpark, rows[1])
	}
	if visibleWidth(rows[0]) != 80 || visibleWidth(rows[1]) != 80 {
		t.Fatalf("rows did not fill width 80: %d %d", visibleWidth(rows[0]), visibleWidth(rows[1]))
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

	host := latency.NewAddressRecord(6)
	host.PacketDQ = []latency.PacketRecord{{Latency: 12.3}}
	host.Samples.Push(latency.Sample{RTT: 12300 * time.Microsecond})

	session := map[string]*latency.AddressRecord{
		"1.1.1.1":         short,
		"192.168.100.200": long,
		"example.com":     host,
	}

	var buf strings.Builder
	if err := drawTestFrame(&buf, session, 120, 4); err != nil {
		t.Fatalf("drawFrame: %v", err)
	}
	rows := visibleRows(buf.String())
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3: %q", len(rows), buf.String())
	}

	layout := measureLayout(collectFrameRows(session, 4), 120)
	if layout.sparkW <= 0 {
		t.Fatal("expected a positive sparkline width")
	}

	var starts []int
	for _, row := range rows {
		if visibleWidth(row) != 120 {
			t.Fatalf("row %q width %d, want 120", row, visibleWidth(row))
		}
		runes := []rune(row)
		if runes[layout.statsWidth] != ' ' {
			t.Fatalf("row %q missing pad before sparkline", row)
		}
		starts = append(starts, layout.statsWidth+1)
		spark := string(runes[layout.statsWidth+1 : layout.statsWidth+1+layout.sparkW])
		if visibleWidth(spark) != layout.sparkW {
			t.Fatalf("sparkline %q width %d, want %d", spark, visibleWidth(spark), layout.sparkW)
		}
		if !strings.Contains(row, " L: ") || !strings.Contains(row, " AvL: ") || !strings.Contains(row, " Loss: ") {
			t.Fatalf("row missing short labels: %q", row)
		}
		if visibleWidth(row[:strings.Index(row, " L: ")]) != layout.addrWidth {
			t.Fatalf("target column width drifted in %q", row)
		}
	}
	if starts[0] != starts[1] || starts[1] != starts[2] {
		t.Fatalf("sparkline starts = %v, want the same column", starts)
	}

	lCols := make([]int, len(rows))
	avlCols := make([]int, len(rows))
	lossCols := make([]int, len(rows))
	for i, row := range rows {
		lCols[i] = strings.Index(row, " L: ")
		avlCols[i] = strings.Index(row, " AvL: ")
		lossCols[i] = strings.Index(row, " Loss: ")
	}
	if lCols[0] != lCols[1] || lCols[1] != lCols[2] {
		t.Fatalf("L columns = %v, want aligned", lCols)
	}
	if avlCols[0] != avlCols[1] || avlCols[1] != avlCols[2] {
		t.Fatalf("AvL columns = %v, want aligned", avlCols)
	}
	if lossCols[0] != lossCols[1] || lossCols[1] != lossCols[2] {
		t.Fatalf("Loss columns = %v, want aligned", lossCols)
	}

	var narrow strings.Builder
	if err := drawTestFrame(&narrow, session, layout.statsWidth, 4); err != nil {
		t.Fatalf("narrow drawFrame: %v", err)
	}
	narrowRows := visibleRows(narrow.String())
	if len(narrowRows) != 3 {
		t.Fatalf("narrow rows = %d, want 3", len(narrowRows))
	}
	for _, row := range narrowRows {
		if visibleWidth(row) > layout.statsWidth {
			t.Fatalf("narrow row %q wider than stats", row)
		}
		if strings.ContainsAny(row, "▁▂▃▄▅▆▇█×_.-=^#X") && layout.sparkW == 0 {
			// stats-only rows may still contain letters from host names
		}
		if visibleWidth(row) == layout.statsWidth && strings.HasSuffix(row, " ") {
			t.Fatalf("narrow row unexpectedly padded into a chart: %q", row)
		}
	}
}

func TestDrawFrameExpandsLatencyColumnForLongErrors(t *testing.T) {
	errRec := latency.NewAddressRecord(2)
	errRec.PacketDQ = []latency.PacketRecord{{Dropped: true, Err: errors.New("socket down")}}
	ok := latency.NewAddressRecord(2)
	ok.PacketDQ = []latency.PacketRecord{{Latency: 9.5}}
	session := map[string]*latency.AddressRecord{
		"1.1.1.1": ok,
		"8.8.8.8": errRec,
	}
	layout := measureLayout(collectFrameRows(session, 4), 120)
	if layout.lWidth < visibleWidth("socket down") {
		t.Fatalf("lWidth = %d, want at least %d", layout.lWidth, visibleWidth("socket down"))
	}
	var buf strings.Builder
	if err := drawTestFrame(&buf, session, 120, 4); err != nil {
		t.Fatalf("drawFrame: %v", err)
	}
	rows := visibleRows(buf.String())
	if strings.Index(rows[0], " AvL: ") != strings.Index(rows[1], " AvL: ") {
		t.Fatalf("AvL columns drifted with a long error: %q", rows)
	}
}

func TestDrawFrameSparklineUsesRemainingColumns(t *testing.T) {
	rec := latency.NewAddressRecord(4)
	rec.PacketDQ = []latency.PacketRecord{{Latency: 12.3}}
	rec.Samples.Push(latency.Sample{RTT: 12300 * time.Microsecond})
	session := map[string]*latency.AddressRecord{"1.1.1.1": rec}

	for _, width := range []int{80, 60, 50} {
		var buf strings.Builder
		if err := drawTestFrame(&buf, session, width, 4); err != nil {
			t.Fatalf("drawFrame width %d: %v", width, err)
		}
		rows := visibleRows(buf.String())
		if len(rows) != 1 {
			t.Fatalf("width %d rows = %d", width, len(rows))
		}
		layout := measureLayout(collectFrameRows(session, 4), width)
		if layout.sparkW != width-layout.statsWidth-1 {
			t.Fatalf("width %d sparkW = %d, want remaining columns", width, layout.sparkW)
		}
		if layout.sparkW > 0 && visibleWidth(rows[0]) != width {
			t.Fatalf("width %d row width = %d, want full terminal", width, visibleWidth(rows[0]))
		}
	}

	layout := measureLayout(collectFrameRows(session, 4), 10)
	if layout.sparkW != 0 {
		t.Fatalf("too-narrow sparkW = %d, want 0", layout.sparkW)
	}
	var narrow strings.Builder
	if err := drawTestFrame(&narrow, session, 10, 4); err != nil {
		t.Fatalf("narrow draw: %v", err)
	}
	row := visibleRows(narrow.String())[0]
	if visibleWidth(row) > 10 {
		t.Fatalf("clipped narrow row = %q", row)
	}
}

func TestDrawFrameASCIIAndColorThresholds(t *testing.T) {
	ok := latency.NewAddressRecord(4)
	ok.PacketDQ = []latency.PacketRecord{{Latency: 100.0}}
	ok.Samples.Push(latency.Sample{RTT: 100 * time.Millisecond})

	slow := latency.NewAddressRecord(4)
	slow.PacketDQ = []latency.PacketRecord{{Latency: 100.1}}
	slow.Samples.Push(latency.Sample{RTT: 100100 * time.Microsecond})

	drop := latency.NewAddressRecord(4)
	drop.PacketDQ = []latency.PacketRecord{{Dropped: true}}
	drop.Samples.Push(latency.Sample{Dropped: true})

	session := map[string]*latency.AddressRecord{
		"1.1.1.1":   ok,
		"8.8.8.8":   slow,
		"192.0.2.1": drop,
	}

	var ascii strings.Builder
	if err := drawFrame(&ascii, session, 90, 4, sparkStyle{ascii: true, threshold: 100 * time.Millisecond}, frameStyle{threshold: 100 * time.Millisecond}); err != nil {
		t.Fatalf("ascii draw: %v", err)
	}
	asciiRows := visibleRows(ascii.String())
	if len(asciiRows) != 3 {
		t.Fatalf("ascii rows = %d, want 3: %q", len(asciiRows), ascii.String())
	}
	if !strings.Contains(asciiRows[1], "X") || !strings.Contains(asciiRows[1], "192.0.2.1") {
		t.Fatalf("ascii drop row missing X: %q", asciiRows[1])
	}
	if strings.Contains(ascii.String(), "×") || strings.Contains(ascii.String(), "█") {
		t.Fatalf("ascii frame used UTF-8 glyphs: %q", ascii.String())
	}

	var colored strings.Builder
	style := sparkStyle{color: true, threshold: 100 * time.Millisecond}
	rowStyle := frameStyle{color: true, threshold: 100 * time.Millisecond}
	if err := drawFrame(&colored, session, 90, 4, style, rowStyle); err != nil {
		t.Fatalf("color draw: %v", err)
	}
	got := colored.String()
	rows := visibleRows(got)
	if !strings.Contains(rows[0], "1.1.1.1") || !strings.Contains(rows[0], "\x1b[39m") {
		t.Fatalf("100.0 ms row missing default foreground: %q", rows[0])
	}
	if strings.Contains(rows[0], "\x1b[37m") {
		t.Fatalf("100.0 ms row still used SGR 37: %q", rows[0])
	}
	if strings.Contains(rows[0], "\x1b[33m") {
		t.Fatalf("100.0 ms row used yellow: %q", rows[0])
	}
	if !strings.Contains(rows[1], "192.0.2.1") || !strings.Contains(rows[1], "\x1b[31m") || !strings.Contains(rows[1], "timeout") {
		t.Fatalf("drop row missing red timeout: %q", rows[1])
	}
	if !strings.Contains(rows[2], "8.8.8.8") || !strings.Contains(rows[2], "\x1b[33m") {
		t.Fatalf("100.1 ms row missing yellow: %q", rows[2])
	}
	for _, row := range rows {
		if !strings.HasSuffix(row, "\x1b[0m") {
			t.Fatalf("colored row missing reset: %q", row)
		}
		if visibleWidth(row) != 90 {
			t.Fatalf("colored row visible width = %d, want 90 in %q", visibleWidth(row), row)
		}
	}

	var custom strings.Builder
	if err := drawFrame(&custom, session, 90, 4, sparkStyle{color: true, threshold: 50 * time.Millisecond}, frameStyle{color: true, threshold: 50 * time.Millisecond}); err != nil {
		t.Fatalf("custom threshold draw: %v", err)
	}
	customRows := visibleRows(custom.String())
	if !strings.Contains(customRows[0], "1.1.1.1") || !strings.Contains(customRows[0], "\x1b[33m") {
		t.Fatalf("custom threshold did not mark 100.0 ms yellow: %q", customRows[0])
	}
}

func TestColorEnabled(t *testing.T) {
	origTerm := stdoutIsTerminal
	origEnv := lookupEnv
	t.Cleanup(func() {
		stdoutIsTerminal = origTerm
		lookupEnv = origEnv
	})
	_ = origTerm()

	env := map[string]string{}
	lookupEnv = func(key string) (string, bool) {
		v, ok := env[key]
		return v, ok
	}
	stdoutIsTerminal = func() bool { return true }

	env["TERM"] = "xterm"
	if !colorEnabled() {
		t.Fatal("expected color on a TTY with TERM=xterm")
	}

	stdoutIsTerminal = func() bool { return false }
	if colorEnabled() {
		t.Fatal("non-TTY should disable color")
	}

	stdoutIsTerminal = func() bool { return true }
	env["TERM"] = "dumb"
	if colorEnabled() {
		t.Fatal("TERM=dumb should disable color")
	}

	env["TERM"] = "xterm"
	env["NO_COLOR"] = "1"
	if colorEnabled() {
		t.Fatal("NO_COLOR should disable color")
	}

	delete(env, "NO_COLOR")
	delete(env, "TERM")
	if colorEnabled() {
		t.Fatal("unset TERM should disable color")
	}

	env["TERM"] = ""
	if colorEnabled() {
		t.Fatal("empty TERM should disable color")
	}
}

func TestGrowChartsForFrameOnResize(t *testing.T) {
	rec := latency.NewAddressRecord(4)
	rec.PacketDQ = []latency.PacketRecord{{Latency: 12.3}}
	for i := 0; i < 4; i++ {
		rec.Samples.Push(latency.Sample{RTT: time.Duration(i+1) * time.Millisecond})
	}
	session := map[string]*latency.AddressRecord{"1.1.1.1": rec}

	growChartsForFrame(session, 80, 4, 4*time.Second, time.Second)
	wide := rec.Samples.Cap()
	if wide <= 4 {
		t.Fatalf("wide chart cap = %d, want growth past window/interval 4", wide)
	}
	if rec.Samples.Len() != 4 {
		t.Fatalf("grow dropped samples: len = %d", rec.Samples.Len())
	}

	growChartsForFrame(session, 40, 4, 4*time.Second, time.Second)
	if rec.Samples.Cap() != wide {
		t.Fatalf("narrow resize shrank cap from %d to %d", wide, rec.Samples.Cap())
	}

	growChartsForFrame(map[string]*latency.AddressRecord{"nil": nil, "empty": {}}, 80, 4, 4*time.Second, time.Second)
	growChartsForFrame(session, 120, 4, 4*time.Second, time.Second)
	if rec.Samples.Cap() <= wide {
		t.Fatalf("wider resize cap = %d, want > %d", rec.Samples.Cap(), wide)
	}
	snap := rec.Samples.Snapshot()
	if len(snap) != 4 || snap[0].RTT != time.Millisecond {
		t.Fatalf("resize lost samples: %+v", snap)
	}
}

func TestSnapshotChartAndPadHelpers(t *testing.T) {
	if stats, ok, samples := snapshotRow(nil); ok || stats.latest != "" || samples != nil {
		t.Fatalf("nil snapshotRow = %+v %v %v", stats, ok, samples)
	}
	if got := padRight("ab", 4); got != "ab  " {
		t.Fatalf("padRight = %q", got)
	}
	if got := padRight("abcd", 2); got != "abcd" {
		t.Fatalf("padRight longer = %q", got)
	}
	if got := padRight("\x1b[31mab\x1b[0m", 4); visibleWidth(got) != 4 {
		t.Fatalf("padRight colored visible = %d", visibleWidth(got))
	}
	if got := padLeft("ab", 4); got != "  ab" {
		t.Fatalf("padLeft = %q", got)
	}
	if got := padLeft("abcd", 2); got != "abcd" {
		t.Fatalf("padLeft longer = %q", got)
	}
	if got := frameSparkWidth(10, 10); got != 0 {
		t.Fatalf("no remaining width = %d", got)
	}
	if got := frameSparkWidth(10, 11); got != 0 {
		t.Fatalf("only separator remaining = %d", got)
	}
	if got := frameSparkWidth(10, 80); got != 69 {
		t.Fatalf("remaining spark width = %d, want 69", got)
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
			if i%20 == 0 {
				rec.Samples.Grow(8 + i/20)
			}
		}
	}()
	for i := 0; i < 200; i++ {
		var buf strings.Builder
		if err := drawTestFrame(&buf, session, 80, 4); err != nil {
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
	err := drawTestFrame(errWriter{}, map[string]*latency.AddressRecord{"1.1.1.1": {}}, 80, 4)
	if err == nil {
		t.Fatal("expected write error")
	}
}

func TestDrawFrameNegativeHeightClearsScreen(t *testing.T) {
	var buf strings.Builder
	if err := drawTestFrame(&buf, map[string]*latency.AddressRecord{"1.1.1.1": {}}, 80, -3); err != nil {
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
	if err := drawTestFrame(&buf, session, 0, 0); err != nil {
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

func TestStyleFromSettingsDefaultsAndOverrides(t *testing.T) {
	spark, row, window, interval := styleFromSettings(&config.SessionSettings{})
	if spark.threshold != 100*time.Millisecond || window != 2*time.Minute || interval != 5*time.Second {
		t.Fatalf("zero settings defaults = %s %s %s", spark.threshold, window, interval)
	}
	spark, row, window, interval = styleFromSettings(nil)
	if spark.threshold != 100*time.Millisecond || row.threshold != 100*time.Millisecond {
		t.Fatalf("nil settings threshold = %s %s", spark.threshold, row.threshold)
	}
	if window != 2*time.Minute || interval != 5*time.Second {
		t.Fatalf("nil settings window/interval = %s %s", window, interval)
	}

	spark, row, window, interval = styleFromSettings(&config.SessionSettings{
		ChartASCII:            true,
		Threshold:             25 * time.Millisecond,
		ChartWindow:           30 * time.Second,
		LatencyCheckIntervalS: 2,
	})
	if !spark.ascii {
		t.Fatal("ascii setting was not applied")
	}
	if spark.threshold != 25*time.Millisecond || row.threshold != 25*time.Millisecond {
		t.Fatalf("threshold = %s, want 25ms", spark.threshold)
	}
	if window != 30*time.Second || interval != 2*time.Second {
		t.Fatalf("window/interval = %s %s", window, interval)
	}
}
