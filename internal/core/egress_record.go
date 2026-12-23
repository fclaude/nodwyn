package core

import (
	"fmt"
	"net"
	"strconv"
	"sync"

	"github.com/fclaude/nodwyn/internal/egress"
	"github.com/fclaude/nodwyn/internal/log"
)

// The limits of what a session records of one proxy's reports; the rest are
// counted.
const (
	maxEgressRecords = 1000 // a local server's, or the browser's
	boxEgressLimit   = 200  // the work box's
)

// egressRecorder records what a proxy reports, up to its limit, and then how
// many more there were: a local server's as mcp.egress, the browser's and the
// work box's as records of their own kinds. A nil one, an inspection's,
// records nothing.
type egressRecorder struct {
	s      *Session
	kind   log.Kind
	server string // whose proxy it is, for mcp.egress
	limit  int
	// first leaves out an allowed connection to a host and port already
	// reached: an install connects to its registry hundreds of times.
	first bool

	mu      sync.Mutex
	n       int // reports so far, those over the limit too
	reached map[string]bool
}

// report records what the proxy did with one connection.
func (r *egressRecorder) report(rep egress.Report) { r.record(rep, true) }

// record records one report; proxy is false for a request of the browser's
// that was refused before it reached the proxy.
func (r *egressRecorder) record(rep egress.Report, proxy bool) {
	if r == nil || rep.Listening != "" || !r.admit(rep) {
		return
	}
	if len(rep.Host) > 255 {
		rep.Host = rep.Host[:255] + "…"
	}
	r.write(log.BrowserEgress{Method: rep.Method, Host: rep.Host, Port: rep.Port, Allowed: rep.Allowed, Proxy: proxy, Reason: rep.Reason})
}

// admit counts a report, and says whether it is recorded.
func (r *egressRecorder) admit(rep egress.Report) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.first && rep.Allowed {
		key := net.JoinHostPort(rep.Host, strconv.Itoa(rep.Port))
		if r.reached[key] {
			return false
		}
		if r.reached == nil {
			r.reached = map[string]bool{}
		}
		r.reached[key] = true
	}
	r.n++
	return r.n <= r.limit
}

// close records how many reports were left out, once the proxy is gone.
func (r *egressRecorder) close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	dropped := r.n - r.limit
	r.n = min(r.n, r.limit)
	r.mu.Unlock()
	if dropped > 0 {
		r.write(log.BrowserEgress{Dropped: dropped, Reason: fmt.Sprintf("%d more were not recorded", dropped)})
	}
}

// write logs p, as mcp.egress under the server's name when it is a server's.
// A server connects while the session is still being built.
func (r *egressRecorder) write(p log.BrowserEgress) {
	if r.kind == log.KindMCPEgress {
		r.s.recordEarly(r.kind, log.MCPEgress{Server: r.server, Method: p.Method, Host: p.Host, Port: p.Port, Allowed: p.Allowed, Reason: p.Reason, Dropped: p.Dropped})
		return
	}
	r.s.recordEarly(r.kind, p)
}
