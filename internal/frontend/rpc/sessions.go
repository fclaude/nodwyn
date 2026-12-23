package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/fclaude/nodwyn/internal/binding"
	"github.com/fclaude/nodwyn/internal/budget"
	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/core"
	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/frontend/run"
	"github.com/fclaude/nodwyn/internal/llm"
	"github.com/fclaude/nodwyn/internal/log"
)

type ownedSession struct {
	session *core.Session
	driver  *run.Driver
	drained chan struct{}
	stream  *eventStream
}

// Lifecycle operations are serialized. This keeps construction, ownership and
// closing atomic across clients without teaching core about connections.
type server struct {
	options       core.Options
	schedulerLock *os.File
	scheduleSkips map[string]deferredSkip
	mu            sync.Mutex
	sessions      map[string]ownedSession
	watch         stateWatch
	// authorizations are the OAuth2 authorizations started from the
	// console (credentials.go).
	authorizations map[string]*authorization
	// resuming holds, for each task being resumed without the lock, a
	// channel closed when that resume is done.
	resuming map[string]chan struct{}
	// reopening are those of them that a client sees open all the while
	// (reopen).
	reopening map[string]bool
	// notify shows a notice on this computer's desktop (WithNotify): nil
	// in tests and in the browser demo, so neither ever shows one.
	// notifyOn is notify.desktop, read by the sessions' drain goroutines,
	// which do not hold mu.
	notify   func(title, body string) error
	notifyOn atomic.Bool
	// keysTold says a locked keychain stopping a scheduled run has been
	// told on the desktop since the keychain was last unlocked.
	keysTold bool
	// push sends a notice to the browsers of paired devices that asked for
	// it (WithPush): nil in the browser demo and most tests. pushes are the
	// notices being sent.
	push   func(context.Context, PushNotice)
	pushes sync.WaitGroup
	// runs are the goroutines waiting for a run to end (startRun).
	runs sync.WaitGroup
	// login is where this computer's login item goes and the nodwyn it
	// runs (WithStartup); a daemon without it offers none.
	login *loginItem
	// ctx ends when Serve is told to stop, and every wait on the network a
	// method makes without the lock ends with it (base). closing is set once
	// the sessions are being closed, which a session made after that does not
	// outlive (own).
	ctx     context.Context
	closing bool
}

// base is the context of work a method starts on its own: it ends at
// shutdown, so a slow provider or a long download does not keep the daemon
// from closing its sessions.
func (s *server) base() context.Context {
	if s.ctx == nil {
		return context.Background()
	}
	return s.ctx
}

// slow runs work without the lifecycle lock, as the model probes do: making
// a session can take a while (a worktree is checked out, with the repository's
// hooks and filters), winding one down waits for its turn, and a key
// derivation or a call to a provider takes seconds, so other methods go on
// meanwhile. Serve closes the sessions only after every method has returned,
// so one made meanwhile is not missed. A task named by id is marked as being
// resumed while work runs, so a second resume or scheduled run of it waits
// for this one instead of racing it; work is then to start, resume or close
// that task. The lock is taken again even when work panics, so the method's
// own unlock finds it held and dispatchSafely fails only that call: unlocking
// an unlocked mutex is a fatal error no recover catches.
func (s *server) slow(id string, work func()) {
	var done chan struct{}
	if id != "" {
		done = make(chan struct{})
		if s.resuming == nil {
			s.resuming = make(map[string]chan struct{})
		}
		s.resuming[id] = done
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if id != "" {
			delete(s.resuming, id)
			close(done)
		}
	}()
	work()
}

// settled waits, without the lifecycle lock, while a task is being closed or
// opened (slow), and says whether it waited: what it read before may have
// changed.
func (s *server) settled(id string) bool {
	waited := false
	for s.resuming[id] != nil {
		done := s.resuming[id]
		s.mu.Unlock()
		<-done
		s.mu.Lock()
		waited = true
	}
	return waited
}

type sessionInfo struct {
	ID           string    `json:"id"`
	Repo         string    `json:"repo"`
	Open         bool      `json:"open"`
	Busy         bool      `json:"busy"`
	FirstMessage string    `json:"first_message"`
	LastEvent    time.Time `json:"last_event"`
	InFlight     bool      `json:"in_flight"`
	Truncated    bool      `json:"truncated"`
	// Additive (ADR 30): what a task list shows. Changes names the files the
	// task changed (core.SessionInfo) and Changed counts them, absent when
	// only the writes the guard allowed are known; Run is the live run when
	// this daemon drives one, else the last recorded run.state.
	Title   string     `json:"title"`
	Started time.Time  `json:"started"`
	Changes []string   `json:"changes"`
	Changed *int       `json:"changed,omitempty"`
	Run     *run.State `json:"run,omitempty"`
	// Archived: a person put the session away (ADR 39).
	Archived bool `json:"archived"`
	// Worktree is the git worktree made for the session, whose path is
	// Repo; a list groups the task under its repository (ADR 34).
	Worktree *log.Worktree  `json:"worktree,omitempty"`
	Schedule *scheduleState `json:"schedule,omitempty"`
}

// budgetInfo is what a session's next turn is limited to, 0 for none: Wall in
// nanoseconds, Cost, the task's spend limit, in millionths of a US dollar.
type budgetInfo struct {
	ToolCalls ceiling `json:"tool_calls"`
	Tokens    ceiling `json:"tokens"`
	Actions   ceiling `json:"actions"`
	Wall      ceiling `json:"wall_ns"`
	Cost      ceiling `json:"cost"`
}

// ceiling is one limit as clients read it. Soft is always Hard: a console of
// another version, on a linked host, draws its meters against soft.
type ceiling struct {
	Soft int64 `json:"soft"`
	Hard int64 `json:"hard"`
}

type sessionDetails struct {
	Bindings []binding.Binding `json:"bindings"`
	ID       string            `json:"id"`
	Repo     string            `json:"repo"`
	Busy     bool              `json:"busy"`
	Tools    []llm.Tool        `json:"tools"`
	Budgets  budgetInfo        `json:"budgets"`
	// Model is the model this conversation talks to now (ADR 40): the
	// configured or chosen one, never a key.
	Model core.ModelState `json:"model"`
	// ApproveAll: "don't ask" is on, ordinary writes and commands approved
	// without a prompt (session.approve_all), turned on by ApproveActor.
	ApproveAll   bool   `json:"approve_all"`
	ApproveActor string `json:"approve_actor,omitempty"`
	// ApproveAllOffered: Settings offers the switch (approval.dont_ask),
	// so session.approve_all may turn it on; the console shows it only
	// then, or while it is on.
	ApproveAllOffered bool `json:"approve_all_offered"`
	// Workspace is the folders outside the root the session may use, as the
	// workspace list named them when it opened (ADR 22).
	Workspace config.Workspace `json:"workspace"`
	// Git says a git work tree is the undo at the root; otherwise nodwyn
	// keeps previous versions of files it replaces.
	Git bool `json:"git"`
	// MCP is what the session made of each configured server.
	MCP []core.MCPServer `json:"mcp"`
	// Worktree is the git worktree Repo is, made for this session (ADR 34).
	Worktree *log.Worktree `json:"worktree,omitempty"`
	// Judge is the judge the task asks now (ADR 47); its server is empty
	// when it has none.
	Judge core.JudgeState `json:"judge"`
	// Delegates are the models the task's model may hand work to (ADR 27,
	// amended 2026-10-09); none unless the task was opened with some.
	Delegates []string `json:"delegates"`
	// Labels are what every model the task asks must be labelled (ADR 71);
	// none unless a folder it can read has a label.
	Labels []string `json:"labels"`
	// Limits are the task's own limits (ADR 49, amended 2026-10-27), each
	// one left out none; Budgets are what its next turn starts from, with a
	// scheduled run's spend limit in place of the task's, which holds too.
	Limits   budget.Task `json:"limits"`
	RunSpend *float64    `json:"run_spend,omitempty"`
}

func (s *server) details(session *core.Session) sessionDetails {
	// The session's own limits: a run's spend limit is its own.
	limits := session.Limits()
	at := func(n int64) ceiling { return ceiling{Soft: n, Hard: n} }
	all, allActor := session.ApproveAll()
	taskLimits, _ := session.TaskLimits()
	var runSpend *float64
	if cost, ok := session.RunSpend(); ok {
		runSpend = &cost
	}
	return sessionDetails{RunSpend: runSpend, Limits: taskLimits, Bindings: session.Bindings(), ID: session.ID(), Repo: session.Repo(), Busy: session.Busy() || s.sessions[session.ID()].driver.Active(), Tools: session.Tools(), Budgets: budgetInfo{at(limits.ToolCalls), at(limits.Tokens), at(limits.Actions), at(limits.Wall), at(limits.Cost)}, Model: session.Model(), ApproveAll: all, ApproveActor: allActor, ApproveAllOffered: s.options.Config.Approval.DontAsk, Workspace: session.Workspace(), Git: isGit(session.Repo()), MCP: orEmpty(session.MCP()), Worktree: session.Worktree(), Judge: session.Judge(), Delegates: orEmpty(session.Delegates()), Labels: orEmpty(session.Labels())}
}

func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

func isGit(root string) bool {
	_, err := os.Stat(filepath.Join(root, ".git"))
	return err == nil
}

// idle finds the open session id names for a method that changes it or
// reads what only a session at rest can answer, and refuses while a run
// drives it. doing completes "Stop the active run before ".
func (s *server) idle(id, doing string) (ownedSession, *rpcError) {
	if id == "" {
		return ownedSession{}, failure(-32602, "id is required")
	}
	owned, ok := s.sessions[id]
	if !ok {
		return ownedSession{}, failure(-32002, "Session is not open in this daemon")
	}
	if owned.driver.Active() {
		return ownedSession{}, failure(-32000, "Stop the active run before "+doing)
	}
	return owned, nil
}

// handler is one RPC method. Every handler runs with s.mu held and with
// the client already past hello, so none of them repeats those checks.
type handler func(*server, request, *peer) (any, *rpcError)

// methodTable is the dispatch. It is the one place a method name turns
// into behaviour; protocol.methods advertises the same set, and a test
// holds the two together.
var methodTable = map[string]handler{
	"run.start":                    (*server).run,
	"run.info":                     (*server).run,
	"run.stop":                     (*server).run,
	"run.resume":                   (*server).run,
	"session.policy.read":          (*server).policy,
	"session.policy.write":         (*server).policy,
	"session.answer":               (*server).answer,
	"session.secret":               (*server).answer,
	"session.binding.create":       (*server).answer,
	"session.approve_all":          (*server).approveAll,
	"session.watch":                (*server).subscribeState,
	"session.showing":              (*server).showing,
	"session.list":                 (*server).list,
	"attention.list":               (*server).attentionList,
	"notes.read":                   (*server).notesRead,
	"index.status":                 (*server).indexStatus,
	"index.forget":                 (*server).indexStatus,
	"hosts.project.list":           (*server).projectHosts,
	"hosts.project.remove":         (*server).projectHosts,
	"trust.read":                   (*server).trustMethod,
	"trust.set":                    (*server).trustMethod,
	"session.notes.write":          (*server).notesWrite,
	"models.status":                (*server).modelsStatus,
	"models.offered":               (*server).modelsOffered,
	"models.published":             (*server).modelsPublished,
	"keychain.status":              (*server).keychain,
	"keychain.create":              (*server).keychain,
	"keychain.unlock":              (*server).keychain,
	"keychain.passphrase":          (*server).keychain,
	"credentials.list":             (*server).credentialsMethod,
	"credentials.add":              (*server).credentialsMethod,
	"credentials.replace":          (*server).credentialsMethod,
	"credentials.remove":           (*server).credentialsMethod,
	"credentials.bind":             (*server).credentialsMethod,
	"credentials.unbind":           (*server).credentialsMethod,
	"credentials.authorize":        (*server).credentialsMethod,
	"credentials.authorize.finish": (*server).credentialsMethod,
	"settings.read":                (*server).settingsMethod,
	"settings.control.write":       (*server).settingsMethod,
	"settings.provider.write":      (*server).providerWrite,
	"settings.provider.remove":     (*server).providerRemove,
	"settings.model.write":         (*server).modelWrite,
	"settings.model.remove":        (*server).modelRemove,
	"models.test":                  (*server).modelTest,
	"settings.docs.write":          (*server).docsSettingsMethod,
	"settings.write":               (*server).settingsWrite,
	"workspace.list":               (*server).workspaces,
	"workspace.forgotten":          (*server).workspaces,
	"folder.list":                  (*server).folderList,
	"workspace.active":             (*server).workspaces,
	"newtask.last":                 (*server).newTaskLast,
	"workspace.save":               (*server).workspaces,
	"workspace.remove":             (*server).workspaces,
	"versions.list":                (*server).versions,
	"versions.diff":                (*server).versions,
	"document.preview":             (*server).documentPreview,
	"session.restore":              (*server).versions,
	"session.undo_turn":            (*server).undoTurn,
	"session.attach":               (*server).attach,
	"mcp.list":                     (*server).mcpMethod,
	"mcp.inspect":                  (*server).mcpMethod,
	"mcp.save":                     (*server).mcpMethod,
	"mcp.approve":                  (*server).mcpMethod,
	"mcp.remove":                   (*server).mcpMethod,
	"mcp.runtime":                  (*server).mcpMethod,
	"mcp.pull":                     (*server).mcpMethod,
	"session.open":                 (*server).open,
	"worktree.open":                (*server).open,
	"worktree.diff":                (*server).worktreeDiff,
	"worktree.review":              (*server).worktreeReview,
	"session.resume":               (*server).resume,
	"session.model.set":            (*server).model,
	"session.judge.set":            (*server).judge,
	"session.limits.set":           (*server).limitsSet,
	"session.info":                 (*server).info,
	"session.totals":               (*server).totals,
	"spend.read":                   (*server).spendRead,
	"schedule.next":                (*server).nextSchedule,
	"schedule.read":                (*server).readSchedule,
	"schedule.set":                 (*server).setSchedule,
	"schedule.pause":               (*server).pauseSchedule,
	"schedule.run":                 (*server).runSchedule,
	"startup.read":                 (*server).startupMethod,
	"startup.write":                (*server).startupMethod,
	"session.close":                (*server).closeSession,
	"session.rename":               (*server).rename,
	"session.archive":              (*server).archive,
	"session.delete":               (*server).deleteSession,
	"session.abort":                (*server).abort,
	"session.unsubscribe":          (*server).unsubscribeSession,
	"session.eval":                 (*server).eval,
	"session.send":                 (*server).send,
	"session.run":                  (*server).runSession,
	"session.subscribe":            (*server).subscribe,
	"log.read":                     (*server).readLog,
	"conversation.search":          (*server).searchConversation,
	"log.context":                  (*server).readContext,
	"log.runs":                     (*server).readRuns,
	"host.list":                    (*server).hostMethod,
	"host.link":                    (*server).hostMethod,
	"host.unlink":                  (*server).hostMethod,
	"host.connect":                 (*server).hostMethod,
	"host.attach":                  (*server).hostMethod,
}

func (s *server) dispatch(req request, client *peer) (any, *rpcError) {
	if req.Method == "hello" {
		var p helloParams
		if err := params(req.Params, &p, "protocol", "via", "passkey", "owner"); err != nil {
			return nil, err
		}
		if p.Protocol != ProtocolVersion {
			return nil, failure(-32001, "Unsupported protocol version")
		}
		if p.Passkey != "" && (p.Via == "" || !passkeyName.MatchString(p.Passkey)) {
			return nil, failure(-32602, "passkey names the passkey of a device given by via, such as laptop")
		}
		if p.Owner && (p.Via == "" || p.Passkey != "") {
			return nil, failure(-32602, "owner requires via and is separate from passkey")
		}
		if p.Via != "" {
			if client.ready || !viaName.MatchString(p.Via) {
				return nil, failure(-32602, "via must be a short name such as web:phone, given once")
			}
			client.actor += " via " + p.Via
			client.via = p.Via
			// A device whose person proved themself with a passkey makes this
			// computer's choices (ADR 30, amended 2026-10-17). The claim needs
			// no proof here: a same-user client that claims nothing at all
			// already has every method, so it raises nobody above that.
			if p.Passkey != "" {
				client.actor += " passkey:" + p.Passkey
			} else if p.Owner {
				client.actor += " owner:terminal"
			} else {
				client.device = true
			}
		}
		// The handshake is immutable before asynchronous attachments begin.
		// A repeated hello reads it without racing their readiness check.
		if !client.ready {
			client.ready = true
		}
		host, _ := os.Hostname()
		account := fmt.Sprint(os.Geteuid())
		if owner, err := user.LookupId(account); err == nil {
			account = owner.Username
		}
		return helloResult{ProtocolVersion, s.options.Version, methods, client.actor, host, account}, nil
	}
	if !client.ready {
		return nil, failure(-32001, "hello required before session methods")
	}
	call, ok := methodTable[req.Method]
	if !ok {
		return nil, failure(-32601, "Method not found")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if id := taskOf(req.Params); id != "" && !strings.HasPrefix(req.Method, "run.") {
		// What is asked of a task whose run just ended is asked of the chat
		// it becomes, not of the unattended session about to be closed.
		if s.reopening[id] {
			s.settled(id)
		}
		s.attend(id)
	}
	return call(s, req, client)
}

// taskOf is the task a request names, "" for none.
func taskOf(raw json.RawMessage) string {
	var p struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return ""
	}
	return p.ID
}

// viaName is what a relaying client may claim: a short lower-case label.
var viaName = regexp.MustCompile(`^[a-z][a-z0-9]*:[a-z0-9][a-z0-9._-]{0,31}$`)

// passkeyName is a passkey's name, which is the name of the device that
// registered it.
var passkeyName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)

// store reads session logs from disk, for the methods that answer about
// sessions this daemon does not have open.
func (s *server) store() core.Store { return core.Store{Dir: s.options.Paths.SessionsDir} }

// session decodes an id parameter and finds the open session it names.
func (s *server) session(req request) (ownedSession, string, *rpcError) {
	var p idParams
	if err := params(req.Params, &p, "id"); err != nil {
		return ownedSession{}, "", err
	}
	if p.ID == "" {
		return ownedSession{}, "", failure(-32602, "id is required")
	}
	owned, open := s.sessions[p.ID]
	if !open {
		return ownedSession{}, p.ID, failure(-32002, "Session is not open in this daemon")
	}
	return owned, p.ID, nil
}

func (s *server) subscribeState(req request, client *peer) (any, *rpcError) {
	if err := params(req.Params, &struct{}{}); err != nil {
		return nil, err
	}
	return s.watch.subscribe(client), nil
}

func (s *server) list(req request, _ *peer) (any, *rpcError) {
	if err := params(req.Params, &struct{}{}); err != nil {
		return nil, err
	}
	// One log that cannot be read leaves the other tasks listed.
	infos, err := core.Readable(s.store().List())
	if err != nil {
		return nil, failure(-32000, err.Error())
	}
	result := make([]sessionInfo, 0, len(infos))
	for _, i := range infos {
		owned, open := s.sessions[i.ID]
		busy := open && (owned.session.Busy() || owned.driver.Active())
		// A task on its way from a run to a chat, or back, is open to a client.
		entry := sessionInfo{ID: i.ID, Repo: i.Repo, Open: open || s.reopening[i.ID], Busy: busy, FirstMessage: i.FirstMessage, LastEvent: i.LastEvent, InFlight: i.InFlight, Truncated: i.Truncated,
			Title: i.Title(), Started: i.Started, Changes: i.Changes, Changed: i.Changed, Archived: i.Archived, Worktree: i.Worktree}
		if entry.Changes == nil {
			entry.Changes = []string{}
		}
		if open && owned.driver != nil {
			state := owned.driver.Info()
			entry.Run = &state
		} else if i.Run != nil {
			entry.Run = &run.State{Task: i.Run.Task, Deadline: i.Run.Deadline, MaxTurns: i.Run.MaxTurns, Turns: i.Run.Turns, Status: i.Run.Status, Reason: i.Run.Reason, Unattended: i.Run.Unattended, AutoApprove: i.Run.AutoApprove, Sandbox: i.Run.Sandbox}
		}
		if state, err := s.scheduleState(i.ID); err == nil && state.Definition != nil {
			entry.Schedule = &state
		}
		result = append(result, entry)
	}
	return result, nil
}

// open starts a session in a folder: session.open in the folder itself,
// worktree.open in a new git worktree of it, on a branch of its own (ADR
// 34), which core makes and refuses for a folder that is not a whole
// repository with a commit. Both take the same model choice (ADR 40).
func (s *server) open(req request, client *peer) (any, *rpcError) {
	var p openParams
	if err := params(req.Params, &p, "repo", "name", "server", "model", "effort", "judge", "delegates", "limits"); err != nil {
		return nil, err
	}
	choice := core.ModelChoice{Name: p.Name, Server: p.Server, Model: p.Model, Effort: p.Effort, Actor: client.actor}
	if why := deviceModelRefusal(client, choice); why != nil {
		return nil, why
	}
	var judge *core.JudgeChoice
	if p.Judge != nil {
		if why := client.refuseDevice("The judge a task asks is chosen on the computer nodwyn runs on, not from a paired device"); why != nil {
			return nil, why
		}
		judge = &core.JudgeChoice{Server: *p.Judge, Actor: client.actor}
	}
	var delegates *core.DelegateChoice
	if len(p.Delegates) > 0 {
		// Where a task's work may go is this computer's choice, as its model
		// and judge are (ADR 30).
		if why := client.refuseDevice("The models a task may delegate to are chosen on the computer nodwyn runs on, not from a paired device"); why != nil {
			return nil, why
		}
		delegates = &core.DelegateChoice{Models: p.Delegates, Actor: client.actor}
	}
	var limits *core.LimitsChoice
	if p.Limits != nil {
		// Any limit narrows a task that would have none, so a paired
		// device may open one with limits too (ADR 49, amended 2026-10-27).
		if err := p.Limits.Validate(); err != nil {
			return nil, failure(-32602, "limits: "+err.Error())
		}
		limits = &core.LimitsChoice{Limits: *p.Limits, Actor: client.actor}
	}
	if err := s.folder("repo", p.Repo); err != nil {
		return nil, err
	}
	if why := s.lockedKeyRefusal(choice); why != "" {
		return nil, failure(-32000, why)
	}
	options := s.options
	options.Repo = p.Repo
	options.Model = choice
	options.Judge = judge
	options.Delegates = delegates
	options.Limits = limits
	options.Worktree = req.Method == "worktree.open"
	var session *core.Session
	var err error
	s.slow("", func() { session, err = core.New(options) })
	if err != nil {
		return nil, failure(-32000, err.Error())
	}
	s.own(session)
	return s.details(session), nil
}

// resume opens a session that exists on disk; one already open is simply
// described, so a client may call resume without checking first.
func (s *server) resume(req request, _ *peer) (any, *rpcError) {
	owned, id, err := s.session(req)
	// Another client is resuming it: wait for that, then describe what it
	// opened, as for a task already open.
	if err != nil && s.settled(id) {
		owned, id, err = s.session(req)
	}
	if err == nil {
		return s.details(owned.session), nil
	}
	if id == "" {
		return nil, err
	}
	if why := s.lockedKeyRefusal(core.ModelChoice{}); why != "" {
		return nil, failure(-32000, why)
	}
	options := s.options
	options.Repo = ""
	// As open does, without the lifecycle lock: a resume may make the
	// task's worktree again.
	var session *core.Session
	var resumeErr error
	s.slow(id, func() { session, resumeErr = core.Resume(options, id) })
	if resumeErr != nil {
		return nil, failure(-32000, resumeErr.Error())
	}
	s.own(session)
	return s.details(session), nil
}

// session.model.set moves a conversation to another model, from its next turn
// on (ADR 40). It names a [models.NAME] entry, config.toml's [control] model,
// or a model on a configured [servers.NAME]; the conversation's key does not
// change, and every request still checks its binding. It is this computer's
// act: another device steers an open task but does not decide where its
// content goes next (ADR 30).
func (s *server) model(req request, client *peer) (any, *rpcError) {
	var p modelSetParams
	if err := params(req.Params, &p, "id", "name", "server", "model", "effort"); err != nil {
		return nil, err
	}
	if p.ID == "" {
		return nil, failure(-32602, "id is required")
	}
	if p.Name == "" && p.Server == "" && p.Model == "" {
		return nil, failure(-32602, "give the name of a configured model, or a server and the model on it")
	}
	choice := core.ModelChoice{Name: p.Name, Server: p.Server, Model: p.Model, Effort: p.Effort, Actor: client.actor}
	if why := deviceModelRefusal(client, choice); why != nil {
		return nil, why
	}
	owned, rerr := s.idle(p.ID, "switching the model")
	if rerr != nil {
		return nil, rerr
	}
	state, err := owned.session.SetModel(choice)
	if err != nil {
		return nil, failure(-32000, err.Error())
	}
	return state, nil
}

// judge is session.judge.set: a task's judge, from its next question (ADR
// 47). The judge is shown the task's plan and commands, so where they go is
// this computer's choice, as a model's is (ADR 30), and a run, whose judge
// may be answering its confirms, keeps the one it started with.
func (s *server) judge(req request, client *peer) (any, *rpcError) {
	var p judgeSetParams
	if err := params(req.Params, &p, "id", "judge"); err != nil {
		return nil, err
	}
	if p.ID == "" {
		return nil, failure(-32602, "id is required")
	}
	if why := client.refuseDevice("The judge a task asks is chosen on the computer nodwyn runs on, not from a paired device"); why != nil {
		return nil, why
	}
	owned, rerr := s.idle(p.ID, "choosing the judge")
	if rerr != nil {
		return nil, rerr
	}
	// The task may be given a judge set up since it opened.
	state, err := owned.session.SetJudgeFrom(s.options.Config, p.Judge, client.actor)
	if err != nil {
		return nil, failure(-32000, err.Error())
	}
	return state, nil
}

// limitsSet is session.limits.set: it replaces a task's limits, from its
// next turn (ADR 49, amended 2026-10-27); a run keeps the limits it
// started with. A paired device may add a limit or lower one, which only
// stops a turn sooner, and nothing else: raising or removing one lets a
// turn run longer with nobody stopping it, and that is this computer's
// choice (ADR 30).
func (s *server) limitsSet(req request, client *peer) (any, *rpcError) {
	var p limitsSetParams
	if err := params(req.Params, &p, "id", "limits"); err != nil {
		return nil, err
	}
	if p.ID == "" {
		return nil, failure(-32602, "id is required")
	}
	if err := p.Limits.Validate(); err != nil {
		return nil, failure(-32602, "limits: "+err.Error())
	}
	owned, rerr := s.idle(p.ID, "changing the task's limits")
	if rerr != nil {
		return nil, rerr
	}
	if was, _ := owned.session.TaskLimits(); !p.Limits.Within(was) {
		if why := client.refuseDevice("A paired device may add a limit to a task or lower one; raising or removing one is done on the computer nodwyn runs on"); why != nil {
			return nil, why
		}
	}
	if err := owned.session.SetLimits(p.Limits, client.actor); err != nil {
		return nil, failure(-32000, err.Error())
	}
	limits, _ := owned.session.TaskLimits()
	return limits, nil
}

// deviceModelRefusal says why a paired device may not choose the model a
// conversation talks to, opening it or moving it: where its content goes is
// chosen on the computer nodwyn runs on (ADR 30, ADR 40). A device opens a
// task on config.toml's [control] model.
func deviceModelRefusal(client *peer, c core.ModelChoice) *rpcError {
	if c.Name == "" && c.Server == "" && c.Model == "" && c.Effort == "" {
		return nil
	}
	return client.refuseDevice("The model a task talks to is chosen on the computer nodwyn runs on, not from a paired device")
}

func (s *server) info(req request, _ *peer) (any, *rpcError) {
	owned, _, err := s.session(req)
	if err != nil {
		return nil, err
	}
	return s.details(owned.session), nil
}

// spendParams ask what every task's requests cost from since, at most
// maxSpendDays before now.
type spendParams struct {
	Since time.Time `json:"since"`
}

// maxSpendDays bounds how far back spend.read adds up: Home asks for the
// last seven days, by its own clock, and a reply covers one hour per entry.
const maxSpendDays = 31

// spendRead answers spend.read: what every task's model and judge requests
// cost by the hour from since, closed tasks included, from each log's index
// (Store.Spend). It never resumes or executes a session.
func (s *server) spendRead(req request, _ *peer) (any, *rpcError) {
	var p spendParams
	if err := params(req.Params, &p, "since"); err != nil {
		return nil, err
	}
	if p.Since.IsZero() || p.Since.After(time.Now()) || time.Since(p.Since) > maxSpendDays*24*time.Hour {
		return nil, failure(-32602, fmt.Sprintf("since is a time in the last %d days", maxSpendDays))
	}
	result, err := s.store().Spend(p.Since)
	if err != nil {
		return nil, failure(-32000, err.Error())
	}
	return result, nil
}

// totals also reads closed tasks; it never resumes or executes a session.
func (s *server) totals(req request, _ *peer) (any, *rpcError) {
	var p idParams
	if err := params(req.Params, &p, "id"); err != nil {
		return nil, err
	}
	if p.ID == "" {
		return nil, failure(-32602, "id is required")
	}
	result, err := s.store().Totals(p.ID)
	if err != nil {
		return nil, failure(-32000, err.Error())
	}
	return result, nil
}

func (s *server) abort(req request, _ *peer) (any, *rpcError) {
	owned, _, err := s.session(req)
	if err != nil {
		return nil, err
	}
	owned.driver.Stop()
	owned.session.Abort()
	return struct{}{}, nil
}

func (s *server) unsubscribeSession(req request, client *peer) (any, *rpcError) {
	owned, _, err := s.session(req)
	if err != nil {
		return nil, err
	}
	owned.stream.mu.Lock()
	delete(owned.stream.subscribers, client)
	owned.stream.mu.Unlock()
	return struct{}{}, nil
}

func (s *server) closeSession(req request, _ *peer) (any, *rpcError) {
	owned, id, err := s.session(req)
	if err != nil {
		return nil, err
	}
	// The session leaves the list at once; winding it down waits for its turn,
	// which no other client should wait for.
	delete(s.sessions, id)
	var closeErr error
	s.slow(id, func() { closeErr = s.wind(owned) })
	if closeErr != nil {
		return nil, failure(-32000, closeErr.Error())
	}
	return struct{}{}, nil
}

// maxName bounds the name a person gives a session: a line in a list.
const maxName = 120

// rename names a session (ADR 39). An open session records the name in its
// own log, so a console showing it hears of it; a closed one is named
// through the store, whose lock refuses a session another process has open.
func (s *server) rename(req request, client *peer) (any, *rpcError) {
	var p renameParams
	if err := params(req.Params, &p, "id", "title"); err != nil {
		return nil, err
	}
	if p.ID == "" {
		return nil, failure(-32602, "id is required")
	}
	title := strings.Join(strings.Fields(p.Title), " ")
	if utf8.RuneCountInString(title) > maxName {
		return nil, failure(-32602, fmt.Sprintf("A name has at most %d characters", maxName))
	}
	var err error
	if owned, open := s.sessions[p.ID]; open {
		_, err = owned.session.Record(log.KindSessionTitle, log.SessionTitle{Actor: client.actor, Title: title})
	} else {
		err = s.store().Rename(p.ID, title, client.actor)
	}
	if err != nil {
		return nil, failure(-32000, err.Error())
	}
	return struct{}{}, nil
}

// archive puts a closed session away or brings it back (ADR 39). An open
// one is refused: a task that can ask for an answer is never hidden.
func (s *server) archive(req request, client *peer) (any, *rpcError) {
	var p archiveParams
	if err := params(req.Params, &p, "id", "archived"); err != nil {
		return nil, err
	}
	if p.ID == "" {
		return nil, failure(-32602, "id is required")
	}
	if _, open := s.sessions[p.ID]; open {
		return nil, failure(-32000, "Close the task before archiving it")
	}
	if p.Archived {
		state, err := s.store().Schedule(p.ID)
		if err != nil {
			return nil, failure(-32000, err.Error())
		}
		if state.Definition != nil {
			def := *state.Definition
			def.Paused, def.Actor, def.After = true, client.actor, state.Cursor
			if err := s.writeSchedule(p.ID, def); err != nil {
				return nil, failure(-32000, err.Error())
			}
		}
	}
	if err := s.store().Archive(p.ID, p.Archived, client.actor); err != nil {
		return nil, failure(-32000, err.Error())
	}
	return struct{}{}, nil
}

// deleteSession removes a closed session's log for good (ADR 39).
func (s *server) deleteSession(req request, _ *peer) (any, *rpcError) {
	var p idParams
	if err := params(req.Params, &p, "id"); err != nil {
		return nil, err
	}
	if p.ID == "" {
		return nil, failure(-32602, "id is required")
	}
	if _, open := s.sessions[p.ID]; open {
		return nil, failure(-32000, "Close the task before deleting it")
	}
	if err := s.store().Delete(p.ID); err != nil {
		return nil, failure(-32000, err.Error())
	}
	return struct{}{}, nil
}

func (s *server) eval(req request, client *peer) (any, *rpcError) {
	var p evalParams
	if err := params(req.Params, &p, "id", "source"); err != nil {
		return nil, err
	}
	if p.ID == "" || p.Source == "" {
		return nil, failure(-32602, "id and nonempty source are required")
	}
	owned, rerr := s.idle(p.ID, "evaluating")
	if rerr != nil {
		return nil, rerr
	}
	if err := owned.session.StartEval(p.Source, client.actor); err != nil {
		return nil, failure(-32000, err.Error())
	}
	return struct{}{}, nil
}

func (s *server) send(req request, _ *peer) (any, *rpcError) {
	var p sendParams
	if err := params(req.Params, &p, "id", "text", "mode"); err != nil {
		return nil, err
	}
	if p.ID == "" || p.Text == "" {
		return nil, failure(-32602, "id and nonempty text are required")
	}
	if p.Mode != "" && p.Mode != "queue" && p.Mode != "steer" {
		return nil, failure(-32602, "mode must be \"queue\" or \"steer\" when it is given")
	}
	owned, rerr := s.idle(p.ID, "sending a message")
	if rerr != nil {
		return nil, rerr
	}
	send := owned.session.Send
	switch p.Mode {
	case "queue":
		send = owned.session.Queue
	case "steer":
		send = owned.session.Steer
	}
	if err := send(p.Text); err != nil {
		return nil, failure(-32000, err.Error())
	}
	return struct{}{}, nil
}

// readRange decodes the paging parameters shared by log.read and
// session.subscribe. through belongs only to log.read.
func readRange(req request, withThrough bool) (readParams, *rpcError) {
	var p readParams
	names := []string{"id", "after", "limit", "latest_run"}
	if withThrough {
		names = append(names, "through")
	}
	if err := params(req.Params, &p, names...); err != nil {
		return p, err
	}
	if p.ID == "" {
		return p, failure(-32602, "id is required")
	}
	if p.LatestRun && p.After != 0 {
		return p, failure(-32602, "latest_run cannot be combined with after")
	}
	if p.Limit == 0 {
		p.Limit = 100
	}
	if p.Limit < 1 || p.Limit > 1000 {
		return p, failure(-32602, "limit must be between 1 and 1000")
	}
	return p, nil
}

func (s *server) subscribe(req request, client *peer) (any, *rpcError) {
	p, err := readRange(req, false)
	if err != nil {
		return nil, err
	}
	owned, ok := s.sessions[p.ID]
	if !ok {
		return nil, failure(-32002, "Session is not open in this daemon")
	}
	result, subErr := owned.stream.subscribe(client, s.store(), p.After, p.Limit, p.LatestRun)
	if subErr != nil {
		return nil, failure(-32000, subErr.Error())
	}
	result.Busy = result.Busy || owned.driver.Active()
	return result, nil
}

func (s *server) readLog(req request, _ *peer) (any, *rpcError) {
	p, err := readRange(req, true)
	if err != nil {
		return nil, err
	}
	var page core.LogPage
	var readErr error
	if p.LatestRun {
		page, readErr = s.store().ReadLatestRun(p.ID, p.Through, p.Limit)
	} else {
		page, readErr = s.store().ReadLog(p.ID, p.After, p.Through, p.Limit)
	}
	if readErr != nil {
		return nil, failure(-32000, readErr.Error())
	}
	return page, nil
}

func (s *server) readRuns(req request, _ *peer) (any, *rpcError) {
	var p runsParams
	if err := params(req.Params, &p, "id", "before", "through", "limit"); err != nil {
		return nil, err
	}
	if p.ID == "" {
		return nil, failure(-32602, "id is required")
	}
	if p.Limit == 0 {
		p.Limit = 10
	}
	if p.Limit < 1 || p.Limit > 100 {
		return nil, failure(-32602, "limit must be between 1 and 100")
	}
	page, err := s.store().ReadRuns(p.ID, p.Before, p.Through, p.Limit)
	if err != nil {
		return nil, failure(-32000, err.Error())
	}
	return page, nil
}

func (s *server) own(session *core.Session, drivers ...*run.Driver) {
	var driver *run.Driver
	if len(drivers) > 0 {
		driver = drivers[0]
	}
	s.adopt(session, driver, &eventStream{session: session, subscribers: make(map[*peer]uint64)})
}

// adopt is own with the stream of clients the session's events go to, which
// a task opened again keeps.
func (s *server) adopt(session *core.Session, driver *run.Driver, stream *eventStream) {
	if s.closing {
		// Made while the daemon was shutting down: nothing will close it
		// later.
		go func() {
			for range session.Events() {
			}
		}()
		_ = session.Close()
		return
	}
	drained := make(chan struct{})
	s.sessions[session.ID()] = ownedSession{session: session, driver: driver, drained: drained, stream: stream}
	s.watch.update(session, true, driver.Active())
	go func() {
		defer close(drained)
		away := awayNotices{s: s, session: session, driver: driver, stream: stream}
		for ev := range session.Events() {
			away.observe(ev)
			if driver != nil {
				driver.Observe(ev)
			}
			if driver.Active() && ev.Kind == event.Status {
				if p, ok := ev.Payload.(event.StatusInfo); ok && p.State == "idle" {
					ev.Payload = event.StatusInfo{State: "run", Detail: "Run active"}
				}
			}
			stream.publish(ev)
			s.watch.update(session, true, driver.Active())
			away.tell()
		}
		away.tell()
		if stream.closed() {
			s.watch.update(session, false)
		}
	}()
}

// reopen closes an open task at rest and opens it again from its log with
// options, which say who answers it: that is settled when a session is made,
// since its prompts and tools follow from it. The clients that show the task
// stay subscribed; the caller hands the session to adopt with owned's stream.
// When it cannot be opened again it stays closed, and they are told so.
func (s *server) reopen(owned ownedSession, options core.Options) (*core.Session, *rpcError) {
	id := owned.session.ID()
	delete(s.sessions, id)
	if s.reopening == nil {
		s.reopening = make(map[string]bool)
	}
	s.reopening[id] = true
	defer delete(s.reopening, id)
	owned.stream.move()
	options.Repo = ""
	options.NoConfirm = false
	options.Moved = true
	var session *core.Session
	var err error
	s.slow(id, func() {
		if err = s.wind(owned); err == nil {
			session, err = core.Resume(options, id)
		}
	})
	owned.stream.settle(session)
	if err != nil {
		s.watch.publish(sessionState{ID: id}, false)
		return nil, failure(-32000, err.Error())
	}
	return session, nil
}

// attend makes a task whose run ended an ordinary chat again. Until
// 2026-12-22 it stayed the unattended session it was, so that a message sent
// to it later, from a phone too, had its questions answered as the run's were:
// no, or yes with --yolo. A sandbox's session stays as it is, for what its
// commands left running (ADR 55), on a machine that is thrown away.
func (s *server) attend(id string) {
	owned := s.sessions[id]
	if owned.driver == nil || owned.driver.Active() || s.closing {
		return
	}
	if state := owned.driver.Info(); state.Sandbox || !(state.Unattended || state.AutoApprove) {
		return
	}
	options := s.options
	options.AutoApprove, options.Unattended = false, false
	if session, err := s.reopen(owned, options); err == nil {
		s.adopt(session, nil, owned.stream)
	}
}

// wind stops a session's run, closes it and waits for its events to drain.
// It waits for the turn, so it runs outside the lifecycle lock (slow).
func (s *server) wind(owned ownedSession) error {
	owned.driver.Stop()
	owned.driver.Wait()
	err := owned.session.Close()
	<-owned.drained
	return err
}

// close ends the authorizations and closes every session. Serve runs it
// beside the wait for the methods still running, since closing a session is
// what ends a wait inside one (an attachment's confirm).
func (s *server) close() error {
	s.mu.Lock()
	s.closing = true
	for _, a := range s.authorizations {
		a.cancel()
	}
	open := s.sessions
	s.sessions = make(map[string]ownedSession)
	s.mu.Unlock()
	var first error
	for _, owned := range open {
		if err := s.wind(owned); err != nil && first == nil {
			first = err
		}
	}
	return first
}
