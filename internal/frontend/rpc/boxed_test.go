package rpc

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/binding"
	"github.com/fclaude/nodwyn/internal/config"
)

// Connections adds a boxed server (ADR 23, amended 2026-12-19) with a key,
// which is bound for every host on its network list at its variable, as a
// contained server's is; there is nothing to pull for it.
func TestBoxedServerFromConnections(t *testing.T) {
	o := options(t)
	path, _ := start(t, o)
	c := connect(t, path)
	c.hello()
	c.ok("keychain.create", map[string]any{"passphrase": "correct horse"})
	entry := map[string]any{"name": "notes", "transport": "box", "command": "npx", "args": []string{"-y", "@example/mcp-notes"},
		"network": []string{"registry.npmjs.org", "api.notes.example"}, "position": "env:NOTES_TOKEN", "workspaces": []string{t.TempDir()}, "tools": map[string]any{}}
	var saved config.MCPServer
	json.Unmarshal(c.ok("mcp.save", map[string]any{"server": entry, "api_key": "sk-notes-canary-000000"}), &saved)
	if saved.Credential != "notes-key" || !saved.Boxed() || saved.Command != "npx" {
		t.Fatalf("saved: %+v", saved)
	}
	table, err := binding.Load(o.Paths.Bindings)
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"registry.npmjs.org", "api.notes.example"} {
		if bound, reason := table.Lookup("notes-key", host, "", "env:NOTES_TOKEN"); !bound {
			t.Fatalf("%s: %s", host, reason)
		}
	}
	if r := c.call("mcp.pull", map[string]any{"name": "notes"}); r.Error == nil || !strings.Contains(r.Error.Message, "boxed server") {
		t.Fatalf("pulled for a boxed server: %+v", r.Error)
	}
}

// An approval holds for the same program only: another command or other
// arguments are another program, and a boxed server is never the same as
// a contained one.
func TestBoxedSameProgram(t *testing.T) {
	boxed := config.MCPServer{Name: "notes", Transport: config.TransportBox, Command: "npx", Args: []string{"-y", "@example/mcp-notes"}}
	same := boxed
	if !sameProgram(boxed, same) {
		t.Fatal("the same entry is another program")
	}
	other := boxed
	other.Args = []string{"-y", "@example/mcp-notes@2"}
	contained := config.MCPServer{Name: "notes", Transport: config.TransportContainer, Image: notesImage, Command: "npx", Args: boxed.Args}
	for _, b := range []config.MCPServer{other, contained} {
		if sameProgram(boxed, b) {
			t.Errorf("%+v kept the approval of %+v", b, boxed)
		}
	}
}
