// Package logbuf is a session log kept in memory for a test to read.
package logbuf

import (
	"bytes"
	"sync"
)

// Buffer is a session's log (core.Options.LogWriter) that a test reads
// while the session lives. A session writes its log from goroutines that
// outlive a turn: a task's browser records what its proxy refused, a box
// its egress, a background process its end. A test that read a
// bytes.Buffer after its turn ended raced with those writes:
// TestBoxedBrowserReachesTheWorkBoxsServer failed make test-race on
// 2026-12-18 on a record the browser's proxy made while the test read the
// log. The zero Buffer is ready to use.
type Buffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

// Write appends p, as bytes.Buffer does.
func (l *Buffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

// String is what was written so far.
func (l *Buffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// Bytes is a copy of what was written so far, the caller's to keep: a
// later write does not change it.
func (l *Buffer) Bytes() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	return bytes.Clone(l.b.Bytes())
}
