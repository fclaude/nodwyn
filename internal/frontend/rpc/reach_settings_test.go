package rpc

import (
	"os"
	"strings"
	"testing"
)

// The hosts every project's boxed commands reach and the sites a task's
// browser may use are Settings' lists: written to config.toml as arrays,
// read back as lists, emptied by an empty
// list, and refused whole when the box or the browser would refuse them.
func TestSettingsWriteTheBoxHostsAndBrowserSites(t *testing.T) {
	o := options(t)
	path, _ := start(t, o)
	c := connect(t, path)
	c.hello()
	var settings settingsResult
	into(t, c.ok("settings.write", map[string]any{"set": map[string]any{"box.hosts": []string{"git.example.com", "registry.example.com:8443"}, "browser.sites": []string{"go.dev"}}}), &settings)
	if got := fmtList(settings.Values["box.hosts"].Value); got != "[git.example.com,registry.example.com:8443]" || !settings.Values["box.hosts"].Set {
		t.Fatalf("box.hosts reads back as %+v", settings.Values["box.hosts"])
	}
	raw, err := os.ReadFile(o.Paths.ConfigFile)
	if err != nil || !strings.Contains(string(raw), "[box]\nhosts = [\"git.example.com\", \"registry.example.com:8443\"]") || !strings.Contains(string(raw), "[browser]\nsites = [\"go.dev\"]") {
		t.Fatalf("config.toml: %s %v", raw, err)
	}
	// What settings.read reports is what tasks opened now get.
	into(t, c.ok("settings.read", map[string]any{}), &settings)
	if got := fmtList(settings.Values["browser.sites"].Value); got != "[go.dev]" {
		t.Fatalf("browser.sites reads back as %s", got)
	}
	for name, value := range map[string]any{"box.hosts": []string{"*.example.com"}, "browser.sites": []string{"https://go.dev/"}} {
		if r := c.call("settings.write", map[string]any{"set": map[string]any{name: value}}); r.Error == nil {
			t.Errorf("%s %v was accepted", name, value)
		}
	}
	if r := c.call("settings.write", map[string]any{"set": map[string]any{"box.hosts": "git.example.com"}}); r.Error == nil || !strings.Contains(r.Error.Message, "list of strings") {
		t.Errorf("a string for box.hosts: %+v", r.Error)
	}
	into(t, c.ok("settings.write", map[string]any{"set": map[string]any{"box.hosts": []string{}}}), &settings)
	if v := settings.Values["box.hosts"]; v.Set || v.Value != nil {
		t.Fatalf("an empty list left box.hosts %+v", v)
	}
	if raw, err := os.ReadFile(o.Paths.ConfigFile); err != nil || strings.Contains(string(raw), "hosts") || !strings.Contains(string(raw), "go.dev") {
		t.Fatalf("config.toml after emptying box.hosts: %s %v", raw, err)
	}
}

// fmtList writes a decoded JSON list as text.
func fmtList(v any) string {
	items, _ := v.([]any)
	var out []string
	for _, item := range items {
		s, _ := item.(string)
		out = append(out, s)
	}
	return "[" + strings.Join(out, ",") + "]"
}
