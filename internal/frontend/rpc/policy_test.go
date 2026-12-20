package rpc

import (
	"os"
	"testing"

	"github.com/fclaude/nodwyn/internal/event"
)

func TestPolicyRPCRequiresReviewAndRejectsCallerAuthority(t *testing.T) {
	o := options(t)
	path, _ := start(t, o)
	c := connect(t, path)
	c.hello()
	id := opened(t, c, t.TempDir())
	subscribed(t, c, id, 0, 100)
	p := map[string]any{"id": id, "name": "bindings"}
	c.ok("session.policy.read", p)
	doc := prompt[event.Policy](t, c, event.PolicyResult)
	c.until(event.Status)
	if doc.Err != "" || doc.Revision != "missing" {
		t.Fatal(doc)
	}
	content := "[[bind]]\nclass='service'\ndest='example.test'\nmethods=['POST']\npositions=['body']\n"
	for _, extra := range []string{"path", "actor"} {
		bad := map[string]any{"id": id, "name": "bindings", "revision": doc.Revision, "content": content, extra: "forged"}
		if c.call("session.policy.write", bad).Error == nil {
			t.Fatal("accepted", extra)
		}
	}
	c.ok("session.policy.write", map[string]any{"id": id, "name": "bindings", "revision": doc.Revision, "content": content})
	confirm := prompt[event.Confirm](t, c, event.PromptConfirm)
	if _, err := os.Stat(o.Paths.Bindings); !os.IsNotExist(err) {
		t.Fatal("wrote before review")
	}
	c.ok("session.answer", map[string]any{"id": id, "prompt_id": confirm.ID, "reply": "y"})
	result := prompt[event.Policy](t, c, event.PolicyResult)
	c.until(event.Status)
	if !result.Saved || result.Err != "" {
		t.Fatal(result)
	}
	got, err := os.ReadFile(o.Paths.Bindings)
	if err != nil || string(got) != content {
		t.Fatal(string(got), err)
	}
}
