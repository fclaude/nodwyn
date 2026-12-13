package rpc

import (
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"testing"
	"time"
)

// A client that disconnects while a session another client closed is still
// winding down is no longer in the daemon's list of that session, so it is
// not unsubscribed from it before its queue closes; the session's last events
// then reach a closed queue. The daemon panicked there (send on a closed
// channel), which the race detector first showed as a data race in
// TestSecurityAndProtectedPromptsCannotCreateStandingApproval. The test holds
// the session's event stream so the disconnect lands in that window every
// time.
func TestADisconnectWhileASessionClosesSendsNothingToItsQueue(t *testing.T) {
	o := options(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &server{options: o, sessions: make(map[string]ownedSession), ctx: ctx}
	listener, err := Listen(filepath.Join(shortDir(t), "sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ended := make(chan *net.UnixConn, 2)
	served := map[*net.UnixConn]chan struct{}{}
	accepted := make(chan struct{})
	go func() {
		defer close(accepted)
		for range 2 {
			conn, err := listener.AcceptUnix()
			if err != nil {
				return
			}
			done := make(chan struct{})
			served[conn] = done
			ended <- conn
			go func() { defer close(done); s.connection(ctx, conn) }()
		}
	}()
	path := listener.Addr().String()
	watcher := connect(t, path)
	watcher.hello()
	watcherConn := <-ended
	var opened sessionDetails
	if err := json.Unmarshal(watcher.ok("session.open", map[string]any{"repo": t.TempDir()}), &opened); err != nil {
		t.Fatal(err)
	}
	watcher.ok("session.subscribe", map[string]any{"id": opened.ID})
	closer := connect(t, path)
	closer.hello()
	<-ended
	<-accepted
	watcherDone := served[watcherConn]

	s.mu.Lock()
	stream := s.sessions[opened.ID].stream
	s.mu.Unlock()
	stream.mu.Lock()
	held := true
	defer func() {
		if held {
			stream.mu.Unlock()
		}
	}()
	closer.conn.SetDeadline(time.Now().Add(10 * time.Second))
	if err := closer.enc.Encode(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "session.close", "params": map[string]any{"id": opened.ID}}); err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(5 * time.Second); ; {
		s.mu.Lock()
		_, open := s.sessions[opened.ID]
		s.mu.Unlock()
		if !open {
			break
		}
		if time.Now().After(until) {
			t.Fatal("the session never left the daemon's list")
		}
		time.Sleep(5 * time.Millisecond)
	}
	// The watcher stops reading and half-closes while the session winds
	// down, leaving a large reply unread: its writer is held at the socket
	// (for up to its 10 s write deadline) after its queue has closed, which
	// is the window the session's last events used to fall into.
	batch := make([]map[string]any, 200)
	for i := range batch {
		batch[i] = map[string]any{"jsonrpc": "2.0", "id": i + 1, "method": "session.list"}
	}
	if err := watcher.enc.Encode(batch); err != nil {
		t.Fatal(err)
	}
	if err := watcher.conn.(*net.UnixConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	stream.mu.Unlock()
	held = false
	defer func() {
		watcher.conn.Close()
		<-watcherDone
	}()
	for {
		var r reply
		if err := closer.dec.Decode(&r); err != nil {
			t.Fatal("session.close did not answer: ", err)
		}
		if r.Method != "" {
			continue
		}
		if r.Error != nil {
			t.Fatalf("session.close: %+v", r.Error)
		}
		break
	}
}
