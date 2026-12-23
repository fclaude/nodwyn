package rpc

import (
	"errors"
	"time"

	"github.com/fclaude/nodwyn/internal/budget"
	"github.com/fclaude/nodwyn/internal/core"
	"github.com/fclaude/nodwyn/internal/frontend/run"
	"github.com/fclaude/nodwyn/internal/log"
)

type runParams struct {
	Repo string `json:"repo"`
	Task string `json:"task"`
	// Wall is the whole run's deadline, a duration from now, and MaxTurns
	// how many turns it may take; left out, none (ADR 49, amended
	// 2026-10-27).
	Wall     string `json:"wall,omitempty"`
	MaxTurns int    `json:"max_turns,omitempty"`
	// AutoApprove answers this run's ordinary confirms with yes. It is a
	// property of the run, never of the daemon: a daemon that auto-approved
	// everything would do so for sessions opened later from a browser too.
	AutoApprove bool `json:"auto_approve"`
	// Unattended: nobody answers the run's prompts, and it goes on from a
	// turn only when that turn made progress (ADR 18 §5).
	Unattended bool `json:"unattended,omitempty"`
	// Limits are the run's task's own limits, as session.open takes them:
	// its spend limit counts the whole run. Left out, none.
	Limits *budget.Task `json:"limits,omitempty"`
	// Sandbox "container" declares the machine the run's disposable
	// sandbox (ADR 55): the guard lets its tools reach any path but
	// nodwyn's own directories and credential files, what its commands
	// start in the background keeps running, and it is unattended and
	// auto-approved. Omitted, the run is pinned to its folder as any other.
	Sandbox string `json:"sandbox,omitempty"`
}

// resumeParams resume a run. How it goes on is said again, never read back
// from the log: a resume grants nothing the person did not ask for now.
type resumeParams struct {
	ID          string `json:"id"`
	AutoApprove bool   `json:"auto_approve,omitempty"`
	Unattended  bool   `json:"unattended,omitempty"`
	Sandbox     string `json:"sandbox,omitempty"`
}

// sessionRunParams send an open task a message it works on by itself
// (session.run).
type sessionRunParams struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}
type runResult struct {
	ID    string    `json:"id"`
	State run.State `json:"state"`
}

// runStart answers run.start: a new task that works by itself, turn after turn
// (ADR 18 §5).
func (s *server) runStart(p runParams, client *peer) (any, *rpcError) {
	sandbox, bad := sandboxMode(p.Sandbox)
	if bad != nil {
		return nil, bad
	}
	if sandbox {
		p.AutoApprove, p.Unattended = true, true
	}
	if err := unwatchedRefusal(client, p.AutoApprove, p.Unattended); err != nil {
		return nil, err
	}
	check := s.folder
	if sandbox {
		check = s.sandboxFolder
	}
	if err := check("repo", p.Repo); err != nil {
		return nil, err
	}
	if why := s.lockedKeyRefusal(core.ModelChoice{}); why != "" {
		return nil, failure(-32000, why)
	}
	var deadline time.Time
	if p.Wall != "" {
		wall, err := time.ParseDuration(p.Wall)
		if err != nil || wall <= 0 {
			return nil, failure(-32602, "wall must be a positive duration, or left out for none")
		}
		deadline = time.Now().Add(wall)
	}
	state := run.State{Task: p.Task, Deadline: deadline, MaxTurns: p.MaxTurns, Unattended: p.Unattended, AutoApprove: p.AutoApprove, Sandbox: sandbox}
	if err := state.Validate(); err != nil {
		return nil, failure(-32602, err.Error())
	}
	options := s.options
	if p.Limits != nil {
		if err := p.Limits.Validate(); err != nil {
			return nil, failure(-32602, "limits: "+err.Error())
		}
		options.Limits = &core.LimitsChoice{Limits: *p.Limits, Actor: client.actor}
	}
	options.Repo = p.Repo
	options.NoConfirm = false
	// Without this a run stops at the first write and waits for a client
	// that may not exist, until its budget kills it.
	options.AutoApprove = p.AutoApprove
	options.Unattended = p.Unattended
	options.Sandbox = sandbox
	var session *core.Session
	var err error
	s.slow("", func() { session, err = core.New(options) })
	if err != nil {
		return nil, failure(-32000, err.Error())
	}
	return s.startRun(session, state, client.actor, &eventStream{session: session, subscribers: make(map[*peer]uint64)})
}

// runHistory is the log of the task a run is asked about, open or not, and the
// run as its records leave it.
func (s *server) runHistory(id string) ([]log.Event, run.State, *rpcError) {
	var history []log.Event
	if owned, open := s.sessions[id]; open {
		history = owned.session.EventsSoFar()
	} else {
		var err error
		history, err = readRunHistory(s.options.Paths.SessionsDir, id)
		if err != nil {
			return nil, run.State{}, failure(-32000, err.Error())
		}
	}
	state, err := run.Restore(history)
	if err != nil {
		return nil, run.State{}, failure(-32000, err.Error())
	}
	return history, state, nil
}

func (s *server) runStop(p idParams, _ *peer) (any, *rpcError) {
	// A run that just ended may be on its way to being a chat again.
	s.settled(p.ID)
	owned, open := s.sessions[p.ID]
	if !open || owned.driver == nil {
		return nil, failure(-32002, "Run is not open in this daemon")
	}
	owned.driver.Stop()
	return struct{}{}, nil
}

func (s *server) runInfo(p idParams, _ *peer) (any, *rpcError) {
	s.settled(p.ID)
	if owned, open := s.sessions[p.ID]; open && owned.driver != nil {
		return owned.driver.Info(), nil
	}
	history, state, rerr := s.runHistory(p.ID)
	if rerr != nil {
		return nil, rerr
	}
	if state.Status == "running" {
		state.Status = "paused"
	}
	// How it ran is the record's to say; only a resume must not read it.
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Kind == log.KindRunState {
			var last log.RunState
			if history[i].Decode(&last) == nil {
				state.Unattended, state.AutoApprove, state.Sandbox = last.Unattended, last.AutoApprove, last.Sandbox
			}
			break
		}
	}
	return state, nil
}

func (s *server) runResume(p resumeParams, client *peer) (any, *rpcError) {
	sandbox, bad := sandboxMode(p.Sandbox)
	if bad != nil {
		return nil, bad
	}
	if sandbox {
		p.AutoApprove, p.Unattended = true, true
	}
	if err := unwatchedRefusal(client, p.AutoApprove, p.Unattended); err != nil {
		return nil, err
	}
	s.settled(p.ID)
	owned, open := s.sessions[p.ID]
	if open && (owned.session.Busy() || owned.driver.Active()) {
		return nil, failure(-32000, "Stop the running session before resuming")
	}
	_, state, rerr := s.runHistory(p.ID)
	if rerr != nil {
		return nil, rerr
	}
	if state.Status == "completed" {
		return nil, failure(-32000, "Run already reported completion")
	}
	if err := state.Validate(); err != nil {
		return nil, failure(-32000, err.Error())
	}
	state.Unattended, state.AutoApprove, state.Sandbox = p.Unattended, p.AutoApprove, sandbox
	// The task's limits are its log's, as for any task resumed.
	options := s.options
	options.AutoApprove, options.Unattended, options.Sandbox = p.AutoApprove, p.Unattended, sandbox
	if open {
		session, rerr := s.reopen(owned, options)
		if rerr != nil {
			return nil, rerr
		}
		return s.startRun(session, state, client.actor, owned.stream)
	}
	options.Repo = ""
	options.NoConfirm = false
	var session *core.Session
	var err error
	s.slow(p.ID, func() { session, err = core.Resume(options, p.ID) })
	if err != nil {
		return nil, failure(-32000, err.Error())
	}
	return s.startRun(session, state, client.actor, &eventStream{session: session, subscribers: make(map[*peer]uint64)})
}

// runSession is session.run: an open task at rest works on a message turn
// after turn, with nobody answering it (ADR 18 §5), and is a chat again when
// it stops. The task was opened as any other, so its model, its limits, its
// label and its worktree are its own. Its questions are answered no, or, where
// a person turned the task's Don't ask on, the ordinary ones yes, which that
// already does; so this asks for neither, and offers no sandbox.
func (s *server) runSession(p sessionRunParams, client *peer) (any, *rpcError) {
	if err := unwatchedRefusal(client, false, true); err != nil {
		return nil, err
	}
	owned, rerr := s.idle(p.ID, "starting another")
	if rerr != nil {
		return nil, rerr
	}
	pending, err := owned.session.PendingPrompts()
	if err != nil {
		return nil, failure(-32000, err.Error())
	}
	if owned.session.Busy() || len(pending) > 0 {
		return nil, failure(-32000, "Wait for the task to finish what it is doing, or stop it, before it runs unattended")
	}
	if why := s.lockedKeyRefusal(core.ModelChoice{}); why != "" {
		return nil, failure(-32000, why)
	}
	dontAsk, _ := owned.session.ApproveAll()
	state := run.State{Task: p.Text, Unattended: true, AutoApprove: dontAsk}
	if err := state.Validate(); err != nil {
		return nil, failure(-32602, err.Error())
	}
	options := s.options
	options.AutoApprove, options.Unattended = dontAsk, true
	session, rerr := s.reopen(owned, options)
	if rerr != nil {
		return nil, rerr
	}
	return s.startRun(session, state, client.actor, owned.stream)
}

// sandboxMode reads a run's sandbox parameter: "container" is sandbox mode
// (ADR 55), "" none, and anything else is refused.
func sandboxMode(value string) (bool, *rpcError) {
	switch value {
	case "":
		return false, nil
	case "container":
		return true, nil
	}
	return false, failure(-32602, `sandbox must be "container" (the machine is a disposable container) or omitted`)
}

// unwatchedRefusal says why a paired device may not start or resume a run
// whose requests a person does not answer (auto_approve or unattended). That
// is the person's choice, made on the computer nodwyn runs on or a device
// signed in with their passkey (ADR 30): a device that only answers does not
// hand its questions to no one. The bridge relays a paired device's name as
// via, so its peer is a device; a process claiming it only limits itself.
func unwatchedRefusal(client *peer, autoApprove, unattended bool) *rpcError {
	if !(autoApprove || unattended) {
		return nil
	}
	return client.refuseDevice("A run whose requests nobody answers by hand starts on the computer nodwyn runs on, or from a device signed in with your passkey, not from a paired device that only answers")
}

func (s *server) startRun(session *core.Session, state run.State, actor string, stream *eventStream) (any, *rpcError) {
	driver, err := run.New(session, state)
	if err != nil { // Drain before closing even if the deadline expired during setup.
		go func() {
			for range session.Events() {
			}
		}()
		_ = session.Close()
		stream.closed()
		s.watch.publish(sessionState{ID: session.ID()}, false)
		return nil, failure(-32000, err.Error())
	}
	s.adopt(session, driver, stream)
	// The reply is the run as started, not whatever execute has already done
	// by the time this goroutine is scheduled: it may already have begun the
	// next turn, and progress is watched with run.info and subscriptions.
	started := driver.Info()
	driver.Start(actor)
	s.runs.Go(func() {
		driver.Wait()
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.sessions[session.ID()].driver == driver {
			s.attend(session.ID())
		}
	})
	return runResult{session.ID(), started}, nil
}
func readRunHistory(dir, id string) ([]log.Event, error) {
	store := core.Store{Dir: dir}
	var result []log.Event
	var after, through uint64
	for {
		page, err := store.ReadLog(id, after, through, 1000)
		if err != nil {
			return nil, err
		}
		if page.Truncated {
			return nil, errors.New("run log has a truncated tail; review and recover it before resuming")
		}
		if through == 0 {
			through = page.Through
		}
		result = append(result, page.Events...)
		if !page.More {
			return result, nil
		}
		if len(page.Events) == 0 {
			return nil, errors.New("empty run log page")
		}
		after = page.Events[len(page.Events)-1].Seq
	}
}
