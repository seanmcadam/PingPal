package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/gbin/goncurses"
	"github.com/seanmcadam/PingPal/config"
	"github.com/seanmcadam/PingPal/display"
	"github.com/seanmcadam/PingPal/latency"
)

func main() {
	os.Exit(run())
}

func run() int {
	input, err := config.ParseFlagsWithValidation()
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(os.Stderr, "Error parsing input flags: %v\n", err)
		return 1
	}

	if err := latency.ICMPAvailable(); err != nil {
		fmt.Fprintf(os.Stderr, "Error opening ICMP socket: %v\n", err)
		return 1
	}

	stdscr, err := goncurses.Init()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	defer goncurses.End()

	goncurses.Echo(false)  // Don't echo input characters
	goncurses.CBreak(true) // Don't wait for Enter key
	goncurses.Cursor(0)    // Hide cursor
	stdscr.Keypad(true)    // Enable special keys

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	sessAddr := map[string]*latency.AddressRecord{}

	for _, a := range input.Addresses {
		newRec := latency.AddressRecord{}
		sessAddr[a] = &newRec
	}

	var wg sync.WaitGroup
	for k, v := range sessAddr {
		wg.Add(1)
		go func() {
			defer wg.Done()
			latency.MonitorLatency(ctx, k, v, &input.Settings)
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		display.UpdateScreen(ctx, cancel, &sessAddr, stdscr, &input.Settings)
	}()

	<-ctx.Done()
	wg.Wait()
	return 0
}
