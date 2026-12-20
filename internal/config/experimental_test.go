package config

import (
	"strings"
	"testing"
)

// [experimental] holds what is still on trial: held results, off unless
// named (ADR 66, amended 2026-12-19). The terminal's old switch, terminal =
// true, still loads, since every session has the terminal now (ADR 48,
// amended 2026-12-19), and a key there that is no feature is a mistake the
// file is refused for, as everywhere else in config.toml.
func TestExperimentalHoldsHeldResultsAndTheTerminalsSwitchIsRetired(t *testing.T) {
	if Default().Experimental.Held {
		t.Fatal("held results are on by default")
	}
	c, err := Parse([]byte("[experimental]\nheld = true\n"))
	if err != nil || !c.Experimental.Held {
		t.Fatalf("the documented setting: %+v %v", c.Experimental, err)
	}
	if _, err := Parse([]byte("[experimental]\nterminal = true\n")); err != nil {
		t.Fatalf("a file written for the experimental terminal no longer loads: %v", err)
	}
	if _, err := Parse([]byte("[experimental]\nterminals = true\n")); err == nil || !strings.Contains(err.Error(), "unknown keys") {
		t.Fatalf("a mistyped feature: %v", err)
	}
}
