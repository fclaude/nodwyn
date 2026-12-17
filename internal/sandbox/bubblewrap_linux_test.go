//go:build linux

package sandbox

import (
	"os/exec"
	"testing"
)

// The box is nodwyn's own namespaces where the computer allows them, and
// bubblewrap's where it does not (ADR 65, amended 2026-12-10): the policy
// tests hold for both. Where nodwyn's own are refused, the other tests have
// run on bubblewrap already.
func TestBothLinuxBackends(t *testing.T) {
	f := open(t)
	if f.box.Backend() != "namespaces" {
		// Ubuntu 24.04 refuses user namespaces to a program without an
		// AppArmor profile, as GitHub's runners do: the box is then
		// bubblewrap's, which every other test here has exercised.
		t.Skipf("nodwyn's own namespaces are refused here, and the box is %s's", f.box.Backend())
	}
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bubblewrap is not installed")
	}
	forceBubblewrap = true
	t.Cleanup(func() { forceBubblewrap = false })
	if b := open(t).box.Backend(); b != "bubblewrap" {
		t.Fatalf("with nodwyn's own namespaces refused the box is %s's", b)
	}
	for name, test := range map[string]func(*testing.T){
		"workspace": TestWorkspaceIsReadAndWritten, "home": TestHomeIsOutOfReach, "read-only": TestOnlyGitsOwnFilesAndNodwynsStateAreReadOnly,
		"network": TestNetworkGoesThroughTheProxyOnly, "sockets": TestUnixSocketsOutsideAreRefused, "signals": TestExitStatusAndSignals,
		"processes": TestProcessesAreTheBoxsAndEndWithIt, "loopback": TestBrowserReachesOnlyTheBoxsPorts, "terminal": TestTerminal, "tmux": TestTmuxIsTheBoxsOwn,
		"userns": TestNoUserNamespacesInTheBox,
	} {
		t.Run(name, test)
	}
}

// Nothing in the work box makes a user namespace of its own, in which it
// would have the privileges to undo the box's mounts.
func TestNoUserNamespacesInTheBox(t *testing.T) {
	need(t, "unshare")
	f := open(t)
	if code, out := f.run(t, "unshare -U true && echo made-one"); code == 0 || len(out) >= 8 && out[:8] == "made-one" {
		t.Fatalf("made a user namespace in the box: status %d, %q", code, out)
	}
}
