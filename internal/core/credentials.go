package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/fclaude/brote/scheme"
	"github.com/fclaude/nodwyn/internal/binding"
	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/detect/l1"
	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/keychain"
	"github.com/fclaude/nodwyn/internal/llm"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/loop"
)

type secretReply struct {
	value []byte
	actor string
}

type pendingSecret struct {
	ctx   context.Context
	class string
	reply chan secretReply
}

// PromptAndAdd asks the user (masked input) for a secret of the given class
// and stores it in the keychain. It returns the opaque handle. The secret
// value never becomes a Scheme value (ADR 5).
func (s *Session) PromptAndAdd(ctx context.Context, class string) (*scheme.Handle, error) {
	if s.keychain == nil {
		return nil, errors.New("core: no keychain configured")
	}
	// Emit a secret prompt event and wait for the front-end to reply.
	id := "s" + rand.Text()
	ch := make(chan secretReply, 1)

	// Store the pending secret prompt so SecretReply can find it.
	s.secretsMu.Lock()
	s.secrets[id] = pendingSecret{ctx: ctx, class: class, reply: ch}
	s.secretsMu.Unlock()

	defer func() {
		s.secretsMu.Lock()
		delete(s.secrets, id)
		select {
		case unused := <-ch:
			clear(unused.value)
		default:
		}
		s.secretsMu.Unlock()
		s.Emit(event.Event{Kind: event.PromptClosed, Payload: event.Closed{ID: id}})
	}()
	s.Emit(event.Event{Kind: event.PromptSecret, Payload: event.SecretPrompt{ID: id, Class: class}})

	select {
	case reply := <-ch:
		secret := reply.value
		defer clear(secret)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(secret) == 0 {
			return nil, errors.New("core: secret was empty or declined")
		}
		// A class has one credential: registering it again is how a rotated
		// key is pasted, so it replaces the value instead of adding a second
		// that no lookup would ever find.
		var h *scheme.Handle
		var err error
		if h = s.keychain.HandleForClass(class); h != nil {
			err = s.keychain.Replace(h.ID, secret)
		} else {
			h, err = s.keychain.Add(class, secret)
		}
		if err != nil {
			return nil, err
		}
		_, _ = s.Record(log.KindCredRegister, log.CredRegister{Class: class, Handle: h.ID, Actor: reply.actor, PromptID: id})
		return h, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// InjectHeader implements prim.CredentialStore. Every key the session sends
// goes through one of these three, after the use was checked against the
// binding table: an OAuth2 token is refreshed first if it is about to
// expire, and the refresh is logged.
func (s *Session) InjectHeader(id, name, prefix string, req *http.Request) error {
	if err := s.fresh(id, req); err != nil {
		return err
	}
	return s.keychain.InjectHeader(id, name, prefix, req)
}

// InjectQuery implements prim.CredentialStore.
func (s *Session) InjectQuery(id, key string, req *http.Request) error {
	if err := s.fresh(id, req); err != nil {
		return err
	}
	return s.keychain.InjectQuery(id, key, req)
}

// InjectBody implements prim.CredentialStore.
func (s *Session) InjectBody(id string, req *http.Request) error {
	if err := s.fresh(id, req); err != nil {
		return err
	}
	return s.keychain.InjectBody(id, req)
}

// fresh refreshes credential id if it is an OAuth2 token about to expire
// (ADR 24 §3), logging the refresh as cred.refresh. The use it is for was
// already checked against the binding table, which is what authorizes the
// refresh.
func (s *Session) fresh(id string, req *http.Request) error {
	*req = *req.WithContext(keychain.WithInsecureHTTP(req.Context(), s.opts.Config.Policy.AllowInsecureHTTP))
	if err := keychain.CheckTransport(req); err != nil {
		return err
	}
	return s.freshCtx(req.Context(), id)
}

// freshCtx is fresh for a use that is not a request: the environment of a
// contained MCP server, set once when it starts.
func (s *Session) freshCtx(ctx context.Context, id string) error {
	if s.keychain == nil {
		return errors.New("core: no keychain configured")
	}
	return s.keychain.Refresh(ctx, id, s.refreshed)
}

// refreshed logs an OAuth2 refresh as cred.refresh: never a token.
func (s *Session) refreshed(r keychain.Refreshed) {
	rec := log.CredRefresh{Class: r.Class, Handle: r.ID, Endpoint: r.Endpoint, Rotated: r.Rotated, OK: r.Err == nil}
	if r.Err != nil {
		rec.Error = r.Err.Error()
	} else if !r.Expires.IsZero() {
		rec.Expires = r.Expires.UTC().Format(time.RFC3339)
	}
	s.recordEarly(log.KindCredRefresh, rec)
}

// credentialScopes returns the scopes an OAuth2 credential was granted (the
// one with handle id, or for "" the stored one of class); a static key has
// none (guard.CredentialScopes).
func (s *Session) credentialScopes(class, id string) []string {
	return grantedScopes(s.keychain, class, id)
}

func grantedScopes(store *keychain.Store, class, id string) []string {
	if store == nil {
		return nil
	}
	if id == "" {
		h := store.HandleForClass(class)
		if h == nil {
			return nil
		}
		id = h.ID
	}
	info, err := store.Info(id)
	if err != nil {
		return nil
	}
	return info.Scopes
}

// Do implements prim.CredentialStore: sends the HTTP request. The request
// carries the turn's context; the client adds a bound on a silent server.
// A redirect is an error, not followed: the binding was checked for the
// host the request went to, and the key and body would go along to the
// next one (llm.NoRedirect). A failed send names the address without its
// query, where InjectQuery may have put a key (keychain.SendError).
func (s *Session) Do(req *http.Request) (*http.Response, error) {
	resp, err := egressClient.Do(req)
	if err != nil {
		return nil, keychain.SendError(err)
	}
	if err := llm.Redirected(resp, "keyed requests"); err != nil {
		resp.Body.Close()
		return nil, err
	}
	return resp, nil
}

var egressClient = &http.Client{Timeout: 2 * time.Minute, CheckRedirect: llm.NoRedirect}

// Redactor is the scanner the judge's questions are redacted with (ADR 19):
// the policy's, knowing also the secrets of the workspace's own credential
// files, as the session's records are (fileSecrets). A Scheme program can put
// a command's output in a question before any record of it is made.
func (s *Session) Redactor() *l1.Scanner {
	sc := s.policyScanner()
	if files := s.redactor(); files != nil {
		sc.Known = files.Known
	}
	return sc
}

// policyScanner is the L1 scanner with the classes and values the person's
// policy lets through.
func (s *Session) policyScanner() *l1.Scanner {
	sc := l1.New()
	for _, cl := range s.opts.Config.Policy.L1.AllowClasses {
		sc.AllowClass(cl)
	}
	for _, v := range s.opts.Config.Policy.L1.AllowValues {
		sc.AllowValue(v)
	}
	return sc
}

// SecretReply delivers a masked secret to a pending PromptAndAdd.
func (s *Session) SecretReply(id string, secret []byte) error {
	return s.SecretReplyFrom(id, secret, "")
}

// SecretReplyFrom copies the bytes into the typed secret channel, never into
// Scheme or a log. The consumer clears its transient copy after registration.
func (s *Session) SecretReplyFrom(id string, secret []byte, actor string) error {
	s.secretsMu.Lock()
	defer s.secretsMu.Unlock()
	pending, ok := s.secrets[id]
	if !ok || (pending.ctx != nil && pending.ctx.Err() != nil) {
		return fmt.Errorf("core: no pending secret prompt %q", id)
	}
	delete(s.secrets, id)
	pending.reply <- secretReply{value: append([]byte(nil), secret...), actor: actor}
	return nil
}

// Keyed is how a request to a keyed model or MCP server gets its key, for a
// task, a model probe and an MCP inspection alike: the key is injected only
// if class is bound to the request's host for its method at position,
// checked on every request so a binding change applies at once.
type Keyed struct {
	// Keychain is nil while it is locked: Locked then says why the key
	// cannot be sent.
	Keychain *keychain.Store
	Locked   string
	// Table answers the binding lookups; a session's is live, and Reload,
	// when set, rereads it first.
	Table  binding.Authority
	Reload func() error
	// Insecure is the user's allow_insecure_http policy.
	Insecure bool
	// Egress logs each binding check as egress, and Refreshed each OAuth2
	// refresh; a probe has no session log, so it leaves both nil.
	Egress    func(log.EgressCheck) error
	Refreshed func(keychain.Refreshed)
}

// Authorize returns the function that puts class's key into a request at
// position (config.KeyPosition: where a model's provider reads its key; a
// model's key must be bound for it like any other credential). Only a
// refresh that failed on the way is worth retrying with the request; a
// credential that is missing, refused or not allowed is not.
func (k Keyed) Authorize(class, position string) func(*http.Request) error {
	return func(req *http.Request) error {
		*req = *req.WithContext(keychain.WithInsecureHTTP(req.Context(), k.Insecure))
		if err := keychain.CheckTransport(req); err != nil {
			return llm.Permanent(err)
		}
		if k.Keychain == nil {
			return llm.Permanent(errors.New(k.Locked))
		}
		h := k.Keychain.HandleForClass(class)
		if h == nil {
			return llm.Permanent(fmt.Errorf("no %s credential in the keychain", class))
		}
		info, err := k.Keychain.Info(h.ID)
		if err != nil {
			return llm.Permanent(err)
		}
		if k.Reload != nil {
			if err := k.Reload(); err != nil {
				return llm.Permanent(err)
			}
		}
		host := strings.ToLower(req.URL.Hostname())
		bound, reason := k.Table.Lookup(class, host, req.Method, position, info.Scopes...)
		if k.Egress != nil {
			if err := k.Egress(log.EgressCheck{Prim: "model-turn", Class: class, Host: host, Method: req.Method, Scopes: info.Scopes, Bound: bound, Reason: reason}); err != nil {
				return err
			}
		}
		if !bound {
			return llm.Permanent(errors.New(reason))
		}
		if err := k.Keychain.Refresh(req.Context(), h.ID, k.Refreshed); err != nil {
			if keychain.IsTransient(err) {
				return err
			}
			return llm.Permanent(err)
		}
		where, name, prefix := binding.Position(position)
		if where == "query" {
			err = k.Keychain.InjectQuery(h.ID, name, req)
		} else {
			err = k.Keychain.InjectHeader(h.ID, name, prefix, req)
		}
		if err != nil {
			return llm.Permanent(err)
		}
		return nil
	}
}

// keyed is the session's: its checks and refreshes go in its log.
func (s *Session) keyed() Keyed {
	return Keyed{
		Keychain: s.keychain,
		Locked:   "the key is in the keychain, which was locked when this task opened: unlock it, then close and resume the task",
		Table:    s.bindings, Reload: s.bindings.Refresh,
		Insecure: s.opts.Config.Policy.AllowInsecureHTTP,
		Egress: func(e log.EgressCheck) error {
			_, err := s.Record(log.KindEgressCheck, e)
			return err
		},
		Refreshed: s.refreshed,
	}
}

// models builds the model registry a strategy asks by name: the [control]
// model and every [models.NAME], each built the same way. The control
// model's provider may come with the options instead (tests, embedders);
// it is also the one the session reports and the planner uses.
func (s *Session) models() map[string]loop.Endpoint {
	out := make(map[string]loop.Endpoint, len(s.opts.Config.Models)+1)
	for name, m := range s.opts.Config.Models {
		out[name] = s.endpoint(name, s.opts.Config.Resolve(m), m.Effort)
	}
	control := s.endpoint(s.opts.Model.Name, s.model, s.effort)
	switch {
	case s.opts.Provider != nil:
		control.Provider = s.opts.Provider
	case s.model.URL == "" || s.model.Model == "":
		// A session opens without one, to replay or evaluate; its first
		// model request says what to add.
		control.Provider = unconfigured{llm.Permanent(config.MissingControl(s.opts.Paths.ConfigFile))}
	}
	s.opts.Provider = control.Provider
	out[loop.ControlModel] = control
	return out
}

// endpoint builds the model m, chosen by name, its requests asking for effort
// (empty asks none).
func (s *Session) endpoint(name string, m config.Model, effort string) loop.Endpoint {
	// What the entry leaves unset is what the provider publishes, when the
	// catalogue describes the model (ADR 41, amended 2026-10-05).
	rates := s.opts.Config.Rates(m)
	m, p := Reach(s.opts.Config, m, s.keyed(), s.id)
	return loop.Endpoint{Provider: p, Model: m.Model, Host: modelHost(m.URL), Server: m.Server, NumCtx: m.NumCtx, KeepAlive: m.KeepAlive, MaxOutput: s.replyCap(m.NumCtx, m.MaxOutput), Temperature: m.Temperature, Seed: m.Seed,
		Rates: rates, Effort: effort, Labels: s.labelsOf(name, m)}
}

// Reach is how requests are sent to the model m: m with what its entry leaves
// unset filled in, and its server's provider, which asks of the server what m's
// entry says. A task and a model test are both sent through it, so that what a
// provider refuses is found by the test, not by the first task. A keyed model
// gets its key per request, after its binding is checked (Keyed.Authorize).
// conversation is what the requests belong to, a session's id, which a
// chat-completions server is told as a hash (cacheKey).
func Reach(cfg config.Config, m config.Model, key Keyed, conversation string) (config.Model, llm.Provider) {
	m = cfg.WithPublished(m)
	// A keyed model gets its key where its provider reads it.
	var auth func(*http.Request) error
	if m.Credential != "" {
		auth = key.Authorize(m.Credential, config.KeyPosition(m.Provider))
	}
	switch m.Provider {
	case "openai":
		oai := llm.NewOpenAI(m.URL, auth)
		oai.Dialect = m.Dialect
		oai.MaxTokensField = m.OutputField
		oai.Images = m.TakesImages()
		oai.CacheControl = m.CacheAsk()
		if m.CacheKey != config.CacheKeyOff {
			oai.CacheKey = cacheKey(conversation)
			oai.CacheKeyHeaderOnly = m.CacheKey == config.CacheKeyHeader
			// A ChatGPT plan's token is the one granted plan usage, a scope
			// the keychain requires of a plan sign-in.
			oai.CodexHeaders = m.Credential != "" && slices.Contains(grantedScopes(key.Keychain, m.Credential, ""), "chatgpt.tokens.use.direct")
		}
		// A Responses model keeps its reasoning only when its entry says so,
		// since asking for it changes every request; a chat-completions
		// reply's reasoning_details are kept whenever one carries them, which
		// asks for nothing (ADR 9, amended 2026-10-15).
		if m.KeepReasoning || m.Dialect.KeepsDetails() {
			oai.ReasoningOrigin = reasoningOrigin(m)
		}
		return m, oai
	case "anthropic":
		a := llm.NewAnthropic(m.URL, auth)
		a.Images = m.TakesImages()
		a.CacheControl = m.CacheAsk()
		return m, a
	}
	// "ollama", which validation guarantees for any other value.
	if m.NumCtx == 0 {
		m.NumCtx = cfg.WindowNumCtx(m.MaxOutput)
	}
	return m, llm.NewOllama(m.URL)
}

// cacheKey is what a session's requests to a chat-completions server name
// their session by (config.Model.CacheKey): the same for every request of
// the session, resumed or not, and saying nothing else about it, not even
// when it started, which the id does.
func cacheKey(id string) string {
	sum := sha256.Sum256([]byte("nodwyn cache key\x00" + id))
	return hex.EncodeToString(sum[:16])
}

// reasoningOrigin names where a model's kept reasoning came from, so it goes
// back only there: its server by name, which says which credential it is
// asked with, or, for a model that names its address itself, the address and
// credential, and the model.
func reasoningOrigin(m config.Model) string {
	where := m.Server
	if where == "" {
		where = m.URL + " " + m.Credential
	}
	return where + " " + m.Model
}

// modelHost is where requests to a model's URL go, host and port as the
// URL gives them: what an image's confirm names, and the only host its
// requests may carry it to.
func modelHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

// unconfigured stands in for a [control] model config.toml does not name.
type unconfigured struct{ err error }

func (unconfigured) Name() string { return "unconfigured" }
func (u unconfigured) Chat(context.Context, llm.Request, func(llm.Delta)) (*llm.Response, error) {
	return nil, u.err
}
func (u unconfigured) Ping(context.Context) (string, error) { return "", u.err }

// HandleForClass returns the handle of a stored credential of class, or nil
// when there is none or no keychain is open (prim.CredentialStore).
func (s *Session) HandleForClass(class string) *scheme.Handle {
	if s.keychain == nil {
		return nil
	}
	return s.keychain.HandleForClass(class)
}
