package rpc

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/core"
	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/prim"
	"github.com/fclaude/nodwyn/test/fakes/must"
)

// A workspace's name and mounted folders go to the workspace list in the
// config directory, never into the folder; a task opened there has its
// mounts and every tool; a kind is no longer a thing to send (ADR 22).
func TestWorkspaceSaveListAndSessions(t *testing.T) {
	o := options(t)
	path, _ := start(t, o)
	c := connect(t, path)
	c.hello()
	code, docs, ref := t.TempDir(), t.TempDir(), t.TempDir()
	var info workspaceInfo
	json.Unmarshal(c.ok("workspace.save", map[string]any{"path": code, "name": "nodwyn", "mounts": []any{}}), &info)
	json.Unmarshal(c.ok("workspace.save", map[string]any{"path": docs, "name": "Receipts 2026", "mounts": []any{map[string]any{"path": ref, "access": "read"}}}), &info)
	if info.Name != "Receipts 2026" || len(info.Mounts) != 1 || info.Mounts[0].Path != ref {
		t.Fatalf("saved: %+v", info)
	}
	for _, folder := range []string{code, docs} {
		if entries, _ := os.ReadDir(folder); len(entries) != 0 {
			t.Fatalf("saving a workspace wrote into %s: %v", folder, entries)
		}
	}
	registry, err := os.ReadFile(config.RegistryFile(o.Paths))
	if err != nil || !strings.Contains(string(registry), "[[workspace.mount]]") || !strings.Contains(string(registry), ref) {
		t.Fatalf("workspaces.toml: %s %v", registry, err)
	}
	if r := c.call("workspace.save", map[string]any{"path": filepath.Join(docs, "missing"), "name": "x", "mounts": []any{}}); r.Error == nil {
		t.Fatal("saved a folder that does not exist")
	}
	if r := c.call("workspace.save", map[string]any{"path": docs, "name": "x", "mounts": []any{map[string]any{"path": "/", "access": "read"}}}); r.Error == nil {
		t.Fatal("saved a mount of /")
	}
	if r := c.call("workspace.save", map[string]any{"path": docs, "name": "x", "kind": "docs", "mounts": []any{}}); r.Error == nil || !strings.Contains(r.Error.Message, "kind") {
		t.Fatalf("a kind was accepted: %+v", r.Error)
	}
	var list []workspaceInfo
	json.Unmarshal(c.ok("workspace.list", map[string]any{}), &list)
	if len(list) != 2 || list[1].Name != "Receipts 2026" || len(list[1].Mounts) != 1 {
		t.Fatalf("list: %+v", list)
	}
	var details sessionDetails
	json.Unmarshal(c.ok("session.open", map[string]any{"repo": docs}), &details)
	if len(details.Workspace.Mounts) != 1 || details.Workspace.Mounts[0].Path != ref {
		t.Fatalf("session workspace: %+v", details.Workspace)
	}
	shell := false
	for _, tool := range details.Tools {
		shell = shell || tool.Name == "shell-exec"
	}
	if !shell {
		t.Fatal("a workspace session does not offer shell-exec")
	}
	if r := c.call("session.eval", map[string]any{"id": details.ID, "source": "(+ 1 2)"}); r.Error != nil {
		t.Fatalf("a workspace session refused Scheme: %+v", r.Error)
	}
	c.ok("workspace.remove", map[string]any{"path": code})
	json.Unmarshal(c.ok("workspace.list", map[string]any{}), &list)
	if len(list) != 1 {
		t.Fatalf("after remove: %+v", list)
	}
}

func TestForgetWorkspaceHistoryAndLastPick(t *testing.T) {
	o := options(t)
	socket, _ := start(t, o)
	c := connect(t, socket)
	c.hello()
	repo := t.TempDir()
	id := opened(t, c, repo)
	forgotten := func() []string {
		t.Helper()
		var list []string
		if err := json.Unmarshal(c.ok("workspace.forgotten", map[string]any{}), &list); err != nil {
			t.Fatal(err)
		}
		return list
	}
	c.ok("session.close", map[string]any{"id": id})
	c.ok("workspace.active", map[string]any{"path": repo})
	c.ok("workspace.remove", map[string]any{"path": repo})
	var last workspaceActiveResult
	if err := json.Unmarshal(c.ok("workspace.active", map[string]any{}), &last); err != nil || last.Path != "" {
		t.Fatalf("forgotten last pick: %+v %v", last, err)
	}
	if got := forgotten(); len(got) != 1 || got[0] != config.CanonicalPath(repo) {
		t.Fatalf("forgotten list: %v", got)
	}
	// workspace.list keeps its one result type, the named workspaces.
	var named []workspaceInfo
	if err := json.Unmarshal(c.ok("workspace.list", map[string]any{}), &named); err != nil || len(named) != 0 {
		t.Fatalf("workspace.list: %+v %v", named, err)
	}
	// The task is kept, so it resumes. Resuming a task there, starting one,
	// or naming the folder is using it again, and each brings it back.
	c.ok("session.resume", map[string]any{"id": id})
	if got := forgotten(); len(got) != 0 {
		t.Fatalf("resuming a task left the folder forgotten: %v", got)
	}
	c.ok("workspace.remove", map[string]any{"path": repo})
	opened(t, c, repo)
	if got := forgotten(); len(got) != 0 {
		t.Fatalf("a new task left the folder forgotten: %v", got)
	}
	c.ok("workspace.remove", map[string]any{"path": repo})
	c.ok("workspace.save", map[string]any{"path": repo, "name": "Again", "mounts": []any{}})
	if err := json.Unmarshal(c.ok("workspace.list", map[string]any{}), &named); err != nil || len(named) != 1 || len(forgotten()) != 0 {
		t.Fatalf("re-added: %+v %v", named, err)
	}
	if r := c.call("workspace.remove", map[string]any{"path": "relative"}); r.Error == nil {
		t.Fatal("forgot a relative path")
	}
}

func TestRestoreAKeptVersionAsksFirst(t *testing.T) {
	o := options(t)
	path, _ := start(t, o)
	c := connect(t, path)
	c.hello()
	repo := t.TempDir() // no .git: nodwyn keeps versions
	id := opened(t, c, repo)
	subscribed(t, c, id, 0, 100)
	for _, content := range []string{"first", "second"} {
		eval(c, id, `(fs-write "a.txt" "`+content+`")`)
		p := prompt[event.Confirm](t, c, event.PromptConfirm)
		c.ok("session.answer", map[string]any{"id": id, "prompt_id": p.ID, "reply": "y"})
		finishEval(t, c)
	}
	var versions []prim.Version
	json.Unmarshal(c.ok("versions.list", map[string]any{"repo": repo, "path": "a.txt"}), &versions)
	if len(versions) != 1 {
		t.Fatalf("versions: %+v", versions)
	}
	if r := c.call("session.restore", map[string]any{"id": id, "path": "a.txt", "hash": "0000000000000000000000000000000000000000000000000000000000000000"}); r.Error == nil {
		t.Fatal("restored an unknown version")
	}
	c.ok("session.restore", map[string]any{"id": id, "path": "a.txt", "hash": versions[0].Hash})
	p := prompt[event.Confirm](t, c, event.PromptConfirm)
	if p.Prompt.Path != "a.txt" || p.Prompt.Detail == "" {
		t.Fatalf("restore prompt: %+v", p.Prompt)
	}
	c.ok("session.answer", map[string]any{"id": id, "prompt_id": p.ID, "reply": "y"})
	result := prompt[event.Policy](t, c, event.PolicyResult)
	if !result.Saved || result.Name != "restore" {
		t.Fatalf("restore result: %+v", result)
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "a.txt")); string(b) != "first" {
		t.Fatalf("a.txt: %q", b)
	}
	json.Unmarshal(c.ok("versions.list", map[string]any{"repo": repo, "path": "a.txt"}), &versions)
	if len(versions) != 2 {
		t.Fatalf("the restore itself was not undoable: %+v", versions)
	}
}

// The folder the console last picked for a new task is the daemon's to
// keep: the window's console is on a new loopback port every launch (ADR
// 30), so the browser's own memory cannot carry a pick across a restart,
// and the next daemon reads it back from the config directory.
func TestVersionsDiff(t *testing.T) {
	o := options(t)
	socket, _ := start(t, o)
	c := connect(t, socket)
	c.hello()
	repo := t.TempDir()
	opened(t, c, repo)
	abs := filepath.Join(repo, "a.txt")
	before := "before\n"
	if err := os.WriteFile(abs, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	v := &prim.Versions{Dir: prim.VersionsDir(repo)}
	if err := v.Keep(abs); err != nil {
		t.Fatal(err)
	}
	list, err := prim.ListVersions(v.Dir, abs)
	if err != nil || len(list) != 1 {
		t.Fatalf("versions: %+v %v", list, err)
	}
	for _, tc := range []struct {
		name, current, want string
		missing             bool
	}{
		{"replacement", "after\n", "+after", false},
		{"addition", "before\nadded\n", "+added", false},
		{"identical", before, "", false},
		{"deletion", "", "-before", true},
		{"large bytes", strings.Repeat("x", 128<<10+1), "diff too large", false},
		{"large lines", strings.Repeat("x\n", 6001), "diff too large", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.missing {
				if err := os.Remove(abs); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(abs, []byte(tc.current), 0o600); err != nil {
				t.Fatal(err)
			}
			var result struct {
				Label string `json:"label"`
				Diff  string `json:"diff"`
			}
			if err := json.Unmarshal(c.ok("versions.diff", map[string]any{"repo": repo, "path": "a.txt", "hash": list[0].Hash}), &result); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(result.Label, "Kept version → current file") || !strings.Contains(result.Diff, tc.want) {
				t.Fatalf("comparison: %+v", result)
			}
			if tc.name == "identical" && strings.Contains(result.Diff, "@@") {
				t.Fatalf("identical diff: %s", result.Diff)
			}
		})
	}
	if err := os.WriteFile(abs, []byte(strings.Repeat("x", 128<<10+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := v.Keep(abs); err != nil {
		t.Fatal(err)
	}
	list, err = prim.ListVersions(v.Dir, abs)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(c.ok("versions.diff", map[string]any{"repo": repo, "path": "a.txt", "hash": list[0].Hash})), "diff too large") {
		t.Fatal("oversized kept version was rendered")
	}
}

func TestVersionsDiffRejectsUnsafeInputs(t *testing.T) {
	o := options(t)
	socket, _ := start(t, o)
	c := connect(t, socket)
	var hello struct {
		Methods []string `json:"methods"`
	}
	if err := json.Unmarshal(c.ok("hello", map[string]any{"protocol": 1}), &hello); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(hello.Methods, ","), "versions.diff") {
		t.Fatal("versions.diff is not available")
	}
	repo := t.TempDir()
	opened(t, c, repo)
	abs := filepath.Join(repo, "a.txt")
	if err := os.WriteFile(abs, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	v := &prim.Versions{Dir: prim.VersionsDir(repo)}
	if err := v.Keep(abs); err != nil {
		t.Fatal(err)
	}
	list, err := prim.ListVersions(v.Dir, abs)
	if err != nil || len(list) != 1 {
		t.Fatalf("versions: %+v %v", list, err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(repo, "escape")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ repo, path, hash string }{
		{repo, "../outside", list[0].Hash}, {repo, "/etc/passwd", list[0].Hash},
		{repo, "escape/a.txt", list[0].Hash}, {repo, ".env", list[0].Hash},
		{repo, "a.txt", "../index.jsonl"}, {repo, "a.txt", strings.Repeat("0", 64)},
		{repo, "other.txt", list[0].Hash}, {t.TempDir(), "a.txt", list[0].Hash},
	} {
		if r := c.call("versions.diff", map[string]any{"repo": tc.repo, "path": tc.path, "hash": tc.hash}); r.Error == nil {
			t.Errorf("accepted unsafe input: %+v", tc)
		}
	}
}

func TestWorkspaceActiveSurvivesRestart(t *testing.T) {
	o := options(t)
	path, stop := start(t, o)
	c := connect(t, path)
	c.hello()
	var got workspaceActiveResult
	json.Unmarshal(c.ok("workspace.active", map[string]any{}), &got)
	if got.Path != "" {
		t.Fatalf("picked before anything was: %q", got.Path)
	}
	folder := t.TempDir()
	json.Unmarshal(c.ok("workspace.active", map[string]any{"path": folder}), &got)
	if got.Path != config.CanonicalPath(folder) {
		t.Fatalf("a pick was reported as %q, not %q", got.Path, folder)
	}
	if stored, err := config.LoadLastWorkspace(config.LastWorkspaceFile(o.Paths)); err != nil || stored != config.CanonicalPath(folder) {
		t.Fatalf("on disk: %q %v", stored, err)
	}
	if r := c.call("workspace.active", map[string]any{"path": "notes"}); r.Error == nil {
		t.Fatal("accepted a relative folder")
	}
	if r := c.call("workspace.active", map[string]any{"path": filepath.Join(folder, "gone")}); r.Error == nil {
		t.Fatal("accepted a folder that does not exist")
	}
	// A restart is a new daemon on the same config directory: it reads the
	// pick back, and a window that has not picked starts there.
	stop()
	path, _ = start(t, o)
	c = connect(t, path)
	c.hello()
	json.Unmarshal(c.ok("workspace.active", map[string]any{}), &got)
	if got.Path != config.CanonicalPath(folder) {
		t.Fatalf("after a restart: %q, not %q", got.Path, folder)
	}
}

// The choices a new task starts with are the daemon's to keep, so they
// outlive the app's window, whose console is on a new port every launch:
// what is written is read back after a restart, "no judge" stays a choice
// apart from the default, and a paired device can read but not change them.
func TestNewTaskChoicesSurviveRestart(t *testing.T) {
	o := options(t)
	path, stop := start(t, o)
	c := connect(t, path)
	c.hello()
	var got config.NewTaskChoices
	into(t, c.ok("newtask.last", map[string]any{}), &got)
	if got.RunsOn != "" || got.Hosts == nil || len(got.Hosts) != 0 {
		t.Fatalf("chosen before anything was: %+v", got)
	}
	folder := t.TempDir()
	// no_limits is an older console's: a task starts without limits now (ADR
	// 49, amended 2026-10-27), and the key is not kept.
	choices := map[string]any{
		"runs_on": "workshop",
		"hosts": []any{
			map[string]any{"host": "", "model": "fast", "effort": "low", "judge": "", "helpers": []any{"review"}, "no_limits": true, "worktree": []any{map[string]any{"folder": folder, "on": false}}},
			map[string]any{"host": "workshop", "model": "control"},
		},
	}
	c.ok("newtask.last", map[string]any{"choices": choices})
	noJudge := ""
	want := config.NewTaskChoices{RunsOn: "workshop", Hosts: []config.NewTaskForHost{
		{Host: "", Model: "fast", Effort: "low", Judge: &noJudge, Helpers: []string{"review"}, Worktree: []config.WorktreeChoice{{Folder: config.CanonicalPath(folder), On: false}}},
		{Host: "workshop", Model: "control"},
	}}
	for _, bad := range []map[string]any{
		{"hosts": []any{map[string]any{"host": "", "worktree": []any{map[string]any{"folder": "notes", "on": true}}}}},
		{"hosts": []any{map[string]any{"host": ""}, map[string]any{"host": ""}}},
		{"hosts": []any{map[string]any{"host": "", "effort": "low"}}},
	} {
		if r := c.call("newtask.last", map[string]any{"choices": bad}); r.Error == nil {
			t.Fatalf("kept %v", bad)
		}
	}
	device := connect(t, path)
	device.ok("hello", map[string]any{"protocol": 1, "via": "web:phone"})
	if r := device.call("newtask.last", map[string]any{"choices": map[string]any{"runs_on": "", "hosts": []any{}}}); r.Error == nil {
		t.Fatal("a paired device changed the choices a new task starts with")
	}
	// A restart is a new daemon on the same config directory.
	stop()
	path, _ = start(t, o)
	c = connect(t, path)
	c.hello()
	got = config.NewTaskChoices{}
	into(t, c.ok("newtask.last", map[string]any{}), &got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("after a restart:\n got %+v\nwant %+v", got, want)
	}
	if got.Hosts[1].Judge != nil {
		t.Fatal("a host whose judge was left to Settings came back with one")
	}
}

func TestUnsafeRootsAreRefused(t *testing.T) {
	o := options(t)
	os.MkdirAll(o.Paths.ConfigDir, 0o700)
	path, _ := start(t, o)
	c := connect(t, path)
	c.hello()
	home, _ := os.UserHomeDir()
	for _, root := range []string{"/", home, o.Paths.ConfigDir, filepath.Dir(o.Paths.ConfigDir)} {
		if r := c.call("session.open", map[string]any{"repo": root}); r.Error == nil {
			t.Errorf("opened a task rooted at %s", root)
		}
	}
	if r := c.call("versions.list", map[string]any{"repo": t.TempDir(), "path": "a"}); r.Error == nil {
		t.Error("listed versions of a folder nodwyn never worked in")
	}
}

// A repository with nothing committed says so, since no worktree can start
// from it, and stops saying so once there is a commit, packed or not.
func TestAWorkspaceSaysItsRepositoryHasNoCommit(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	says := func() bool { return describeWorkspace(nil, config.Registered{Path: dir}).NoCommit }
	if says() {
		t.Fatal("a folder outside git has no commit to miss")
	}
	git("init", "-q", "-b", "main")
	if !says() {
		t.Fatal("a new repository did not say that it has no commit")
	}
	git("commit", "-q", "--allow-empty", "-m", "first")
	if says() {
		t.Fatal("still says so after a commit")
	}
	git("pack-refs", "--all")
	if says() {
		t.Fatal("says so once the branch is packed")
	}
	git("checkout", "-q", "--detach")
	if says() {
		t.Fatal("says so on a detached HEAD")
	}
}

// The console's folder chooser lists folders and no file, says which one no
// task may work in, and does not look into nodwyn's own directories.
func TestFolderListNamesFoldersOnly(t *testing.T) {
	o := options(t)
	must.MkdirAll(t, o.Paths.ConfigDir, 0o700)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"beta/.git", "Alpha/inner", ".hidden"} {
		must.MkdirAll(t, filepath.Join(home, "projects", dir), 0o755)
	}
	must.WriteFile(t, filepath.Join(home, "projects", "secret.txt"), []byte("x"), 0o600)
	path, _ := start(t, o)
	c := connect(t, path)
	c.hello()
	list := func(params map[string]any) (got folderListResult) {
		t.Helper()
		if err := json.Unmarshal(c.ok("folder.list", params), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := list(map[string]any{}); got.Path != config.CanonicalPath(home) || got.Refused == "" || !slices.Contains(got.Folders, "projects") {
		t.Fatalf("the home directory: %+v", got)
	}
	projects := list(map[string]any{"path": filepath.Join(home, "projects")})
	if !slices.Equal(projects.Folders, []string{"Alpha", "beta"}) || projects.Refused != "" || projects.Git || projects.Parent != config.CanonicalPath(home) {
		t.Fatalf("a folder of folders: %+v", projects)
	}
	if got := list(map[string]any{"path": filepath.Join(projects.Path, "beta")}); !got.Git || len(got.Folders) != 0 {
		t.Fatalf("a repository: %+v", got)
	}
	if got := list(map[string]any{"path": "/"}); got.Parent != "" || got.Refused == "" {
		t.Fatalf("the whole disk: %+v", got)
	}
	for _, bad := range []string{"projects", filepath.Join(home, "missing"), filepath.Join(projects.Path, "secret.txt"), o.Paths.ConfigDir} {
		if r := c.call("folder.list", map[string]any{"path": bad}); r.Error == nil {
			t.Errorf("listed %s", bad)
		}
	}
}

// A directory that does not exist yet resolves through the links above it,
// so a root that would hold nodwyn's config is refused whether or not the
// config directory was created (on macOS /tmp and /var are links).
func TestEvalOrResolvesMissingDirectoriesThroughLinks(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	resolved, _ := filepath.EvalSymlinks(real)
	if got, want := evalOr(filepath.Join(link, "config", "nodwyn")), filepath.Join(resolved, "config", "nodwyn"); got != want {
		t.Fatalf("evalOr = %q, want %q", got, want)
	}
}

// workspace.save turns searching a folder's earlier tasks on and off, and a
// save that does not say keeps it as it was, as Home's naming of a folder
// and an older console send none; workspace.list reports it (ADR 50).
func TestWorkspaceSaveKeepsEarlierTasksUnlessGiven(t *testing.T) {
	o := options(t)
	path, _ := start(t, o)
	c := connect(t, path)
	c.hello()
	code := t.TempDir()
	save := func(params map[string]any) workspaceInfo {
		t.Helper()
		var info workspaceInfo
		params["path"], params["mounts"] = code, []any{}
		if err := json.Unmarshal(c.ok("workspace.save", params), &info); err != nil {
			t.Fatal(err)
		}
		return info
	}
	if info := save(map[string]any{"name": "code"}); info.EarlierTasks {
		t.Fatal("on without being turned on")
	}
	if info := save(map[string]any{"name": "code", "earlier_tasks": true}); !info.EarlierTasks {
		t.Fatal("not turned on")
	}
	if info := save(map[string]any{"name": "renamed"}); !info.EarlierTasks || info.Name != "renamed" {
		t.Fatalf("a save without it turned it off: %+v", info)
	}
	var list []workspaceInfo
	json.Unmarshal(c.ok("workspace.list", map[string]any{}), &list)
	if len(list) != 1 || !list[0].EarlierTasks {
		t.Fatalf("list: %+v", list)
	}
	if info := save(map[string]any{"name": "renamed", "earlier_tasks": false}); info.EarlierTasks {
		t.Fatal("not turned off")
	}
}

// index.status describes a folder's repository index once a task built it,
// and index.forget deletes it (ADR 50).
func TestIndexStatusAndForget(t *testing.T) {
	o := options(t)
	path, _ := start(t, o)
	c := connect(t, path)
	c.hello()
	code := t.TempDir()
	if err := os.WriteFile(filepath.Join(code, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	status := func() core.IndexInfo {
		t.Helper()
		var info core.IndexInfo
		if err := json.Unmarshal(c.ok("index.status", map[string]any{"repo": code}), &info); err != nil {
			t.Fatal(err)
		}
		return info
	}
	if info := status(); info.Files != 0 || info.Trees != 0 || info.Bytes != 0 {
		t.Fatalf("no index yet: %+v", info)
	}
	var details sessionDetails
	json.Unmarshal(c.ok("session.open", map[string]any{"repo": code}), &details)
	c.ok("session.subscribe", map[string]any{"id": details.ID})
	eval(c, details.ID, "(index-update)")
	if result := finishEval(t, c); !strings.Contains(result.Value, "The index holds 1 files") {
		t.Fatalf("index-update: %+v", result)
	}
	if info := status(); info.Files != 1 || info.Trees != 1 || info.Bytes == 0 || info.Updated.IsZero() {
		t.Fatalf("after a build: %+v", info)
	}
	c.ok("index.forget", map[string]any{"repo": code})
	if info := status(); info.Files != 0 || info.Bytes != 0 {
		t.Fatalf("after forgetting: %+v", info)
	}
	if r := c.call("index.status", map[string]any{"repo": "relative"}); r.Error == nil {
		t.Fatal("a relative path was accepted")
	}
}

// Every method that names a folder to work in checks it the same way
// (P2-080): absolute, an existing directory, and not one that holds nodwyn's
// own configuration or data.
func TestMethodsCheckAFolderTheSameWay(t *testing.T) {
	o := options(t)
	path, _ := start(t, o)
	c := connect(t, path)
	c.hello()
	file := filepath.Join(t.TempDir(), "file")
	must.WriteFile(t, file, nil, 0o600)
	must.MkdirAll(t, o.Paths.ConfigDir, 0o700)
	for method, build := range map[string]func(folder string) map[string]any{
		"session.open":  func(f string) map[string]any { return map[string]any{"repo": f} },
		"worktree.open": func(f string) map[string]any { return map[string]any{"repo": f} },
		"run.start": func(f string) map[string]any {
			return map[string]any{"repo": f, "task": "t", "wall": "1m", "max_turns": 1, "auto_approve": false}
		},
		"workspace.save": func(f string) map[string]any { return map[string]any{"path": f} },
		"notes.read":     func(f string) map[string]any { return map[string]any{"repo": f} },
		"index.status":   func(f string) map[string]any { return map[string]any{"repo": f} },
	} {
		for what, folder := range map[string]string{"relative": "work/here", "a file": file, "missing": "/nonexistent-nodwyn-folder", "nodwyn's own configuration": o.Paths.ConfigDir} {
			r := c.call(method, build(folder))
			// Reading notes or an index needs no folder to exist, only an absolute path.
			readsOnly := method == "notes.read" || method == "index.status"
			if readsOnly && (what == "a file" || what == "missing" || what == "nodwyn's own configuration") {
				continue
			}
			if r.Error == nil || r.Error.Code != -32602 {
				t.Errorf("%s accepted %s: %+v", method, what, r.Error)
			}
		}
	}
}

// hosts.project.list lists the hosts people allowed a folder's commands to
// reach from the work box (ADR 65), and hosts.project.remove takes one off.
func TestProjectHostsListAndRemove(t *testing.T) {
	o := options(t)
	path, _ := start(t, o)
	c := connect(t, path)
	c.hello()
	code := config.CanonicalPath(t.TempDir())
	list := func() []string {
		t.Helper()
		var hosts []string
		if err := json.Unmarshal(c.ok("hosts.project.list", map[string]any{"repo": code}), &hosts); err != nil {
			t.Fatal(err)
		}
		return hosts
	}
	if hosts := list(); hosts == nil || len(hosts) != 0 {
		t.Fatalf("no hosts yet: %#v", hosts)
	}
	file := core.ProjectHostsFile(o.Paths, code)
	must.MkdirAll(t, filepath.Dir(file), 0o700)
	must.WriteFile(t, file, []byte(`{"hosts":[{"host":"github.com","at":"2026-12-10T00:00:00Z"},{"host":"pkg.example:8443","at":"2026-12-10T00:00:00Z"}]}`), 0o600)
	if hosts := strings.Join(list(), " "); hosts != "github.com pkg.example:8443" {
		t.Fatalf("the list: %s", hosts)
	}
	c.ok("hosts.project.remove", map[string]any{"repo": code, "host": "github.com"})
	if hosts := strings.Join(list(), " "); hosts != "pkg.example:8443" {
		t.Fatalf("after removing github.com: %s", hosts)
	}
	if r := c.call("hosts.project.remove", map[string]any{"repo": code, "host": "github.com"}); r.Error == nil {
		t.Fatal("removing a host that is not there was accepted")
	}
	if r := c.call("hosts.project.remove", map[string]any{"repo": code}); r.Error == nil {
		t.Fatal("a removal naming no host was accepted")
	}
	if r := c.call("hosts.project.list", map[string]any{"repo": "relative"}); r.Error == nil {
		t.Fatal("a relative path was accepted")
	}
}

// workspace.save labels a folder, and the label is every task's there from
// then on: one that is open takes it up at once, a client that does not send
// one keeps it, and taking it off the folder leaves the open task under it
// (ADR 71).
func TestWorkspaceSaveLabelsAFolderAndItsOpenTasks(t *testing.T) {
	o := options(t)
	server := refusing(t)
	o.Config.Control = config.Model{Provider: "openai", URL: server + "/v1", Model: "far"}
	o.Config.Models = map[string]config.Model{"near": {Provider: "openai", URL: server + "/near/v1", Model: "near", Labels: []string{"private"}}}
	path, _ := start(t, o)
	c := connect(t, path)
	c.hello()
	code := t.TempDir()
	save := func(params map[string]any) workspaceInfo {
		t.Helper()
		var info workspaceInfo
		params["path"], params["mounts"], params["name"] = code, []any{}, "code"
		if err := json.Unmarshal(c.ok("workspace.save", params), &info); err != nil {
			t.Fatal(err)
		}
		return info
	}
	open := func() sessionDetails {
		t.Helper()
		var d sessionDetails
		if err := json.Unmarshal(c.ok("session.open", map[string]any{"repo": code}), &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	labels := func(id string) []string {
		t.Helper()
		var d sessionDetails
		if err := json.Unmarshal(c.ok("session.info", map[string]any{"id": id}), &d); err != nil {
			t.Fatal(err)
		}
		return d.Labels
	}
	before := open()
	if before.Model.Name != config.ControlModel || len(before.Labels) != 0 {
		t.Fatalf("an unlabelled folder's task: %+v, labels %v", before.Model, before.Labels)
	}
	if info := save(map[string]any{"label": " private "}); info.Label != "private" || !slices.Equal(info.Labels, []string{"private"}) {
		t.Fatalf("saved %+v", info)
	}
	if got := labels(before.ID); !slices.Equal(got, []string{"private"}) {
		t.Errorf("the open task's labels: %v", got)
	}
	if d := open(); d.Model.Name != "near" || !slices.Equal(d.Labels, []string{"private"}) {
		t.Errorf("a task opened after it: %+v, labels %v", d.Model, d.Labels)
	}
	if info := save(map[string]any{}); info.Label != "private" {
		t.Errorf("a save that names no label took it off: %+v", info)
	}
	if info := save(map[string]any{"label": ""}); info.Label != "" || len(info.Labels) != 0 {
		t.Errorf("the label stayed: %+v", info)
	}
	if got := labels(before.ID); !slices.Equal(got, []string{"private"}) {
		t.Errorf("the open task lost its label with the folder: %v", got)
	}
	if r := c.call("workspace.save", map[string]any{"path": code, "name": "code", "mounts": []any{}, "label": "Not A Label"}); r.Error == nil {
		t.Error("a label that is no word was saved")
	}
}
