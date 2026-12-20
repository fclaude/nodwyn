package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A boxed server (ADR 23, amended 2026-12-19) names the program it runs,
// with the network list, mounts and credential a contained one takes, and
// is written back as it was read.
func TestBoxedServerConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.toml")
	server := MCPServer{Name: "notes", Transport: TransportBox, Command: "npx", Args: []string{"-y", "@example/mcp-notes"},
		Network: []string{"registry.npmjs.org", "api.notes.example"}, Mounts: []string{"docs", "out:write"},
		Credential: "notes-key", Position: "env:NOTES_TOKEN", Workspaces: []string{"/Users/x/Notes"}, Tools: map[string]MCPTool{"search": {Effect: EffectRead, On: true}}}
	if err := SaveMCPServer(path, server); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "image") || !strings.Contains(string(raw), "transport = \"box\"\ncommand = \"npx\"") {
		t.Fatalf("written:\n%s", raw)
	}
	list, err := LoadMCP(path)
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	got := list[0]
	if !got.Boxed() || got.Contained() || !got.Local() || got.Host() != "" || got.Command != "npx" || len(got.Args) != 2 || got.Position != "env:NOTES_TOKEN" {
		t.Fatalf("%+v", got)
	}
	if hosts := got.NetworkHosts(); len(hosts) != 2 || hosts[1] != "api.notes.example" {
		t.Fatalf("hosts %v", hosts)
	}
	if m := got.MountList(); len(m) != 2 || m[1] != (MCPMount{Path: "out", Write: true}) {
		t.Fatalf("mounts %+v", m)
	}
}

func TestBoxedServerRefusals(t *testing.T) {
	ok := MCPServer{Name: "notes", Transport: TransportBox, Command: "/opt/notes/bin/notes-mcp"}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	if named := (MCPServer{Name: "notes", Transport: TransportBox, Command: "uvx"}); named.Validate() != nil {
		t.Fatalf("a name on PATH: %v", named.Validate())
	}
	cases := map[string]func(*MCPServer){
		"no command":               func(s *MCPServer) { s.Command = "" },
		"a relative path":          func(s *MCPServer) { s.Command = "bin/notes-mcp" },
		"an image":                 func(s *MCPServer) { s.Image = pinnedImage },
		"a url":                    func(s *MCPServer) { s.URL = "https://mcp.example.com" },
		"the workspace itself":     func(s *MCPServer) { s.Mounts = []string{"."} },
		".nodwyn":                  func(s *MCPServer) { s.Mounts = []string{".nodwyn"} },
		"a mount outside":          func(s *MCPServer) { s.Mounts = []string{"../elsewhere"} },
		"a wildcard host":          func(s *MCPServer) { s.Network = []string{"*.example.com"} },
		"a credential, no network": func(s *MCPServer) { s.Credential, s.Position = "notes-key", "env:NOTES_TOKEN" },
		"the box's TMPDIR": func(s *MCPServer) {
			s.Network, s.Credential, s.Position = []string{"api.example.com"}, "notes-key", "env:TMPDIR"
		},
		"the box's marker": func(s *MCPServer) {
			s.Network, s.Credential, s.Position = []string{"api.example.com"}, "notes-key", "env:NODWYN_BOX_ID"
		},
		"a NUL in an argument": func(s *MCPServer) { s.Args = []string{"a\x00b"} },
	}
	for name, change := range cases {
		s := ok
		change(&s)
		if err := s.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	host := MCPServer{Name: "notes", Transport: "host-process", Command: "/opt/notes/bin/notes-mcp"}
	if err := host.Validate(); err == nil || !strings.Contains(err.Error(), `transport = "box"`) {
		t.Fatalf("host-process: %v", err)
	}
}
