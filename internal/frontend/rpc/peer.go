package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"sync"
	"time"
)

// One writer serializes responses and notifications on a connection. Neither
// session delivery nor dispatch waits on socket I/O. Overflow closes the
// connection; reconnecting clients recover durable events through log.read.
type peer struct {
	actor string // authenticated by the Unix socket, not supplied by the client
	// device is set once, at hello, by a client that relays a paired device
	// (via): the web bridge. A process claiming it only limits itself.
	device bool
	// via is that screen's name (web:phone), or "" for a client of this
	// computer's own; set with device, and for the person's device too.
	via   string
	ready bool // set by the reader before asynchronous calls; immutable afterwards
	// relay, once host.connect set it, carries the rest of the connection to
	// a linked host (ADR 54): the request reader hands its lines over.
	relay func(context.Context, *bufio.Scanner)
	conn  net.Conn
	out   chan any
	done  chan struct{}
	once  sync.Once
	// sending is held by every send to out and by closeQueue, so nothing is
	// sent once the queue is closed: a session another client is closing has
	// left the daemon's list, so a disconnecting client is not unsubscribed
	// from it, and its last events still come (a send on a closed channel
	// panicked the daemon).
	sending sync.Mutex
	queued  bool // closeQueue ran
}

func newPeer(conn net.Conn) *peer {
	return &peer{conn: conn, out: make(chan any, 128), done: make(chan struct{})}
}

// refuseDevice is the refusal of a method that is for the computer nodwyn runs
// on (ADR 30), or nil for a client that is not a paired device: the one place
// a handler says that a device may not do what it asks.
func (p *peer) refuseDevice(message string) *rpcError {
	if p.device {
		return failure(-32602, message)
	}
	return nil
}
func (p *peer) close() {
	p.once.Do(func() {
		close(p.done)
		if p.conn != nil {
			p.conn.Close()
		}
	})
}
func (p *peer) enqueue(value any) bool {
	p.sending.Lock()
	defer p.sending.Unlock()
	if p.queued {
		return false
	}
	select {
	case <-p.done:
		return false
	default:
	}
	select {
	case p.out <- value:
		return true
	default:
		p.close()
		return false
	}
}

// closeQueue closes the queue once the reader has queued its last reply, so
// the writer ends after writing what is in it; a later send is refused.
func (p *peer) closeQueue() {
	p.sending.Lock()
	defer p.sending.Unlock()
	p.queued = true
	close(p.out)
}

// flushed is put in the queue by flush, and closed by the writer when it
// reaches it.
type flushed chan struct{}

// flush waits until everything queued before it is written, or for at most
// wait: a relay says why it ended before its connection closes.
func (p *peer) flush(wait time.Duration) {
	reached := make(flushed)
	if !p.enqueue(reached) {
		return
	}
	select {
	case <-reached:
	case <-p.done:
	case <-time.After(wait):
	}
}

func (p *peer) write() {
	defer p.close()
	for {
		select {
		case <-p.done:
			return
		case value, ok := <-p.out:
			if !ok {
				return
			}
			if reached, ok := value.(flushed); ok {
				close(reached)
				continue
			}
			raw, err := json.Marshal(value)
			if err != nil {
				return
			}
			if err := p.conn.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
				return
			}
			if _, err := p.conn.Write(append(raw, '\n')); err != nil {
				return
			}
		}
	}
}
