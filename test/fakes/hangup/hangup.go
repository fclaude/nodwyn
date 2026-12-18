// Package hangup is an address where every request fails to send.
package hangup

import (
	"net"
	"testing"
)

// New returns the http address of a listener that closes each connection
// it accepts without answering, so a request sent there fails, and the
// test owns the port until it ends. A test that wanted a failed send used
// to close a server and send to its address, on the word that nothing
// listened there now: the system hands a closed port to the next listener
// that asks, and with a suite's packages running side by side one did.
// TestFailedSendKeepsTheQueryKeyOut failed on Linux on 2026-12-18 with
// "unexpected end of JSON input", the empty answer of another test's server.
func New(t testing.TB) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		<-done
	})
	return "http://" + ln.Addr().String()
}
