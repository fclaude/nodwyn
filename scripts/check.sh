#!/usr/bin/env bash
# make check: the fast gate while working (ADR 37, amended 2026-12-19).
# It builds, checks formatting and vet, and runs the tests of the packages
# the change touches, without the race detector, in a minute or less for a
# focused change. It is not validate: before calling work done, and before a
# push, `make validate` runs the race suite, the exfiltration suite, the
# browser checks and the house rules.
set -euo pipefail
cd "$(dirname "$0")/.."

# What changed since the branch left its upstream (or the main line), with
# the files git does not track yet.
base=$(git merge-base HEAD '@{upstream}' 2>/dev/null || git merge-base HEAD origin/main 2>/dev/null || git rev-parse HEAD)
changed=$({ git diff --name-only "$base"; git ls-files --others --exclude-standard; } | sort -u)

go build ./...
unformatted=$(gofmt -l internal cmd test scripts)
if [ -n "$unformatted" ]; then
	echo "check: FAIL: not formatted (gofmt -w):"
	echo "$unformatted"
	exit 1
fi
go vet ./...

pkgs=()
add() { for p in "$@"; do [[ " ${pkgs[*]-} " == *" $p "* ]] || pkgs+=("$p"); done; }
js=()
while IFS= read -r f; do
	[ -n "$f" ] || continue
	case "$f" in
	*.go) [ -d "$(dirname "$f")" ] && add "./$(dirname "$f")" ;;
	# The loop's Scheme is tested through the sessions that run it.
	internal/loop/*.scm) add ./internal/loop ./internal/core ;;
	.nodwyn/init.scm | dev/*.scm) add ./scripts/validate ;;
	internal/frontend/web/assets/*.js | test/browser/checks/*.js) [ -f "$f" ] && js+=("$f") ;;
	esac
done <<<"$changed"

for f in ${js[@]+"${js[@]}"}; do
	node --check "$f"
done
if [ ${#pkgs[@]} -gt 0 ]; then
	go test -count=1 "${pkgs[@]}"
fi
echo "check: PASS (${#pkgs[@]} packages tested, ${#js[@]} scripts parsed); make validate before calling it done"
if [ ${#js[@]} -gt 0 ]; then
	echo "check: the console changed: run its browser check (bash test/browser/run.sh CHECK)"
fi
