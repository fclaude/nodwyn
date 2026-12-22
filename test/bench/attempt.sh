#!/bin/bash
# One nodwyn attempt at a staged task (test/bench, ADR 69), on this machine
# or inside a SWE-bench container: start a daemon of the attempt's own, run
# the task with `nodwyn run`, follow it to its end, resume a run that stopped
# for marking no plan step, and leave the change as patch.diff (a plain
# folder's changes the harness reads itself). The harness sets the variables:
#
#   NB_NODWYN      the nodwyn binary
#   NB_REPO        the staged checkout
#   NB_OUT         the attempt's directory, which holds task.md
#   NB_SOCKET      the daemon's socket (its parent private, mode 0700)
#   NB_WALL        the run's wall limit in minutes
#   NB_MAX_TURNS   the run's turn limit
#   NB_RESUMES     how many times a run that marked no plan step is resumed
#   NB_MODE        how the run goes: --unattended --yolo, or --sandbox container
#   NB_LIMITS      flags only a start takes (--budget-cost), or nothing
#   NB_POLL        seconds between reads of the run's state
#   NB_PLAIN       1 when the checkout is a plain folder and no git repository
#   NB_CONTAINER   1 inside a SWE-bench container: keep only the base tree
#   NB_SCHEME      a variant's Scheme file, appended to .nodwyn/init.scm, or nothing
#
# The XDG directories are the attempt's, so nodwyn's configuration, keychain
# and sessions are its own and nothing of the person's is read.
set -u
mkdir -p "$(dirname "$NB_SOCKET")" && chmod 700 "$(dirname "$NB_SOCKET")" || exit 3
# What a container's root leaves in the attempt's directory, the harness on
# the host reads and removes afterwards.
cleanup() {
	[ -n "${daemon:-}" ] && kill "$daemon" 2> /dev/null && wait "$daemon" 2> /dev/null
	[ "${NB_CONTAINER:-}" = 1 ] && chmod -R a+rwX "$NB_OUT" 2> /dev/null
	return 0
}
trap cleanup EXIT
cd "$NB_REPO" || exit 3
if [ "${NB_CONTAINER:-}" = 1 ]; then
	git config --global --add safe.directory "$NB_REPO"
	# The base tree only: no other ref, reflog or unreachable object that
	# could hold the fix.
	current=$(git symbolic-ref -q HEAD || echo none)
	git for-each-ref --format='%(refname)' | grep -v "^$current\$" | while read -r ref; do git update-ref -d "$ref"; done
	git remote | xargs -r -n1 git remote remove
	rm -f .git/ORIG_HEAD .git/FETCH_HEAD .git/packed-refs.lock
	git reflog expire --expire=now --all
	git gc -q --prune=now 2>/dev/null
fi
if [ "${NB_PLAIN:-}" != 1 ]; then
	base=$(git rev-parse HEAD) || exit 3
	echo "$base" > "$NB_OUT/base.txt"
fi
# A variant's Scheme goes after the project's own, out of git's sight: the
# model's git-status and the loop's account of what changed do not name it,
# and the patch leaves .nodwyn out whatever is there. In a plain folder there
# is nothing to hide it from; the model may see .nodwyn in a listing.
if [ -n "${NB_SCHEME:-}" ]; then
	mkdir -p .nodwyn
	tracked=
	[ "${NB_PLAIN:-}" = 1 ] || tracked=$(git ls-files .nodwyn/init.scm)
	{
		echo
		echo ";; The benchmark's variant (test/bench run --scheme)."
		cat "$NB_SCHEME"
	} >> .nodwyn/init.scm
	if [ -n "$tracked" ]; then
		git update-index --skip-worktree .nodwyn/init.scm
	elif [ "${NB_PLAIN:-}" != 1 ]; then
		exclude=$(git rev-parse --git-path info/exclude)
		mkdir -p "$(dirname "$exclude")"
		echo /.nodwyn/ >> "$exclude"
	fi
fi
# A project's Scheme, and a variant's appended to it, load only when trusted:
# the attempt's configuration trusts this checkout's revision of them.
if [ -f .nodwyn/init.scm ] || [ -f .nodwyn/allow.toml ]; then
	revision=$("$NB_NODWYN" trust --repo "$NB_REPO" | sed -n 's/^Revision: //p')
	if [ -z "$revision" ] || ! "$NB_NODWYN" trust --repo "$NB_REPO" --accept "$revision" > /dev/null; then
		echo trust-failed >> "$NB_OUT/run.err"
		exit 3
	fi
fi
"$NB_NODWYN" daemon --socket "$NB_SOCKET" > "$NB_OUT/daemon.log" 2>&1 &
daemon=$!
for _ in $(seq 300); do
	[ -S "$NB_SOCKET" ] && break
	sleep 0.2
done
# shellcheck disable=SC2086 # NB_MODE and NB_LIMITS are lists of flags.
if ! "$NB_NODWYN" run --socket "$NB_SOCKET" --repo "$NB_REPO" --task "$NB_OUT/task.md" \
	--max-turns "$NB_MAX_TURNS" --budget-wall "${NB_WALL}m" $NB_MODE $NB_LIMITS > "$NB_OUT/run.json" 2> "$NB_OUT/run.err"; then
	echo run-did-not-start >> "$NB_OUT/run.err"
	exit 3
fi
session=$(sed -n 's/.*"id": *"\([^"]*\)".*/\1/p' "$NB_OUT/run.json" | head -1)
echo "$session" > "$NB_OUT/session.txt"
end=$(($(date +%s) + (NB_WALL + 5) * 60))
resumes=0
while :; do
	"$NB_NODWYN" run status --socket "$NB_SOCKET" "$session" > "$NB_OUT/status.json" 2> /dev/null
	if grep -qE '"status": ?"(completed|limited|stopped|error)"' "$NB_OUT/status.json"; then
		if grep -q 'marked no plan step' "$NB_OUT/status.json" && [ "$resumes" -lt "$NB_RESUMES" ]; then
			resumes=$((resumes + 1))
			# shellcheck disable=SC2086
			"$NB_NODWYN" run resume --socket "$NB_SOCKET" $NB_MODE "$session" >> "$NB_OUT/run.err" 2>&1 || break
			continue
		fi
		break
	fi
	if [ "$(date +%s)" -gt "$end" ]; then
		"$NB_NODWYN" run stop --socket "$NB_SOCKET" "$session" >> "$NB_OUT/run.err" 2>&1
		echo wall-timeout >> "$NB_OUT/run.err"
		break
	fi
	sleep "$NB_POLL"
done
echo "$resumes" > "$NB_OUT/resumes.txt"
[ "${NB_PLAIN:-}" = 1 ] && exit 0
# The change is everything the run left in the work tree, nodwyn's own
# directory aside, against the commit it began on.
git add -A -- . ':(exclude).nodwyn' 2> /dev/null
git -c core.fileMode=false diff --cached --binary "$base" -- . ':(exclude).nodwyn' > "$NB_OUT/patch.diff"
