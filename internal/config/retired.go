package config

import "github.com/BurntSushi/toml"

// retiredLimits are the keys config.toml set every task's limits with
// before a task's limits became its own (ADR 49, amended 2026-10-27).
var retiredLimits = map[string]bool{
	"budget": true, "budget.tool_calls_soft": true, "budget.tool_calls_hard": true,
	"budget.tokens_soft": true, "budget.tokens_hard": true,
	"budget.actions_soft": true, "budget.actions_hard": true,
	"budget.wall_soft": true, "budget.wall_hard": true,
	"budget.cost_soft": true, "budget.cost_hard": true,
	"loop.max_tool_calls": true,
	// Standing approvals of command prefixes, which nothing reads since
	// commands run in the work box (ADR 65, amended 2026-12-10), and of
	// write prefixes, since a write is answered once (ADR 17, amended
	// 2026-12-19).
	"policy.allow_commands": true,
	"policy.allow_writes":   true,
	// Who answered a command or a new host besides the person, and the
	// judge's threshold for answering one: the judge answers no confirm
	// since it left the loop (ADR 46, amended 2026-12-19).
	"approval.commands":       true,
	"approval.network":        true,
	"judge.approve_threshold": true,
	// The default loop's profile: there is one loop since 2026-12-19, its
	// prompt and tools chosen by whether anyone answers the session (ADR
	// 32, amended).
	"loop.profile": true,
	// The terminal's switch: every session has the terminal since
	// 2026-12-19 (ADR 48, amended).
	"experimental.terminal": true,
}

// retiredLimit reports whether k is one of retiredLimits, which a file
// written before may still hold: it loads, and nothing reads it. (The name
// is the limits'; policy.allow_commands joined them.)
func retiredLimit(k toml.Key) bool { return retiredLimits[k.String()] }
