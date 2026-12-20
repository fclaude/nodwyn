package core

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/llm"
	"github.com/fclaude/nodwyn/internal/log"
)

// templateError is what llama.cpp answered every request of Terminal-Bench's
// model-extraction-relu-logits on 2026-12-19 (Muse Glimmer 1.5, its official
// chat template) once the history held a call whose arguments were not an
// object: a reply had been cut at the output limit inside the call.
const templateError = `{"error":{"code":500,"message":"Error: Jinja Exception: This chat template requires tool_call.function.arguments to be a dict (mapping).","type":"server_error"}}`

// objectArgsServer is an OpenAI-compatible server that, as llama.cpp with
// such a template does, refuses with templateError any request whose history
// holds a call whose arguments are not a JSON object. Its first reply is cut
// at the output limit inside a shell-exec call; every later one is "done".
type objectArgsServer struct {
	*httptest.Server
	mu       sync.Mutex
	answered []int
	bodies   []string
}

func newObjectArgsServer(t *testing.T) *objectArgsServer {
	f := &objectArgsServer{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			w.Write([]byte(`{"data":[{"id":"muse-glimmer-1.5","context_length":262144}]}`))
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				ToolCalls []struct {
					Function struct {
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		refused := false
		for _, m := range req.Messages {
			for _, tc := range m.ToolCalls {
				var args map[string]any
				if json.Unmarshal([]byte(tc.Function.Arguments), &args) != nil || args == nil {
					refused = true
				}
			}
		}
		f.mu.Lock()
		first := len(f.answered) == 0
		f.bodies = append(f.bodies, string(raw))
		if refused {
			f.answered = append(f.answered, http.StatusInternalServerError)
		} else {
			f.answered = append(f.answered, http.StatusOK)
		}
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case refused:
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(templateError))
		case first:
			w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"","reasoning_content":"long thinking","tool_calls":[{"id":"c1","type":"function","function":{"name":"shell-exec","arguments":"{\"cmd\": \"python3\", \"args\": [\"-c\", \"print("}}]},"finish_reason":"length"}],"usage":{"prompt_tokens":10,"completion_tokens":16384}}`))
		default:
			w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":1}}`))
		}
	}))
	t.Cleanup(f.Close)
	return f
}

// A reply cut at the output limit inside a call leaves the call unfinished:
// it is dropped, not run, and not sent back, so the reply is a cut with
// nothing to answer and is asked again, and the session goes on (ADR 8,
// amended 2026-12-19). Run and replayed, the call made llama.cpp refuse every
// later request with a 500, and the session ended.
func TestACallCutAtTheOutputLimitIsDroppedNotRun(t *testing.T) {
	// llm.RetryDelay is the whole process's, and the profile the
	// environment's, so this test is not parallel.
	defer func(d time.Duration) { llm.RetryDelay = d }(llm.RetryDelay)
	llm.RetryDelay = time.Millisecond
	for _, profile := range []string{config.ProfileLean, config.ProfileFull} {
		useProfile(t, profile)
		srv := newObjectArgsServer(t)
		r := providerRig(t, srv.Server)
		if e := r.turn("fix it"); e != "" {
			t.Fatalf("%s: the turn ended with %s", profile, e)
		}
		srv.mu.Lock()
		answered, bodies := append([]int(nil), srv.answered...), append([]string(nil), srv.bodies...)
		srv.mu.Unlock()
		for i, status := range answered {
			if status != http.StatusOK {
				t.Fatalf("%s: request %d was refused (%v): the cut call was sent back", profile, i+1, answered)
			}
		}
		if len(bodies) < 2 || !strings.Contains(bodies[1], "cut off at the output limit") {
			t.Fatalf("%s: the model was not told its reply was cut off", profile)
		}
		dropped := false
		for _, n := range r.notes() {
			dropped = dropped || strings.Contains(n, "shell-exec call c1 was cut off at the output limit before its arguments were complete")
		}
		if !dropped {
			t.Errorf("%s: no note says the cut call was dropped: %q", profile, r.notes())
		}
		evs, err := log.Read(bytes.NewReader(r.logb.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range evs {
			if ev.Kind == log.KindToolCall {
				t.Fatalf("%s: the cut call was run", profile)
			}
		}
	}
}
