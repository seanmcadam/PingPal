package display

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/seanmcadam/PingPal/config"
	"github.com/seanmcadam/PingPal/latency"
	"golang.org/x/term"
)

func stubScreen(t *testing.T, stdin *os.File, stdout io.Writer) {
	t.Helper()
	origMakeRaw := termMakeRaw
	origRestore := termRestore
	origSize := termGetSize
	origStdin := screenStdin
	origStdout := screenStdout
	origPipe := openWakePipe
	t.Cleanup(func() {
		termMakeRaw = origMakeRaw
		termRestore = origRestore
		termGetSize = origSize
		screenStdin = origStdin
		screenStdout = origStdout
		openWakePipe = origPipe
	})
	termMakeRaw = func(int) (*term.State, error) { return nil, nil }
	termRestore = func(int, *term.State) error { return nil }
	termGetSize = func(int) (int, int, error) { return 80, 24, nil }
	if stdin != nil {
		screenStdin = func() *os.File { return stdin }
	}
	if stdout != nil {
		screenStdout = func() io.Writer { return stdout }
	}
}

func TestDefaultScreenIOHelpers(t *testing.T) {
	if screenStdin() != os.Stdin {
		t.Fatal("screenStdin did not return os.Stdin")
	}
	if screenStdout() != os.Stdout {
		t.Fatal("screenStdout did not return os.Stdout")
	}
}

func TestTerminalSizeFallbackAndLiveValues(t *testing.T) {
	orig := termGetSize
	t.Cleanup(func() { termGetSize = orig })

	termGetSize = func(int) (int, int, error) { return 0, 0, errors.New("no tty") }
	if w, h := terminalSize(); w != 80 || h != 24 {
		t.Fatalf("fallback size = %dx%d, want 80x24", w, h)
	}
	termGetSize = func(int) (int, int, error) { return 0, 10, nil }
	if w, h := terminalSize(); w != 80 || h != 24 {
		t.Fatalf("zero width fallback = %dx%d, want 80x24", w, h)
	}
	termGetSize = func(int) (int, int, error) { return 100, 40, nil }
	if w, h := terminalSize(); w != 100 || h != 40 {
		t.Fatalf("live size = %dx%d, want 100x40", w, h)
	}
}

func TestRestoreTerminalWritesLeaveSequence(t *testing.T) {
	orig := termRestore
	t.Cleanup(func() { termRestore = orig })
	called := false
	termRestore = func(int, *term.State) error {
		called = true
		return nil
	}

	var buf bytes.Buffer
	restoreTerminal(0, nil, &buf)
	if buf.String() != leaveScreen {
		t.Fatalf("leave sequence = %q", buf.String())
	}
	if called {
		t.Fatal("nil state should not restore")
	}

	restoreTerminal(1, &term.State{}, &buf)
	if !called {
		t.Fatal("non-nil state did not restore")
	}
}

func TestReadKeysDeliversByteAndStopsOnCancel(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer r.Close()
	defer w.Close()

	ctx, cancel := context.WithCancel(context.Background())
	keys := make(chan byte, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		readKeys(ctx, int(r.Fd()), keys)
	}()

	if _, err := w.Write([]byte{'q'}); err != nil {
		t.Fatalf("write key: %v", err)
	}
	select {
	case got := <-keys:
		if got != 'q' {
			t.Fatalf("key = %q, want q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for key")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("readKeys did not stop after cancel")
	}
}

func TestReadKeysCancelWhileSendBlocked(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer r.Close()
	defer w.Close()

	ctx, cancel := context.WithCancel(context.Background())
	keys := make(chan byte) // unbuffered so the send blocks
	done := make(chan struct{})
	go func() {
		defer close(done)
		readKeys(ctx, int(r.Fd()), keys)
	}()
	if _, err := w.Write([]byte{'z'}); err != nil {
		t.Fatalf("write key: %v", err)
	}
	time.Sleep(150 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("readKeys did not stop while a key send was blocked")
	}
}

func TestReadKeysStopsOnPollNval(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		readKeys(ctx, 99999, make(chan byte, 1))
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("readKeys did not stop on POLLNVAL")
	}
}

func TestReadKeysStopsOnReadError(t *testing.T) {
	dir, err := os.Open(".")
	if err != nil {
		t.Fatalf("open .: %v", err)
	}
	defer dir.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		readKeys(ctx, int(dir.Fd()), make(chan byte, 1))
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		cancel()
		t.Fatal("readKeys did not stop after a directory read error")
	}
}

func TestReadKeysPipeFailureReturns(t *testing.T) {
	orig := openWakePipe
	t.Cleanup(func() { openWakePipe = orig })
	openWakePipe = func() (*os.File, *os.File, error) {
		return nil, nil, errors.New("pipe failed")
	}
	readKeys(context.Background(), 0, make(chan byte, 1))
}

func TestReadKeysAlreadyCanceled(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer r.Close()
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		readKeys(ctx, int(r.Fd()), make(chan byte, 1))
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("readKeys did not return for canceled context")
	}
}

func TestUpdateScreenMakeRawError(t *testing.T) {
	stubScreen(t, nil, io.Discard)
	termMakeRaw = func(int) (*term.State, error) { return nil, errors.New("raw failed") }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := UpdateScreen(ctx, cancel, map[string]*latency.AddressRecord{}, &config.SessionSettings{DisplayRefreshTimeS: 1})
	if err == nil || !strings.Contains(err.Error(), "enable raw terminal") {
		t.Fatalf("error = %v, want raw terminal failure", err)
	}
}

func TestUpdateScreenEnterScreenWriteError(t *testing.T) {
	stubScreen(t, nil, errWriter{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := UpdateScreen(ctx, cancel, map[string]*latency.AddressRecord{}, &config.SessionSettings{DisplayRefreshTimeS: 1})
	if err == nil || !strings.Contains(err.Error(), "enter alternate screen") {
		t.Fatalf("error = %v, want alternate screen failure", err)
	}
}

type notifyWriter struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	wrote chan struct{}
	once  sync.Once
}

func (w *notifyWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.buf.Write(p)
	w.once.Do(func() { close(w.wrote) })
	return n, err
}

func (w *notifyWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func TestUpdateScreenHandlesKeysResizeAndCancel(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer r.Close()
	defer w.Close()

	out := &notifyWriter{wrote: make(chan struct{})}
	stubScreen(t, r, out)

	session := map[string]*latency.AddressRecord{
		"1.1.1.1": latency.NewAddressRecord(4),
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- UpdateScreen(ctx, cancel, session, &config.SessionSettings{DisplayRefreshTimeS: 1})
	}()

	select {
	case <-out.wrote:
	case <-time.After(2 * time.Second):
		t.Fatal("UpdateScreen did not draw")
	}

	if _, err := w.Write([]byte{'x'}); err != nil {
		t.Fatalf("write ignored key: %v", err)
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGWINCH); err != nil {
		t.Fatalf("SIGWINCH: %v", err)
	}

	time.Sleep(1100 * time.Millisecond)

	if _, err := w.Write([]byte{'q'}); err != nil {
		t.Fatalf("write quit: %v", err)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("UpdateScreen: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("UpdateScreen did not quit")
	}
	if !strings.Contains(out.String(), "1.1.1.1") {
		t.Fatalf("screen output = %q, want host row", out.String())
	}
}

func TestUpdateScreenCtrlCAndContextCancel(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer r.Close()
	defer w.Close()
	out := &notifyWriter{wrote: make(chan struct{})}
	stubScreen(t, r, out)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- UpdateScreen(ctx, cancel, map[string]*latency.AddressRecord{"8.8.8.8": {}}, &config.SessionSettings{DisplayRefreshTimeS: 1})
	}()
	select {
	case <-out.wrote:
	case <-time.After(2 * time.Second):
		t.Fatal("UpdateScreen did not draw")
	}
	if _, err := w.Write([]byte{0x03}); err != nil {
		t.Fatalf("write ctrl-c: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("UpdateScreen: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("UpdateScreen did not quit on Ctrl-C")
	}

	r2, w2, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer r2.Close()
	defer w2.Close()
	out2 := &notifyWriter{wrote: make(chan struct{})}
	stubScreen(t, r2, out2)
	ctx2, cancel2 := context.WithCancel(context.Background())
	done2 := make(chan error, 1)
	go func() {
		done2 <- UpdateScreen(ctx2, cancel2, map[string]*latency.AddressRecord{"9.9.9.9": {}}, &config.SessionSettings{DisplayRefreshTimeS: 1})
	}()
	select {
	case <-out2.wrote:
	case <-time.After(2 * time.Second):
		t.Fatal("UpdateScreen did not draw")
	}
	cancel2()
	select {
	case err := <-done2:
		if err != nil {
			t.Fatalf("UpdateScreen cancel: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("UpdateScreen did not return after context cancel")
	}
}

func TestUpdateScreenResizeAndTickerRedrawErrors(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer r.Close()
	defer w.Close()

	failAfter := &failAfterWriter{n: 2} // enter screen + first draw
	stubScreen(t, r, failAfter)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- UpdateScreen(ctx, cancel, map[string]*latency.AddressRecord{"1.1.1.1": {}}, &config.SessionSettings{DisplayRefreshTimeS: 1})
	}()
	time.Sleep(50 * time.Millisecond)
	if err := syscall.Kill(os.Getpid(), syscall.SIGWINCH); err != nil {
		t.Fatalf("SIGWINCH: %v", err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected resize redraw write error")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("UpdateScreen did not return after resize redraw error")
	}

	r2, w2, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer r2.Close()
	defer w2.Close()
	failTick := &failAfterWriter{n: 2}
	stubScreen(t, r2, failTick)
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	done2 := make(chan error, 1)
	go func() {
		done2 <- UpdateScreen(ctx2, cancel2, map[string]*latency.AddressRecord{"1.1.1.1": {}}, &config.SessionSettings{DisplayRefreshTimeS: 1})
	}()
	select {
	case err := <-done2:
		if err == nil {
			t.Fatal("expected ticker redraw write error")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("UpdateScreen did not return after ticker redraw error")
	}
}

func TestUpdateScreenRedrawError(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer r.Close()
	defer w.Close()

	failAfter := &failAfterWriter{n: 1}
	stubScreen(t, r, failAfter)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- UpdateScreen(ctx, cancel, map[string]*latency.AddressRecord{"1.1.1.1": {}}, &config.SessionSettings{DisplayRefreshTimeS: 1})
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected redraw write error")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("UpdateScreen did not return after redraw error")
	}
}

type failAfterWriter struct {
	n int
}

func (w *failAfterWriter) Write(p []byte) (int, error) {
	if w.n <= 0 {
		return 0, errors.New("write failed")
	}
	w.n--
	return len(p), nil
}
