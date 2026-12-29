// Package core is the UI-agnostic façade over the harness (ADR 10). A
// Session owns the interpreter, the guard, the log and the loop; a
// front-end drives it with Send/Answer/Abort and watches Events. Nothing in
// here knows what a terminal is.
package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/fclaude/brote/scheme"
	"github.com/fclaude/nodwyn/internal/binding"
	"github.com/fclaude/nodwyn/internal/budget"
	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/extract"
	"github.com/fclaude/nodwyn/internal/keychain"
	"github.com/fclaude/nodwyn/internal/llm"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/loop"
	"github.com/fclaude/nodwyn/internal/mcp"
	"github.com/fclaude/nodwyn/internal/prim"
	"github.com/fclaude/nodwyn/internal/sandbox"
)

// Session is one conversation with one log.
type Session struct {
	schedule     atomic.Pointer[log.SessionSchedule]
	scheduledRun atomic.Pointer[log.ScheduleRun]
	handover     atomic.Pointer[log.ContextHandover]
	initSource   []byte                 // The exact project startup snapshot whose trust was checked.
	initDefaults map[string]initDefault // What each global init.scm changed was bound to before it (reload.go).
	opts         Options
	id           string
	logw         *log.Writer
	fileSecrets  fileSecrets // the workspace's denylisted files' secrets, redacted from records
	events       []log.Event
	evmu         sync.Mutex // guards events
	recMu        sync.Mutex // keeps the log's, the events' and the stream's order the same (Record)
	outputMu     sync.Mutex
	output       strings.Builder
	out          chan event.Event
	interp       *scheme.Interp
	loop         *loop.Loop

	mu         sync.Mutex
	busy       bool
	turnCancel context.CancelFunc
	// sends are the messages queued behind the running turn (Queue, Correct, Steer),
	// the next one first. endTurn starts the first when the turn ends and
	// Abort discards them. queueRev counts their changes (Queued), and
	// queueMu keeps the announcements of the queue in the order of its
	// changes (announceQueue).
	sends       []pendingSend
	queueRev    uint64
	queuePaused bool   // do not consume the queue after a failed correction write
	stopRev     uint64 // changes when Abort discards pending work
	queueMu     sync.Mutex
	// attaching: an attachment is being added, perhaps waiting for an
	// image's confirm (attach.go); no turn starts meanwhile.
	attaching    bool
	attachCancel context.CancelFunc
	// switching: a model switch is in progress (ADR 40); no turn or
	// attachment starts meanwhile, since the switch records what it is about
	// to do before it changes the model.
	switching bool
	closed    bool
	closing   bool
	turns     sync.WaitGroup // includes final event delivery after Busy becomes false
	closeOnce sync.Once
	closeErr  error

	// model is the model this conversation talks to now (ADR 40): config.toml's
	// [control] model, or the one a person chose for it. It changes only
	// between turns, under mu, and opts.Config.Control always keeps the
	// configured [control] model, so a conversation can be moved back to it.
	model config.Model
	// effort is the reasoning effort its requests ask for (ADR 41), one the
	// model takes; empty asks none.
	effort string
	// queued is the choice a person made while a turn ran, applied when the
	// turn ends (SetModel); modelNotice is why the last one was not, and
	// modelLost says the model the conversation was left on can no longer be
	// reached as chosen, so no turn is asked until one is (ModelState).
	queued      *ModelChoice
	modelNotice string
	modelLost   string
	// labels are those every model the task asks must carry (labels.go);
	// openedLocal is whether they held "local" when its box was made, and
	// resumed whether the task was opened before.
	labels      taskLabels
	openedLocal bool
	resumed     bool
	// contextUnknown is why the window keeps its default size, when nothing
	// says how much context the model holds (sizeWindow, ModelState).
	contextUnknown string
	// modelMu serializes choosing a model with the end of the turn that
	// applies a queued choice. It is held while a switch sizes the window,
	// which may ask the server's model list, so nothing that a turn needs
	// takes it.
	modelMu sync.Mutex
	// judge is the [servers.NAME] the task's judge is on, "" for none (ADR
	// 47): config.toml's [judge] server, or the one a person chose for the
	// task. It changes only while the task is idle, under mu.
	judge string
	// titled says the log has a session.title before what the session
	// holds: a resumed session holds only the end of its log (ADR 49 §10),
	// and nameTask, which looked only there, named again a task a person
	// had named (a review, 2026-11-21). Set at resume.
	titled bool
	// judges is the config the daemon had when a task last chose its judge,
	// kept for its [servers] and [judge] tables: a judge set up after the
	// task opened is one it may be given (SetJudgeFrom). Nil until then, when
	// the config it opened with stands. Guarded by mu.
	judges *config.Config
	// delegates are the configured models the task may hand work to with its
	// delegate tool, chosen as it opened (ADR 27, amended 2026-10-09). The
	// tool list is fixed for the session, so they are fixed too.
	delegates []string
	// taskLimits are the task's own limits (ADR 49, amended 2026-10-27), as
	// limitsActor set them; under mu, read as each turn starts. limitsMu
	// serializes changes, so the log's last record is the one in effect.
	taskLimits  budget.Task
	limitsActor string
	limitsMu    sync.Mutex
	// The plan a turn must record before it may do anything irreversible
	// (SendPlanned; plan.go).
	planRequired atomic.Bool
	planned      atomic.Bool
	// reviewed: a person reads this turn's answer before anything else
	// happens (plan.go, (reviewed?)).
	reviewed atomic.Bool
	// The upload setting this session chose (uploads.go), when it has no
	// config file to keep it in.
	uploadMu      sync.Mutex
	uploadSetting string
	uploadSet     bool
	// Whether a turn has said the spend limit cannot see a request's cost
	// (spend.go). Under mu.
	spendNoted bool
	// spent is what the task's requests have cost, as far as known: what the
	// log's index says when a session resumes, and each request's cost added
	// as it is recorded, so in the order the log has them. evmu guards it.
	spent           float64
	judgeSpendNoted bool
	prompts         map[string]pendingConfirmation
	promptMu        sync.Mutex

	// approveAll: ordinary writes and commands are approved without a
	// prompt until it is turned off or the session closes, as the person
	// who turned it on (approveActor) chose. Go only: no primitive reads or
	// changes it, since a repository's init.scm runs as user-origin Scheme
	// (confirm.go, SetApproveAll).
	approveAll   bool
	approveActor string

	// P3 egress.
	keychain *keychain.Store
	bindings *binding.Live
	scratch  string             // the session's scratch directory (scratch.go)
	ocr      func() extract.OCR // what reads a scan's pages here, nil without a program that does (ADR 70)
	keeper   *prim.Keeper       // the state a passing test run kept, for a hard stop (keep.go)
	procs    *prim.Procs        // background processes; stopped when the session closes
	terms    *prim.Terms        // the model's terminals (ADR 48)
	// browser is the task's web browser (ADR 62, browser.go); nil unless
	// config.toml's [browser] lists sites.
	browser *taskBrowser
	// box is the work box the model's commands run in (ADR 65, box.go);
	// nil when it is off, or when it could not open, and then boxErr says
	// why and every command refuses. hosts decides its proxy's connections.
	box    *sandbox.Box
	boxErr error
	hosts  *hostAsker
	// pruneOnce removes the repository's old turn checkpoints at the
	// session's first (checkpoint.go).
	pruneOnce sync.Once
	// turnKept is the running turn's name in the folder's store, "" when the
	// folder was not kept before it. The turn's goroutine alone uses it.
	turnKept string
	// changesSaid is what the last turn.changes this process recorded listed,
	// nil before the first; only the running turn touches it.
	changesSaid *string
	// tooLargeOnce says once that the folder is too large to keep.
	tooLargeOnce sync.Once
	// workspace is the folders outside the root the session may use, as
	// the workspace list named them at construction (ADR 22).
	workspace config.Workspace
	// worktree is the git worktree made for the session, which is its root;
	// nil when it works in the folder itself (ADR 34, worktree.go).
	worktree *log.Worktree
	// MCP servers this session connected to (mcp.go); checks made while the
	// session was being built wait for session.start.
	mcpMu   sync.Mutex
	mcp     []MCPServer
	remote  []*mcp.Client // remote servers' clients, whose sessions Close ends
	local   []localServer // running local servers, stopped by Close
	started bool
	held    []heldRecord

	// P3 credential prompts: pending masked-secret prompts.
	secrets   map[string]pendingSecret
	secretsMu sync.Mutex
}

// ID is the session id (also the log file's base name).
func (s *Session) ID() string { return s.id }

// Repo is the pinned repository root.
func (s *Session) Repo() string { return s.opts.Repo }

// Tools lists the tools offered to the model.
func (s *Session) Tools() []llm.Tool { return s.loop.Tools() }

// Limits are the budget this session's next turn starts from: the task's
// own limits, as set now.
func (s *Session) Limits() budget.Limits {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.limits()
}

// limits computes a turn's budget from the task's limits; s.mu is held. A
// scheduled run's spend limit is the run's own (ADR 49 §9), and is what a
// client shows beside what the run has spent; the task's own holds too, and
// costLimit says which of them a turn starts under.
func (s *Session) limits() budget.Limits {
	limits := s.taskLimits.Limits()
	if run := s.scheduledRun.Load(); run != nil {
		limits.Cost = budget.Micros(run.Cost)
	}
	return limits
}

// Events is the stream a front-end reads. It is closed by Close.
func (s *Session) Events() <-chan event.Event { return s.out }

// Send starts a turn for the user's text. It returns immediately; the turn
// runs in the background and reports through Events, ending with a status
// event whose State is "idle".
func (s *Session) Send(text string) error { return s.send(text, false) }

// SendPlanned requires a recorded, nonempty plan before executing host work.
// Long-run drivers use this without changing the ordinary one-turn loop.
func (s *Session) SendPlanned(text string) error { return s.send(text, true) }

// SendRunTurn starts a supervised run's turn with the message
// (run-turn-prompt task complete-line turn max-turns), which is Scheme like
// every other prompt; the turn must plan, as with SendPlanned. maxTurns 0
// is a run without a limit on turns.
func (s *Session) SendRunTurn(task, completeLine string, turn, maxTurns int) error {
	if err := s.modelAvailable(); err != nil {
		return err
	}
	return s.startTurn(func(ctx context.Context) error {
		// Evaluated here, inside the turn, where the interpreter is the
		// turn's alone.
		text, err := s.loop.RunTurnPrompt(task, completeLine, turn, maxTurns)
		if err != nil {
			return err
		}
		// A run checkpoint follows every turn but the last, and a person
		// answers it unless the run is unattended. A run without a limit
		// on turns (maxTurns 0) has no last one.
		return s.turn(ctx, text, true, !s.opts.Unattended && (maxTurns == 0 || turn < maxTurns))
	})
}

// send starts a turn on text. A chat's reply goes to the person who sent
// it; a planned turn outside a run (SendPlanned) is taken as unreviewed.
func (s *Session) send(text string, required bool) error {
	if err := s.modelAvailable(); err != nil {
		return err
	}
	return s.startTurn(s.sendWork(text, required))
}

// sendWork is the work of a turn on a person's text, which send starts and
// a queued message starts when the turn before it ends.
func (s *Session) sendWork(text string, required bool) func(context.Context) error {
	return func(ctx context.Context) error { return s.turn(ctx, text, required, !required) }
}

type sendMode int

const (
	sendQueued sendMode = iota
	sendCorrection
	sendInterrupt
)

type pendingSend struct {
	text string
	mode sendMode
}

// Correct supplies a correction at the next control request. If the model
// has already finished, it runs as the next turn, ahead of queued follow-ups.
func (s *Session) Correct(text string) error { return s.sendWhenBusy(text, sendCorrection) }

// deliverCorrections runs on the turn goroutine with no tool results due.
// A harness message reaches the window as user text without starting a new
// checkpoint, dropping the plan or resetting the turn budget. A failed record
// leaves the unrecorded tail queued, unless Stop discarded it meanwhile.
func (s *Session) deliverCorrections(ctx context.Context) error {
	s.mu.Lock()
	n := 0
	for n < len(s.sends) && s.sends[n].mode == sendCorrection {
		n++
	}
	if n == 0 || ctx.Err() != nil {
		s.mu.Unlock()
		return nil
	}
	batch := s.sends[:n:n]
	s.sends = s.sends[n:]
	s.queueRev++
	stopRev := s.stopRev
	s.mu.Unlock()
	s.announceQueue()
	for i, msg := range batch {
		// Stop cannot retract an in-flight write. It can still discard
		// every correction whose write has yet to begin.
		s.mu.Lock()
		stopped := s.stopRev != stopRev
		s.mu.Unlock()
		if stopped {
			return nil
		}
		recorded, err := s.Record(log.KindHarnessMsg, log.HarnessMsg{Text: msg.text, Correction: true})
		if err == nil {
			continue
		}
		restart := i
		if recorded.Seq != 0 {
			// The event reached the log; only a later redaction record
			// failed, so this correction must not be delivered twice.
			restart++
		}
		s.mu.Lock()
		if s.stopRev != stopRev {
			s.mu.Unlock()
			return err
		}
		// endTurn would otherwise pop every restored message and try
		// to write it to the very log that just failed.
		s.queuePaused = true
		if restart < len(batch) {
			// New interrupts retain priority over the restored tail.
			at := 0
			for at < len(s.sends) && s.sends[at].mode == sendInterrupt {
				at++
			}
			s.sends = slices.Insert(s.sends, at, batch[restart:]...)
			s.queueRev++
		}
		s.mu.Unlock()
		s.announceQueue()
		return fmt.Errorf("correction log failed, queue paused until the next recorded message: %w", err)
	}
	return nil
}

// Queue sends text once the running turn has ended, after any message
// queued before it, and returns at once; on an idle session it is Send. It
// is refused where Send is: with no model chosen, while an attachment or a
// model switch holds the session, and once it is closed. A plain Send while a
// turn runs is still refused, so queueing is a choice made per message.
func (s *Session) Queue(text string) error { return s.sendWhenBusy(text, sendQueued) }

// Steer stops the running turn, as Abort does, and sends text as the next
// one, ahead of what is queued, which stays queued; on an idle session it is
// Send. A turn that is stopped keeps its plan (ADR 35), so the text may be a
// correction of it. A second steer before the first has run goes ahead of it.
func (s *Session) Steer(text string) error { return s.sendWhenBusy(text, sendInterrupt) }

// sendWhenBusy serves Queue, Correct and Steer: the decision whether a turn is running is
// taken under s.mu, with the one endTurn takes before it ends the session's
// busy, so a message is never queued behind a turn that has already looked
// for it.
func (s *Session) sendWhenBusy(text string, mode sendMode) error {
	if err := s.modelAvailable(); err != nil {
		return err
	}
	s.mu.Lock()
	if s.busyWith() == holdTurn {
		msg := pendingSend{text, mode}
		i := len(s.sends)
		switch mode {
		case sendInterrupt:
			i = 0
		case sendCorrection:
			// An explicit interrupt already accepted must still run first.
			i = 0
			for i < len(s.sends) && s.sends[i].mode != sendQueued {
				i++
			}
		}
		s.sends = slices.Insert(s.sends, i, msg)
		s.queueRev++
		cancel := s.turnCancel
		s.mu.Unlock()
		s.announceQueue()
		if mode == sendInterrupt {
			cancel()
		}
		return nil
	}
	if err := s.admitLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	s.launchLocked(s.sendWork(text, false), nil)
	return nil
}

// turn runs a model turn on text and, when it succeeded, prepares the
// handover of a scheduled task. Only a conversation has something to hand
// over: an evaluation or a policy read ends without it, so
// opening Settings never costs a model request.
func (s *Session) turn(ctx context.Context, text string, required, reviewed bool) error {
	if err := s.runTurn(ctx, text, required, reviewed); err != nil {
		return err
	}
	s.prepareHandover(ctx)
	return nil
}

// runTurn records the user's message and runs the Scheme turn on it, which
// plans when the turn must and then applies agent-turn (strategy.scm). What
// stays here is the invariant no Scheme can skip: a turn that must plan does
// nothing irreversible before it records a plan, and fails if it records
// none (plan.go).
func (s *Session) runTurn(ctx context.Context, text string, required, reviewed bool) error {
	s.planRequired.Store(required)
	s.planned.Store(false)
	s.reviewed.Store(reviewed)
	// The flags are the turn's: an evaluation after it, even after a
	// required turn that failed unplanned, is not held to its plan.
	defer func() {
		s.planRequired.Store(false)
		s.planned.Store(false)
		s.reviewed.Store(false)
	}()
	// A label written into workspaces.toml by hand counts from the next turn;
	// a file that cannot be read says nothing of what may leave, so no turn
	// starts on it.
	if err := s.RefreshLabels(); err != nil {
		return err
	}
	safe, err := s.Record(log.KindUserMsg, log.UserMsg{Text: text})
	if err != nil {
		return err
	}
	// A new message reaching the log is evidence that storage recovered.
	s.mu.Lock()
	s.queuePaused = false
	s.mu.Unlock()
	var msg log.UserMsg
	if err := safe.Decode(&msg); err != nil {
		return err
	}
	touchScratch(s.scratch)
	s.checkpointTurn(ctx, safe.Seq)
	if err := s.loop.Turn(ctx, msg.Text); err != nil {
		return err
	}
	if required && !s.planned.Load() {
		return errors.New("required plan: the turn recorded no plan")
	}
	return nil
}

// startTurn serializes model turns and user evaluations under one cancellation
// and budget lifetime. Neither kind of work can mutate the interpreter while
// the other is running.
func (s *Session) startTurn(work func(context.Context) error) error {
	return s.startScheduledTurn(work, nil)
}

func (s *Session) startScheduledTurn(work func(context.Context) error, run *log.ScheduleRun) error {
	s.mu.Lock()
	if err := s.admitLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	s.launchLocked(work, run)
	return nil
}

// admitLocked says why a turn cannot start now, in the words a person is
// told, or nil when it can. s.mu is held.
func (s *Session) admitLocked() error {
	switch s.busyWith() {
	case holdClosed:
		return errors.New("core: session is closed")
	case holdTurn:
		return errors.New("core: a turn is already running")
	case holdAttachment:
		return errors.New("core: an attachment is in progress; send when it is done")
	case holdSwitch:
		return errors.New("core: the model is being switched; send when it is done")
	}
	return nil
}

// launchLocked starts work as the session's turn: it takes the budget and
// marks the session busy, then runs the work in the background. s.mu is held
// on entry and released before it returns. endTurn calls it with the session
// still busy to run a queued message without a gap.
func (s *Session) launchLocked(work func(context.Context) error, run *log.ScheduleRun) {
	limits := s.limits()
	var spent float64
	limits.Cost, spent = s.costLimit(run)
	s.refreshFileSecrets()
	ctx, turn, cancel := budget.Start(context.Background(), limits)
	if limits.Cost > 0 {
		turn.SetEarlierCost(spent)
	}
	s.busy = true
	s.turnCancel = cancel
	s.turns.Add(1)
	s.mu.Unlock()
	// Every kind of work remembers where in the log it began: an evaluation
	// or a policy read that fails says where it stopped from its own
	// events, not from the last chat turn's files and commands.
	first := s.eventCount()
	// A hard stop puts back the state this turn's tests last passed on,
	// never one an earlier turn kept (keep.go).
	if s.keeper != nil {
		if err := s.keeper.Forget(); err != nil {
			s.note("the state an earlier turn kept could not be removed: " + err.Error())
		}
	}

	go func() {
		var turnErr error
		defer s.turns.Done()
		defer func() {
			if limits.Cost > 0 {
				s.endSpend(turn)
			}
			end := turnOutcome(ctx, turnErr)
			if end.Outcome != "completed" && end.Outcome != "canceled" {
				end.Where = s.whereStopped(first)
				if kept := s.restoreKept(turnErr); kept != "" {
					end.Where += "; " + kept
				}
			}
			s.recordChanges(first)
			_, _ = s.Record(log.KindTurnEnd, end)
			s.flushOutput()
			cancel()
			// A queued message starts the next turn with the session still
			// busy, unless failed storage paused delivery.
			if !s.endTurn() {
				s.Emit(event.Event{Kind: event.Status, Payload: event.StatusInfo{State: "idle"}})
			}
		}()
		if run != nil {
			run.SpendBefore = s.lifetimeSpend()
			if _, err := s.Record(log.KindScheduleRun, *run); err != nil {
				turnErr = err
				return
			}
		}
		if err := work(ctx); err != nil {
			turnErr = err
			if ctx.Err() != nil {
				err = context.Cause(ctx)
				turnErr = err
				_, _ = s.Record(log.KindNote, log.Note{Text: err.Error()})
			}
			s.Emit(event.Event{Kind: event.Error, Payload: event.ErrorInfo{Err: err.Error()}})
		}
	}()
}

// endTurn ends the turn: a model chosen while it ran is applied first, while
// the session is still busy, so no turn can start on the model it replaces,
// and busy ends under the same lock that saw nothing queued (SetModel queues
// only while busy, and holds modelMu). The choice stays queued, as the state
// reports it, until it has been applied or has failed to be: applyQueued
// clears it together with the change it makes.
//
// Unless a log error paused delivery, a message queued behind the turn
// (Queue, Correct, Steer) runs next, on the model
// just applied, and busy is never cleared between the two, so no other send
// slips in and no client sees the session idle. endTurn reports whether it
// started such a turn; the caller then does not announce idle, since the next
// turn's end will.
func (s *Session) endTurn() (continued bool) {
	s.modelMu.Lock()
	defer s.modelMu.Unlock()
	for {
		s.mu.Lock()
		queued := s.queued
		if queued != nil {
			s.mu.Unlock()
			s.applyQueued(*queued)
			continue
		}
		if len(s.sends) == 0 || s.queuePaused {
			s.busy = false
			s.turnCancel = nil
			s.mu.Unlock()
			return false
		}
		text := s.sends[0].text
		s.sends = s.sends[1:]
		s.queueRev++
		s.launchLocked(s.sendWork(text, false), nil)
		s.announceQueue()
		return true
	}
}

// What keeps the session from starting a turn, an attachment or a change
// to it now (busyWith).
const (
	holdFree       = iota // nothing: it may start
	holdClosed            // the session is closing or closed
	holdTurn              // a turn is running
	holdAttachment        // an attachment is being added
	holdSwitch            // a model or judge change holds the idle session
)

// busyWith says what keeps a turn, an attachment or a change from starting
// now, so the places that start one (a turn, beginAttach, beginSwitch and
// holdIdle) share one test and a new kind of hold is added here and not in
// four places; each keeps its own wording of what to do instead. s.mu is
// held.
func (s *Session) busyWith() int {
	switch {
	case s.closed || s.closing:
		return holdClosed
	case s.busy:
		return holdTurn
	case s.attaching:
		return holdAttachment
	case s.switching:
		return holdSwitch
	}
	return holdFree
}

// holdSwitching holds the idle session for a change that cannot be written
// with s.mu held (Record emits, and Emit takes it): no turn or attachment
// starts until the function it returns is called, and Close waits for it.
// s.mu is held, and busyWith said holdFree.
func (s *Session) holdSwitching() (done func()) {
	s.switching = true
	s.turns.Add(1)
	return func() {
		s.mu.Lock()
		s.switching = false
		s.mu.Unlock()
		s.turns.Done()
	}
}

// Queued is the messages queued behind the running turn now, the next
// first, with the revision of the queue they are.
func (s *Session) Queued() event.QueueInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	texts := make([]string, len(s.sends))
	for i, msg := range s.sends {
		texts[i] = msg.text
	}
	return event.QueueInfo{Revision: s.queueRev, Messages: texts}
}

// announceQueue tells every client what the queue holds after a change,
// whichever client made it: the queue is the daemon's, and a client that
// showed only what it queued itself showed another's messages nowhere until
// they started. Announcements are made one at a time, each of the queue as
// it is when it is made, so they reach clients in the order of the changes.
// s.mu is not held.
func (s *Session) announceQueue() {
	s.queueMu.Lock()
	defer s.queueMu.Unlock()
	s.Emit(event.Event{Kind: event.Queue, Payload: s.Queued()})
}

// Busy reports whether a turn is running.
func (s *Session) Busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.busy
}

// Abort cancels the running turn, if any: the model request is dropped, a
// running tool is killed, a pending confirm is answered "no". An attachment
// waiting for its confirm is not attached. Messages queued behind the turn
// are discarded: Stop stops everything the person had waiting.
func (s *Session) Abort() {
	s.mu.Lock()
	// A correction delivery already recording must not put discarded work back.
	s.stopRev++
	s.queuePaused = false
	discarded := len(s.sends) > 0
	if discarded {
		s.sends = nil
		s.queueRev++
	}
	cancel, attach := s.turnCancel, s.attachCancel
	s.mu.Unlock()
	if discarded {
		s.announceQueue()
	}
	if cancel != nil {
		cancel()
	}
	if attach != nil {
		attach()
	}
}

// Eval evaluates Scheme with user origin, unrecorded and without taking the
// session: for the tests and the exfiltration suite, which drive an idle
// session directly. A front-end uses StartEval.
func (s *Session) Eval(ctx context.Context, src string) (scheme.Value, error) {
	defer s.flushOutput()
	return s.interp.EvalString(scheme.WithOrigin(ctx, scheme.OriginUser), src)
}

// Close ends the session: aborts a running turn, writes session.end, closes
// the log and the events channel.
func (s *Session) Close() error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closing = true // no new Send may race with the wait
		s.mu.Unlock()
		s.Abort()
		// The frontend must keep draining until the channel closes. Busy alone
		// cannot prove completion: the turn still owes its final idle event.
		s.turns.Wait()
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		if s.procs != nil {
			s.procs.Close()
		}
		if s.terms != nil {
			s.terms.Close()
		}
		// The browser and contained MCP servers stop before session.end,
		// so their last proxy reports are recorded; so does the work box,
		// with what is left running in it.
		s.closeBrowser()
		s.closeMCP()
		s.closeBox()
		// Nothing runs in the worktree any more: it can go if that loses
		// nothing.
		s.closeWorktree()
		_, _ = s.logw.Append(log.KindSessionEnd, log.SessionEnd{Reason: "closed"})
		s.closeErr = s.logw.Close()
		// In sandbox mode (ADR 55) what the session's commands started in the
		// background goes on, with TMPDIR set to the scratch directory: a
		// server whose temporary files went there would fail once it was
		// gone, and the machine is thrown away with it anyway.
		if !s.opts.Sandbox {
			removeScratch(s.scratch)
		}
		close(s.out)
	})
	return s.closeErr
}

// evalScheme is the SchemeEval guard.WithSchemeEval uses to run a
// register-check predicate.
func (s *Session) evalScheme(ctx context.Context, proc scheme.Value, args []scheme.Value) (scheme.Value, error) {
	return s.interp.Apply(ctx, proc, args)
}
