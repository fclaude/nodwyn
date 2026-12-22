package rpc

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net"
	"sync"
	"syscall"
	"time"

	"github.com/fclaude/nodwyn/internal/core"
	"github.com/fclaude/nodwyn/internal/startup"
)

// A ServeOption gives a daemon what only a person's own computer has: its
// desktop and its login item. Tests and the browser demo leave them out, or
// give a place of their own, so that neither shows a notification or writes
// a real login item.
type ServeOption func(*server)

// WithNotify shows the daemon's desktop notices with notify, when Settings'
// notify.desktop is on.
func WithNotify(notify func(title, body string) error) ServeOption {
	return func(s *server) { s.notify = notify }
}

// WithPush sends the daemon's notices to the browsers paired devices turned
// them on in, with push, which decides whose they are and may take a while.
func WithPush(push func(context.Context, PushNotice)) ServeOption {
	return func(s *server) { s.push = push }
}

// WithStartup offers a login item at place that runs exe (startup.read,
// startup.write).
func WithStartup(place startup.Place, exe string) ServeOption {
	return func(s *server) { s.login = &loginItem{place, exe} }
}

// forgetTurns removes the copies of folders kept before turns once their time
// is past (core.PruneTurns), as the daemon starts and each day: they are a
// person's files, and must not wait for a task to be opened again.
func forgetTurns(ctx context.Context, dataDir string) {
	day := time.NewTicker(24 * time.Hour)
	defer day.Stop()
	for {
		_ = core.PruneTurns(dataDir, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-day.C:
		}
	}
}

// Serve owns the listener and all sessions until shutdown. A client disconnect
// closes only that connection. Cancelling ctx closes connections and session
// writers, allowing another daemon (or the plain frontend) to resume the logs.
func Serve(ctx context.Context, listener *net.UnixListener, options core.Options, opts ...ServeOption) error {
	defer listener.Close()
	if err := options.Config.Validate(); err != nil {
		return err
	}
	s := &server{options: options, sessions: make(map[string]ownedSession)}
	for _, opt := range opts {
		opt(s)
	}
	s.notifyOn.Store(options.Config.Notify.Desktop)
	s.watch.asked = func(string) { s.tell(answerTitle, answerBody) }
	// Model keys saved before they were bound for their model lists get that
	// binding now. One that cannot be written leaves the table as it was: the
	// list is then refused with the binding's reason, which the window's note
	// gives, and the model's requests go on as before.
	_ = s.bindModelLists()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.ctx = ctx
	go forgetTurns(ctx, options.Paths.DataDir)
	if err := s.ensureScheduler(); err != nil {
		return err
	}
	schedulerDone := make(chan struct{})
	go s.scheduler(ctx, schedulerDone)
	var mu sync.Mutex
	connections := make(map[net.Conn]bool)
	var workers sync.WaitGroup
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		listener.Close()
		mu.Lock()
		for c := range connections {
			c.Close()
		}
		mu.Unlock()
	}()
	var serveErr error
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() == nil {
				serveErr = err
			}
			break
		}
		mu.Lock()
		if ctx.Err() != nil {
			conn.Close()
			mu.Unlock()
			break
		}
		connections[conn] = true
		mu.Unlock()
		workers.Add(1)
		go func() {
			defer workers.Done()
			defer func() {
				conn.Close()
				mu.Lock()
				delete(connections, conn)
				mu.Unlock()
			}()
			s.connection(ctx, conn)
		}()
	}
	cancel()
	<-stopped
	// The sessions are closed beside the wait for the methods still running:
	// a method waiting inside a session (an image's confirm, for ten minutes)
	// ends when the session closes, and one waiting on the network ends with
	// s.ctx.
	closed := make(chan error, 1)
	go func() { closed <- s.close() }()
	workers.Wait()
	<-schedulerDone
	// The sessions and the scheduler, which send notices, have stopped, and
	// the notices on their way end with ctx.
	err := <-closed
	s.runs.Wait()
	s.pushes.Wait()
	if s.schedulerLock != nil {
		defer s.schedulerLock.Close()
		defer syscall.Flock(int(s.schedulerLock.Fd()), syscall.LOCK_UN)
	}
	return errors.Join(serveErr, err)
}
func (s *server) connection(ctx context.Context, conn net.Conn) {
	reader := bufio.NewScanner(conn)
	reader.Buffer(make([]byte, 4096), maxFrame)
	actor, err := peerIdentity(conn.(*net.UnixConn))
	if err != nil {
		return
	}
	client := newPeer(conn)
	client.actor = actor
	defer s.unsubscribe(client)
	written := make(chan struct{})
	go func() { defer close(written); client.write() }()
	defer func() { client.close(); <-written }()
	// calls are the requests answered apart from the reader (waitsForPerson),
	// which the queue is not closed on until they have answered.
	var calls sync.WaitGroup
	for reader.Scan() {
		if ctx.Err() != nil {
			return
		}
		if client.ready && waitsForPerson(reader.Bytes()) {
			// An image's session.attach waits for its confirm, which the same
			// connection may be the one to answer: its next lines must be read
			// meanwhile, or a client with one connection can never attach one.
			raw := bytes.Clone(reader.Bytes())
			calls.Add(1)
			go func() {
				defer calls.Done()
				if reply := s.frame(raw, client); reply != nil {
					client.enqueue(reply)
				}
			}()
			continue
		}
		reply := s.frame(reader.Bytes(), client)
		if reply != nil && !client.enqueue(reply) {
			return
		}
		// host.connect made the rest of this connection a linked host's
		// (ADR 54).
		if client.relay != nil {
			client.relay(ctx, reader)
			return
		}
	}
	if reader.Err() == nil {
		// A client may half-close its request stream while still reading.
		// Remove all producers before closing the queue, then flush replies.
		s.unsubscribe(client)
		calls.Wait()
		client.closeQueue()
		<-written
	}
}
