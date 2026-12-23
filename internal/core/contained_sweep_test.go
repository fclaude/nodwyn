package core

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/container"
	"github.com/fclaude/nodwyn/internal/egress"
	"github.com/fclaude/nodwyn/internal/log"
)

// goneProcess is the id of a process that has ended.
func goneProcess(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

// A nodwyn that was killed leaves its server container running and the
// networks of a networked one, which Docker's address pools do not hold for
// long (P2-052). The next process removes what a process that is gone left,
// before it starts its own, and leaves what a process still there owns.
func TestStartingAContainedServerSweepsWhatADeadNodwynLeft(t *testing.T) {
	w := newContainedWorld(t)
	w.fake.AddOrphan("nodwyn-notes-crashed", goneProcess(t))
	w.fake.AddOrphan("nodwyn-notes-elsewhere", os.Getpid())
	// The first start in this process, here the review of the server's tools,
	// sweeps.
	server := w.server()
	_, manifest, err := InspectMCP(w.options(), server)
	if err != nil {
		t.Fatal(err)
	}
	server.Manifest = manifest
	w.save(server)
	if running := w.fake.Running(); slices.Contains(running, "nodwyn-notes-crashed") || !slices.Contains(running, "nodwyn-notes-elsewhere") {
		t.Fatalf("running after the sweep: %v", running)
	}
	if nets := w.fake.Networks(); slices.Contains(nets, "nodwyn-notes-crashed-in") || !slices.Contains(nets, "nodwyn-notes-elsewhere-in") {
		t.Fatalf("networks after the sweep: %v", nets)
	}
	// Once per runtime and process: a session starting later asks nothing.
	before := len(w.fake.Find("ps"))
	w.session()
	if after := len(w.fake.Find("ps")); after != before {
		t.Fatalf("a second start swept again: %d ps calls, then %d", before, after)
	}
}

// A work box that is a container runs until it is removed, so one a killed
// nodwyn left stays for good unless a sweep finds it, and it is found by its
// owner's label. Opening one sweeps too: a task without an MCP server starts
// no other container.
func TestAContainerBoxIsSweptAndSweeps(t *testing.T) {
	w := newContainedWorld(t)
	t.Setenv(config.BoxEnv, config.BoxOn)
	w.fake.AddOrphan("nodwyn-box-crashed", goneProcess(t))
	o := w.options()
	o.Provider = waitingProvider{}
	o.Config.Box.Backend, o.Config.Box.Image = config.BoxContainer, notesImage
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if backend, err := s.Box(); err != nil || backend != "container" {
		t.Fatalf("the box: %q, %v", backend, err)
	}
	box := "nodwyn-box-" + s.ID()
	if running := w.fake.Running(); slices.Contains(running, "nodwyn-box-crashed") || !slices.Contains(running, box) {
		t.Fatalf("running with the box open: %v", running)
	}
	// The next nodwyn, to which this one is gone, removes the box, its proxy
	// and its networks.
	rt := container.Runtime{Kind: "podman", Path: w.fake.Path}
	removed := rt.Sweep(t.Context(), func(int) bool { return false })
	slices.Sort(removed)
	if want := []string{box, box + "-egress", box + "-in", box + "-out"}; !slices.Equal(removed, want) {
		t.Fatalf("a sweep removed %v, want %v", removed, want)
	}
}

// Past its limit a recorder counts what its proxy reports, and says how many
// when it closes; the box's leaves out, uncounted, an allowed connection to a
// host it has reached.
func TestAProxysReportsAreRecordedUpToALimit(t *testing.T) {
	r := newRig(t, false)
	box := &egressRecorder{s: r.s, kind: log.KindBoxEgress, limit: 2, first: true}
	mcp := &egressRecorder{s: r.s, kind: log.KindMCPEgress, server: "notes", limit: 2}
	for _, rec := range []*egressRecorder{box, mcp} {
		for range 3 {
			rec.report(egress.Report{Host: "a.example", Port: 443, Allowed: true})
		}
		for range 3 {
			rec.report(egress.Report{Host: "b.example", Port: 443, Reason: "no"})
		}
		rec.close()
		rec.close()
	}
	var got []string
	for _, ev := range r.s.EventsSoFar() {
		if ev.Kind == log.KindBoxEgress || ev.Kind == log.KindMCPEgress {
			got = append(got, string(ev.Payload))
		}
	}
	want := []string{
		`{"allowed":true,"host":"a.example","port":443,"proxy":true}`,
		`{"allowed":false,"host":"b.example","port":443,"proxy":true,"reason":"no"}`,
		`{"allowed":false,"dropped":2,"reason":"2 more were not recorded"}`,
		`{"allowed":true,"host":"a.example","port":443,"server":"notes"}`,
		`{"allowed":true,"host":"a.example","port":443,"server":"notes"}`,
		`{"allowed":false,"dropped":4,"reason":"4 more were not recorded","server":"notes"}`,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("recorded:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	(*egressRecorder)(nil).report(egress.Report{Host: "a.example"}) // an inspection's
	(*egressRecorder)(nil).close()
}
