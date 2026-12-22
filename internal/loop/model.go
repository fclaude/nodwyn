package loop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/fclaude/brote/scheme"
	"github.com/fclaude/nodwyn/internal/detect/l1"
	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/llm"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/redact"
	"github.com/fclaude/nodwyn/internal/window"
)

// toolOffer is which of the session's tools a request offers: all of them
// (the zero value), none, or only the named ones.
type toolOffer struct {
	none bool
	only []string
}

// names reports whether the offer includes the tool of that name.
func (o toolOffer) names(name string) bool {
	return !o.none && (o.only == nil || slices.Contains(o.only, name))
}

// parseToolOffer reads model-turn's tools option: #f offers no tools, #t
// all of them, a list of tool names only those; anything else is an error.
func (l *Loop) parseToolOffer(v scheme.Value) (toolOffer, error) {
	if scheme.Equal(v, scheme.False) {
		return toolOffer{none: true}, nil
	}
	if scheme.Equal(v, scheme.True) {
		return toolOffer{}, nil
	}
	items, ok := v.Slice()
	if !ok {
		return toolOffer{}, fmt.Errorf("the tools option is #f (no tools), #t (all) or a list of tool names; got %s", scheme.Write(v))
	}
	if len(items) == 0 {
		return toolOffer{none: true}, nil
	}
	known := make(map[string]bool, len(l.tools))
	for _, t := range l.tools {
		known[t.Name] = true
	}
	only := make([]string, 0, len(items))
	for _, it := range items {
		if it.Kind != scheme.KString {
			return toolOffer{}, fmt.Errorf("the tools option is #f (no tools), #t (all) or a list of tool names as strings; got %s", scheme.Write(v))
		}
		if !known[it.S] {
			return toolOffer{}, fmt.Errorf("no tool named %q; the tools are %s", it.S, l.toolNames())
		}
		only = append(only, it.S)
	}
	return toolOffer{only: only}, nil
}

// nameTaskTool names the task (ADR 39). The conversation's own system prompt
// tells the model to call it in its first reply, and that prompt is the same
// for every request, so the provider's cache holds (ADR 9): a request that
// offered no tools, or only some, still told the model to call it, and the
// model answered with that call, and others it was not offered, and no text
// (a workflow program's model-turn on the Gitea runner, 2026-11-22). It only
// names the task, so it stays offered (withNameTask).
const nameTaskTool = "name-task"

// withNameTask is offer, widened by name-task when the offer restricts the
// tools, the request's system prompt is the session's own and names the
// tool, the catalog has it, and the log holds no name for the task yet (a
// stop report late in a task is not offered it); the second result says it
// was widened. A
// narrowed context, a sub-agent's or the planner's, has a prompt of its own
// and is left as asked. The widened offer is what is recorded, so a replay
// rebuilds the same request.
func (l *Loop) withNameTask(offer toolOffer, system string, events []log.Event) (toolOffer, bool) {
	if !offer.none && offer.only == nil {
		return offer, false
	}
	if system != l.system || !strings.Contains(l.system, nameTaskTool) || slices.Contains(offer.only, nameTaskTool) {
		return offer, false
	}
	if !slices.ContainsFunc(l.tools, func(t llm.Tool) bool { return t.Name == nameTaskTool }) {
		return offer, false
	}
	if slices.ContainsFunc(events, func(ev log.Event) bool { return ev.Kind == log.KindSessionTitle }) {
		return offer, false
	}
	return toolOffer{only: append(slices.Clone(offer.only), nameTaskTool)}, true
}

// offered is the part of the session's tool catalog an offer names, in
// catalog order.
func offered(catalog []llm.Tool, offer toolOffer) []llm.Tool {
	switch {
	case offer.none:
		return nil
	case offer.only == nil:
		return catalog
	}
	var out []llm.Tool
	for _, t := range catalog {
		if slices.Contains(offer.only, t.Name) {
			out = append(out, t)
		}
	}
	return out
}

// ask sends one request to a model and records both sides: the registry's
// model of that name (ControlModel for the control model), offering the
// session's tools that offer names. The window is rebuilt from the log
// every time, so the model sees exactly what has been recorded, and the
// request's hash lets nodwyn replay --window prove it. With headroom the
// window is trimmed only past the ceiling instead of the high water.
// Attached images are read from the workspace here, or withheld (images.go).
func (l *Loop) ask(ctx context.Context, name string, offer toolOffer, headroom bool) (*llm.Response, bool, error) {
	resp, widened, est, err := l.askWithin(ctx, name, offer, headroom, 0)
	if err != nil && llm.OverContext(err) && est > 0 && ctx.Err() == nil {
		// The server counted more than the window's estimate and refused the
		// request as over its context. The same request would be refused
		// again, so the window is trimmed below what was sent, once, and
		// the request sent again; the narrower high water goes in its
		// llm.req, so a replay builds the same window (2026-12-19).
		limit := est * 3 / 4
		_ = l.record(log.KindNote, log.Note{Text: fmt.Sprintf("the model's server refused the request as over its context (estimated ~%d tokens); trimmed to ~%d and sent again", est, limit)})
		resp, widened, _, err = l.askWithin(ctx, name, offer, headroom, limit)
	}
	return resp, widened, err
}

// askWithin is ask with the window's high water at most limit when limit is
// above 0; it also returns the window's estimate of what it sent.
func (l *Loop) askWithin(ctx context.Context, name string, offer toolOffer, headroom bool, limit int) (*llm.Response, bool, int, error) {
	ep, err := l.endpoint(name)
	if err != nil {
		return nil, false, 0, err
	}
	if err := l.allowed(name, ep); err != nil {
		_ = l.record(log.KindNote, log.Note{Text: "model request refused: " + err.Error()})
		return nil, false, 0, err
	}
	pol, ceiling := l.policy()
	highWater := pol.HighWater
	if headroom && ceiling > pol.HighWater {
		pol.HighWater = ceiling
	}
	if limit > 0 && limit < pol.HighWater {
		// The low water is not recorded with a request, so it stays: the
		// trim goes down to it as any trim does.
		pol.HighWater = max(limit, pol.LowWater+1)
	}
	events := l.host.EventsSoFar()
	w := window.Build(events, l.system, l.toolsLen, pol)
	if !hasUserMessage(w.Messages) {
		return nil, false, 0, errors.New("the context has nothing for the model to answer; after narrow-context, add-message first")
	}
	system := ""
	if len(w.Messages) > 0 && w.Messages[0].Role == llm.RoleSystem {
		system = w.Messages[0].Content
	}
	offer, widened := l.withNameTask(offer, system, events)
	withheld, err := l.images(ctx, name, ep, &w)
	if err != nil {
		return nil, false, 0, err
	}
	// A model's own cap is its max_output, or a quarter of a small context
	// (config.Window.ReplyCap): either is the reply cap Settings › Models
	// shows for it.
	maxOutput, capFrom := l.cfg.MaxOutput, "window.output_reserve"
	if ep.MaxOutput > 0 {
		maxOutput, capFrom = ep.MaxOutput, "the reply cap of model "+name
	}
	request := llm.Request{Model: ep.Model, Messages: w.Messages, NumCtx: ep.NumCtx, KeepAlive: ep.KeepAlive, MaxTokens: maxOutput,
		Temperature: ep.Temperature, Seed: ep.Seed, Effort: ep.Effort}
	request.Tools = offered(l.tools, offer)
	digest, err := window.RequestHash(request)
	if err != nil {
		return nil, false, 0, err
	}
	rec := log.LLMReq{
		RequestHash: digest,
		Model:       ep.Model, Messages: len(w.Messages), Tools: len(request.Tools), EstTokens: w.EstTokens, Elided: w.Elided,
		NoTools: offer.none, OfferedTools: offer.only, MaxOutput: ep.MaxOutput,
		Temperature: ep.Temperature, Seed: ep.Seed, Effort: ep.Effort, Withheld: withheld,
	}
	if pol.HighWater != highWater {
		rec.HighWater = pol.HighWater
	}
	if name != ControlModel {
		// The session's recipe carries the control model's settings; any
		// other model's go with its request, for replay.
		rec.Endpoint, rec.NumCtx, rec.KeepAlive = name, ep.NumCtx, ep.KeepAlive
	}
	if err := l.record(log.KindLLMReq, rec); err != nil {
		return nil, false, 0, err
	}
	l.host.Emit(event.Event{Kind: event.Status, Payload: event.StatusInfo{State: "busy", Detail: "waiting for model"}})

	attempt := func(parent context.Context) (context.Context, context.CancelFunc) {
		return context.WithTimeout(parent, l.cfg.RequestTimeout)
	}
	stream := newStreamer(l.host.Emit, l.streamRedactor())
	resp, err := llm.ChatStreaming(ctx, ep.Provider, request, attempt, func(n int, err error) {
		stream.reset()
		_ = l.record(log.KindNote, log.Note{Text: fmt.Sprintf("model request failed, retrying (%d/%d): %s", n, llm.Retries, err)})
	}, stream.delta)
	if err != nil {
		// A refusal that shows a configuration problem says what to do
		// about it, in the log and in the error the turn ends with.
		if hint := llm.Hint(err); hint != "" {
			err = fmt.Errorf("%w. %s", err, hint)
		}
		_ = l.record(log.KindNote, log.Note{Text: "model request failed: " + err.Error()})
		return nil, false, w.EstTokens, err
	}
	notes := append(l.tidyCalls(resp), keepDetails(resp)...)
	notes = append(notes, dropCutCalls(resp)...)
	stream.finish(resp)
	respRec := responseRecord(resp, ep.Rates)
	respRec.Usage.EstimatedCachedTokens = l.estimateCache(fmt.Sprintf("%q %q %q", ep.Server, ep.Host, ep.Model), respRec.Usage)
	if err := l.record(log.KindLLMResp, respRec); err != nil {
		return nil, false, 0, err
	}
	for _, text := range notes {
		_ = l.record(log.KindNote, log.Note{Text: text})
	}
	if resp.DoneReason == "length" {
		// The reply is cut short; a strategy decides what to do about it
		// (ask-model continues one, strategy.scm), the log says it happened.
		note := fmt.Sprintf("the reply stopped at the output limit (%d tokens, %s)", maxOutput, capFrom)
		if maxOutput == 0 {
			note = "the reply stopped at the server's own output limit (nodwyn sets no cap: window.output_reserve is 0)"
		}
		_ = l.record(log.KindNote, log.Note{Text: note})
	}
	return resp, widened, w.EstTokens, nil
}

// tidyCalls puts the arguments of the reply's calls that came wrapped in a
// JSON string in the plain shape (scheme.TidyArgs; ADR 29, amended
// 2026-10-06) before anything reads them: the log, the strategy and the
// tool see one form, and the history the model reads next shows its call
// as the tool took it. It returns a note for each call it changed, which
// ask records after the reply, so the log says it happened.
func (l *Loop) tidyCalls(resp *llm.Response) []string {
	var notes []string
	for i, tc := range resp.Message.ToolCalls {
		p, ok := l.interp.Lookup(tc.Name)
		if !ok || !p.Tool() {
			continue
		}
		if args, note := p.TidyArgs(tc.Args); note != "" {
			resp.Message.ToolCalls[i].Args = args
			notes = append(notes, fmt.Sprintf("%s call %s: %s; read as the plain call", tc.Name, tc.ID, note))
		}
	}
	return notes
}

// dropCutCalls takes out of a reply cut at the output limit the calls the cut
// left unfinished: arguments that are not a whole JSON object. Such a call is
// not one the model made. Run, it fails; sent back in the history, a server
// whose chat template reads a call's arguments as an object refuses every
// later request, and llama.cpp answers each with a 500, which ends the session
// (ADR 8, amended 2026-12-19). Without them the reply is a cut with nothing to
// answer, which the strategy asks again (output-cut-message). It returns a
// note for each call it dropped, which ask records after the reply.
func dropCutCalls(resp *llm.Response) []string {
	if resp.DoneReason != "length" {
		return nil
	}
	var notes []string
	var kept []llm.ToolCall
	for _, tc := range resp.Message.ToolCalls {
		var args map[string]json.RawMessage
		if json.Unmarshal(tc.Args, &args) == nil && args != nil {
			kept = append(kept, tc)
			continue
		}
		notes = append(notes, fmt.Sprintf("%s call %s was cut off at the output limit before its arguments were complete; it is dropped, not run", tc.Name, tc.ID))
	}
	resp.Message.ToolCalls = kept
	return notes
}

// keepDetails leaves out a reply's reasoning_details that the log's redaction
// would change, and returns a note saying so for ask to record. The window
// gives back what the log holds, and details with a placeholder in them are
// not the reasoning the provider made: it would refuse them, or read
// reasoning that was never its. Redaction removes known credential shapes
// only, never a string for its entropy (ADR 25), so an encrypted blob holds
// one only by chance (none of 9,000 random 16 KB blobs, base64 and
// base64url, did); a summary or a reasoning text holds one when the model
// wrote one out, and its thinking is then redacted as before (ADR 9, amended
// 2026-10-15).
func keepDetails(resp *llm.Response) []string {
	var notes []string
	kept := resp.Message.Blocks[:0]
	for _, b := range resp.Message.Blocks {
		if b.Type == llm.ReasoningDetails {
			clean, _, err := redact.Payload(b, nil)
			if c, ok := clean.(llm.ThinkingBlock); err != nil || !ok || c != b {
				notes = append(notes, "the reply's reasoning_details held text the log redacts, so they are not kept: changed, they would not be the reasoning the provider made")
				continue
			}
		}
		kept = append(kept, b)
	}
	resp.Message.Blocks = kept
	return notes
}

func hasUserMessage(msgs []llm.Message) bool {
	for _, m := range msgs {
		if m.Role == llm.RoleUser {
			return true
		}
	}
	return false
}

// allowed refuses a request to a model that lacks a label the task's folder
// asks for (ADR 71). Every request to a model is sent by askWithin, whoever
// asked for it (the turn, a sub-agent, the title, a project's own strategy), so
// this is the one place it is decided, before the request is built.
func (l *Loop) allowed(name string, ep Endpoint) error {
	if l.cfg.Require == nil {
		return nil
	}
	missing := Missing(l.cfg.Require(), ep.Labels)
	if len(missing) == 0 {
		return nil
	}
	who := ep.Model
	if name != ControlModel {
		who = name + " (" + ep.Model + ")"
	}
	return fmt.Errorf("this folder is labelled %s and the model %s is not, so nothing was sent to it", strings.Join(missing, " and "), who)
}

// Missing are the labels of want that have lacks.
func Missing(want, have []string) []string {
	var out []string
	for _, l := range want {
		if !slices.Contains(have, l) {
			out = append(out, l)
		}
	}
	return out
}

// endpoint resolves a model name in the registry.
func (l *Loop) endpoint(name string) (Endpoint, error) {
	l.controlMu.RLock()
	ep, ok := l.cfg.Models[name]
	if ok {
		l.controlMu.RUnlock()
		return ep, nil
	}
	names := make([]string, 0, len(l.cfg.Models))
	for n := range l.cfg.Models {
		names = append(names, n)
	}
	l.controlMu.RUnlock()
	sort.Strings(names)
	return Endpoint{}, fmt.Errorf("no model %q is configured; configured models: %s", name, strings.Join(names, ", "))
}

// streamRedactor is the session's redactor for what is streamed: the one
// its records are redacted with, which knows the workspace's denylisted
// files' secrets, where the host has one.
func (l *Loop) streamRedactor() *l1.Scanner {
	if h, ok := l.host.(interface{ RecordRedactor() *l1.Scanner }); ok {
		return h.RecordRedactor()
	}
	return nil
}

// responseRecord is the llm.resp log payload for a response, priced with
// the model's rates when the provider did not report its cost.
func responseRecord(resp *llm.Response, rates llm.Rates) log.LLMResp {
	cost, estimated := llm.Cost(resp.Usage, rates)
	rec := log.LLMResp{
		Content: resp.Message.Content, Thinking: resp.Message.Thinking, DoneReason: resp.DoneReason,
		Usage: log.Usage{
			PromptTokens: resp.Usage.PromptTokens, OutputTokens: resp.Usage.OutputTokens,
			PromptEvalMS: resp.Usage.PromptEvalMS, EvalMS: resp.Usage.EvalMS, TotalMS: resp.Usage.TotalMS, LoadMS: resp.Usage.LoadMS,
			WallMS:       resp.Usage.WallMS,
			CachedTokens: resp.Usage.CachedTokens, CacheWriteTokens: resp.Usage.CacheWriteTokens, ReasoningTokens: resp.Usage.ReasoningTokens,
			Cost: cost, CostEstimated: estimated, Unreported: resp.Usage.Unreported,
		},
	}
	for _, tc := range resp.Message.ToolCalls {
		rec.ToolCalls = append(rec.ToolCalls, log.ToolCall{ID: tc.ID, Name: tc.Name, Args: tc.Args})
	}
	for _, b := range resp.Message.Blocks {
		rec.Blocks = append(rec.Blocks, log.ThinkingBlock(b))
	}
	return rec
}

// estimateCache is the prompt tokens this reply read from the model's prompt
// cache, when the provider reports none (older Ollama servers):
// the prompt-eval time a cached token does not take, against the slowest
// prompt-eval this session has seen of the endpoint's — the most-cold request,
// whose per-token time the uncached prompt pays. The most-cold reply sets
// the reference and gets no estimate of its own; so does one with no
// prompt-eval time, no prompt tokens, or a provider-reported share, which
// always wins. It is an estimate, so the log marks it and the figures show
// ≈.
func (l *Loop) estimateCache(endpoint string, u log.Usage) *int {
	if u.CachedTokens != nil || u.PromptTokens <= 0 || u.PromptEvalMS <= 0 {
		return nil
	}
	mpt := float64(u.PromptEvalMS) / float64(u.PromptTokens)
	l.coldBaseMu.Lock()
	defer l.coldBaseMu.Unlock()
	if l.coldBase == nil {
		l.coldBase = map[string]float64{}
	}
	base := l.coldBase[endpoint]
	if mpt >= base {
		l.coldBase[endpoint] = mpt
		return nil
	}
	est := int(math.Round((1 - mpt/base) * float64(u.PromptTokens)))
	if est < 0 {
		est = 0
	}
	if est > u.PromptTokens {
		est = u.PromptTokens
	}
	if est == 0 {
		return nil
	}
	v := est
	return &v
}
