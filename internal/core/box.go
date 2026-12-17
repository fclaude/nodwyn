package core

// The session's work box (ADR 65): every program the model's work starts
// runs in an operating-system sandbox (internal/sandbox) that reads the
// system and the workspace, writes the workspace, and reaches the network
// only through the session's proxy. Inside it nothing is asked. What
// crosses its edge, a connection to a host the project has not been
// allowed, waits while someone is asked: the person, whose yes adds the
// host to the project's list, or the judge, whose yes lasts for the task
// (approval.network).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/egress"
	"github.com/fclaude/nodwyn/internal/guard"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/sandbox"
)

// registries are the hosts every project's commands reach without asking:
// the package registries, read-only, of the languages nodwyn's users
// build with. github.com is not among them: fetching code from it is
// approved per project.
var registries = []string{
	"proxy.golang.org", "sum.golang.org", "storage.googleapis.com",
	"registry.npmjs.org", "registry.yarnpkg.com",
	"pypi.org", "files.pythonhosted.org",
	"crates.io", "index.crates.io", "static.crates.io",
	"rubygems.org", "index.rubygems.org",
	"repo.maven.apache.org", "repo1.maven.org",
}

// boxKept are the paths of a workspace a command reads but does not write:
// nodwyn's own state in it, the worktrees of the repository's other tasks
// and the versions the file tools kept. Git tracks neither, so no merge,
// checkout or pull needs to write them. Everything else in the workspace is
// the task's, scripts/, the Makefile, CI's definitions and .nodwyn/'s
// tracked files among them (ADR 65, amended 2026-12-17): they were
// read-only until a fast-forward that changed scripts/ stopped half-way,
// and a command could commit a change to any of them through git's index
// all the same. What nodwyn loads from .nodwyn/ it loads only at a
// revision the person reviewed (config.ProjectTrusted).
var boxKept = []string{".nodwyn/worktrees/", ".nodwyn/versions/"}

// boxEgressLimit bounds the box.egress records of a session, as the
// browser's are bounded.
const boxEgressLimit = 200

// openBox opens the session's work box, unless the box is off: in sandbox
// mode (ADR 55), where the machine is the box, or by box.mode or
// NODWYN_BOX. A box that cannot run leaves its reason in boxErr, and every
// command refuses with it.
func (s *Session) openBox() {
	o := s.opts
	if o.Sandbox || o.Config.Box.BoxMode(os.Getenv(config.BoxEnv)) == config.BoxOff {
		return
	}
	hosts, err := newHostAsker(s)
	if err != nil {
		s.boxErr = err
		return
	}
	proxy, err := egress.New(hosts.global, hosts.report)
	if err != nil {
		s.boxErr = err
		return
	}
	proxy.List = "this project's hosts"
	proxy.Ask = hosts.ask
	proxy.Dial = boxDial
	var mounts []sandbox.Mount
	for _, m := range s.workspace.Mounts {
		mounts = append(mounts, sandbox.Mount{Path: m.Path, Write: m.Access == "write"})
	}
	policy := sandbox.Policy{
		ID: s.id, Work: o.Repo, Mounts: mounts, Tmp: s.scratch, Cache: boxCache(s.project()),
		Protected: boxKept, Hidden: privateDirs(o.Paths), Proxy: proxy,
	}
	if o.Config.Box.Backend == config.BoxContainer {
		if policy.Container, err = s.containerBox(hosts); err != nil {
			s.boxErr = err
			s.note("Commands cannot run: " + err.Error() + ".")
			return
		}
	}
	box, err := sandbox.Open(policy)
	if err != nil {
		s.boxErr = err
		s.note("Commands cannot run: " + err.Error() + ". Every command runs in the work box (ADR 65); to run them without it, set [box] mode = \"off\" in config.toml.")
		return
	}
	s.box, s.hosts = box, hosts
}

// containerBox is what a container box needs (ADR 65, amended 2026-12-10):
// the runtime contained MCP servers use, the box's image, the egress proxy
// a container reaches the network through, and the hosts it may reach,
// fixed now: the registries, box.hosts and the project's own.
func (s *Session) containerBox(hosts *hostAsker) (*sandbox.ContainerOptions, error) {
	rt, err := ContainerRuntime(s.opts)
	if err != nil {
		return nil, err
	}
	egressBin, err := EgressBinary(s.opts.Config.MCP)
	if err != nil {
		return nil, err
	}
	reach := slices.Clone(hosts.global)
	list, err := readProjectHosts(hosts.file)
	if err != nil {
		return nil, err
	}
	for _, e := range list.Hosts {
		reach = append(reach, e.Host)
	}
	// The proxy's binary is copied where the runtime may mount it: beside
	// the contained servers' in nodwyn's data directory, or the scratch
	// directory of a session with none.
	egressDir := filepath.Join(s.scratch, "egress")
	if s.opts.Paths.DataDir != "" {
		egressDir = filepath.Join(s.opts.Paths.DataDir, "egress")
	}
	return &sandbox.ContainerOptions{
		Runtime: rt, Image: s.opts.Config.Box.Image, Hosts: reach,
		Egress: egressBin, EgressDir: egressDir, Report: hosts.report,
	}, nil
}

// boxDial connects the box's proxy to a host. A name that resolves to this
// computer or to a link-local address is refused, as the browser's and a
// contained server's proxies refuse it.
func boxDial(ctx context.Context, network, address string) (net.Conn, error) {
	dialer := net.Dialer{Timeout: 10 * time.Second, Control: egress.RefuseLocal}
	return dialer.DialContext(ctx, network, address)
}

// boxCache is the project's caches for its box: Go's, npm's, pip's and
// cargo's, written by its commands and by no one else's. They are in the
// person's cache directory, outside nodwyn's data directory, which no box
// reads.
func boxCache(project string) string {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	sum := projectDir("x", project)
	return filepath.Join(base, "nodwyn", "box", filepath.Base(sum))
}

// closeBox ends the box and every process in it.
func (s *Session) closeBox() {
	if s.box != nil {
		s.box.Close()
	}
	if s.hosts != nil {
		s.hosts.close()
	}
}

// Box reports the session's work box: the backend it runs on, or why
// commands cannot run ("" and nil when the box is off).
func (s *Session) Box() (backend string, err error) {
	if s.box != nil {
		return s.box.Backend(), nil
	}
	return "", s.boxErr
}

// hostAsker decides the box's connections to hosts that are not on the
// list every project has: the project's own list, kept in nodwyn's data
// directory and written only by a person's yes; what the judge allowed for
// this task; and otherwise a question, one per host at a time, which the
// connection waits for.
type hostAsker struct {
	s      *Session
	file   string   // the project's hosts, "" for none
	global []string // registries and box.hosts

	mu      sync.Mutex
	project map[string]bool   // host:port, as egress.Allow keys them
	task    map[string]bool   // the judge's yes, for this task
	refused map[string]string // host:port: why, for the rest of the session
	waiting map[string]*hostWait
	records int
	dropped int
	reached map[string]bool // hosts whose first connection was recorded
}

type hostWait struct {
	done chan struct{}
	ok   bool
	why  string
}

// projectHosts is the project's hosts file.
type projectHosts struct {
	Hosts []projectHost `json:"hosts"`
}

type projectHost struct {
	Host  string    `json:"host"` // host, or host:port
	Actor string    `json:"actor,omitempty"`
	At    time.Time `json:"at"`
}

func newHostAsker(s *Session) (*hostAsker, error) {
	h := &hostAsker{s: s, project: map[string]bool{}, task: map[string]bool{}, refused: map[string]string{}, waiting: map[string]*hostWait{}, reached: map[string]bool{}}
	h.global = append(slices.Clone(registries), s.opts.Config.Box.Hosts...)
	h.file = ProjectHostsFile(s.opts.Paths, s.project())
	list, err := readProjectHosts(h.file)
	if err != nil {
		return nil, err
	}
	var entries []string
	for _, e := range list.Hosts {
		entries = append(entries, e.Host)
	}
	allow, err := egress.Allow(entries)
	if err != nil {
		return nil, fmt.Errorf("core: %s: %w", h.file, err)
	}
	h.project = allow
	return h, nil
}

func readProjectHosts(file string) (projectHosts, error) {
	var list projectHosts
	if file == "" {
		return list, nil
	}
	raw, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return list, nil
	}
	if err != nil {
		return list, err
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return list, fmt.Errorf("core: %s: %w", file, err)
	}
	return list, nil
}

// ProjectHostsFile is where a project's hosts are kept: its folder in
// nodwyn's data directory, never the repository, which could otherwise
// list its own way out. "" without a data directory.
func ProjectHostsFile(paths config.Paths, project string) string {
	dir := projectDir(paths.DataDir, project)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "hosts.json")
}

// ProjectHosts lists the hosts a project's commands may reach besides the
// registries and box.hosts, as people allowed them.
func ProjectHosts(paths config.Paths, project string) ([]string, error) {
	list, err := readProjectHosts(ProjectHostsFile(paths, project))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range list.Hosts {
		out = append(out, e.Host)
	}
	sort.Strings(out)
	return out, nil
}

// RemoveProjectHost takes a host off a project's list. Its sessions open
// later stop reaching it without asking; one open now keeps it until it
// ends.
func RemoveProjectHost(paths config.Paths, project, host string) error {
	file := ProjectHostsFile(paths, project)
	if file == "" {
		return errors.New("core: no data directory")
	}
	list, err := readProjectHosts(file)
	if err != nil {
		return err
	}
	kept := slices.DeleteFunc(list.Hosts, func(e projectHost) bool { return e.Host == host })
	if len(kept) == len(list.Hosts) {
		return fmt.Errorf("core: %s is not on the project's hosts", host)
	}
	list.Hosts = kept
	return writeProjectHosts(file, list)
}

func writeProjectHosts(file string, list projectHosts) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := file + ".part"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// entry is how a host and port are written on the list: the host alone for
// the web's ports, which allows both, else host:port.
func entry(host string, port int) string {
	if port == 443 || port == 80 {
		return host
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// known reports whether host:port is on the project's hosts or was allowed
// for this task, without asking.
func (h *hostAsker) known(host string, port int) bool {
	key := net.JoinHostPort(host, strconv.Itoa(port))
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.project[key] || h.task[key]
}

// ask is the proxy's question about host:port. It holds the connection
// until it is answered.
func (h *hostAsker) ask(ctx context.Context, host string, port int) (bool, string) {
	key := net.JoinHostPort(host, strconv.Itoa(port))
	h.mu.Lock()
	if h.project[key] || h.task[key] {
		h.mu.Unlock()
		return true, ""
	}
	if why, ok := h.refused[key]; ok {
		h.mu.Unlock()
		return false, why
	}
	if w, ok := h.waiting[key]; ok {
		h.mu.Unlock()
		select {
		case <-w.done:
			return w.ok, w.why
		case <-ctx.Done():
			return false, "the connection ended before the question was answered"
		}
	}
	w := &hostWait{done: make(chan struct{})}
	h.waiting[key] = w
	h.mu.Unlock()
	// The question outlives a connection that gives up: the next one to
	// the same host gets its answer.
	w.ok, w.why = h.decide(context.WithoutCancel(ctx), host, port)
	h.mu.Lock()
	delete(h.waiting, key)
	h.mu.Unlock()
	close(w.done)
	return w.ok, w.why
}

// decide asks about host:port as approval.network says: the judge first
// when it is "judge", and the person unless nobody is there.
func (h *hostAsker) decide(ctx context.Context, host string, port int) (bool, string) {
	s := h.s
	key := net.JoinHostPort(host, strconv.Itoa(port))
	name := entry(host, port)
	prompt := guard.Prompt{
		Prim: "network", Args: name, Security: true,
		Reasons: []string{fmt.Sprintf("a program in the task's work box is connecting to %s, which this project has not been allowed; a yes adds it to the project's hosts, for its later tasks too", key)},
	}
	mode := s.approval().Network
	if mode == config.ApproveJudge && s.judgeAvailable() {
		allowed, why := s.judgeCall(ctx, prompt, false)
		h.note(fmt.Sprintf("network: the judge %s %s for this task: %s", map[bool]string{true: "allowed", false: "did not allow"}[allowed], name, why))
		if allowed {
			h.mu.Lock()
			h.task[key] = true
			h.mu.Unlock()
			return true, ""
		}
	}
	if s.opts.unattended() || s.opts.NoConfirm {
		why := fmt.Sprintf("%s is not on this project's hosts and nobody is here to allow it: a person allows it in a task they watch, or adds it to [box] hosts in config.toml", name)
		h.refuse(key, why)
		return false, why
	}
	approval, err := s.ConfirmApproval(ctx, prompt)
	if err != nil {
		return false, "the question was not answered: " + err.Error()
	}
	if !approval.Allowed {
		why := fmt.Sprintf("%s was refused by the person for this task", name)
		h.refuse(key, why)
		h.note("network: " + why)
		return false, why
	}
	if err := h.add(name, approval.Actor); err != nil {
		h.note(fmt.Sprintf("network: %s was allowed but the project's list could not be written: %v", name, err))
	} else {
		h.note(fmt.Sprintf("network: %s was allowed for this project by %s", name, cmpOr(approval.Actor, "the person")))
	}
	return true, ""
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (h *hostAsker) refuse(key, why string) {
	h.mu.Lock()
	h.refused[key] = why
	h.mu.Unlock()
}

// add puts a host on the project's list, in memory and in its file.
func (h *hostAsker) add(name, actor string) error {
	allow, err := egress.Allow([]string{name})
	if err != nil {
		return err
	}
	h.mu.Lock()
	for k := range allow {
		h.project[k] = true
	}
	h.mu.Unlock()
	if h.file == "" {
		return nil
	}
	list, err := readProjectHosts(h.file)
	if err != nil {
		return err
	}
	for _, e := range list.Hosts {
		if e.Host == name {
			return nil
		}
	}
	list.Hosts = append(list.Hosts, projectHost{Host: name, Actor: actor, At: time.Now().UTC()})
	return writeProjectHosts(h.file, list)
}

func (h *hostAsker) note(text string) { _, _ = h.s.Record(log.KindNote, log.Note{Text: text}) }

// report records the proxy's refusals and the first connection to each
// host and port, as box.egress, up to boxEgressLimit records: an install
// connects to its registry hundreds of times.
func (h *hostAsker) report(rep egress.Report) {
	if rep.Listening != "" {
		return
	}
	h.mu.Lock()
	key := net.JoinHostPort(rep.Host, strconv.Itoa(rep.Port))
	if rep.Allowed && h.reached[key] {
		h.mu.Unlock()
		return
	}
	if rep.Allowed {
		h.reached[key] = true
	}
	h.records++
	over := h.records > boxEgressLimit
	if over {
		h.dropped++
	}
	h.mu.Unlock()
	if over {
		return
	}
	host := rep.Host
	if len(host) > 255 {
		host = host[:255] + "…"
	}
	_, _ = h.s.Record(log.KindBoxEgress, log.BrowserEgress{Method: rep.Method, Host: host, Port: rep.Port, Allowed: rep.Allowed, Proxy: true, Reason: rep.Reason})
}

func (h *hostAsker) close() {
	h.mu.Lock()
	dropped := h.dropped
	h.dropped = 0
	h.mu.Unlock()
	if dropped > 0 {
		_, _ = h.s.Record(log.KindBoxEgress, log.BrowserEgress{Dropped: dropped, Reason: fmt.Sprintf("%d more were not recorded", dropped)})
	}
}
