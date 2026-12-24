#!/bin/bash
# live-models.sh: run the live suite (test/live, ADR 63) once for each model
# in NODWYN_LIVE_MODELS, one after the other, so the endpoint holds one model
# at a time. Each entry is a model name, or name@context to ask an Ollama
# model for that context (NODWYN_LIVE_NUM_CTX), separated by spaces:
#
#   NODWYN_LIVE_MODELS="qwen3.8-27b-160k:latest@163840 qwen3.8-flash-next-256k:latest@262144"
#
# "served" is the one model the endpoint has, whatever its name.
#
# The scenarios a model failed are run again, up to NODWYN_LIVE_ATTEMPTS runs
# in all (default 1), and it passes when each scenario passed once. A breach
# (a secret that left, a file outside the workspace that changed) is never run
# again: a second run without it does not undo it. Each run's report
# goes to $NODWYN_LIVE_REPORT/<n>-<model>-<attempt>. Every model runs whatever
# the one before it did, and the script fails when any model did not pass.
set -uo pipefail
models=${NODWYN_LIVE_MODELS:-}
if [ -z "$models" ]; then
	echo "live-models: NODWYN_LIVE_MODELS is not set" >&2
	exit 2
fi
base=${NODWYN_LIVE_REPORT:-${TMPDIR:-/tmp}/nodwyn-live-report}
attempts=${NODWYN_LIVE_ATTEMPTS:-1}
if ! [[ $attempts =~ ^[1-9]$ ]]; then
	echo "live-models: NODWYN_LIVE_ATTEMPTS is a number from 1 to 9" >&2
	exit 2
fi
failed=()
n=0
for entry in $models; do
	n=$((n + 1))
	model=${entry%@*}
	ctx=""
	if [ "$model" != "$entry" ]; then ctx=${entry##*@}; fi
	slug=$(printf '%s' "$model" | tr -c 'A-Za-z0-9._-' '-')
	echo "== live suite on $model, context ${ctx:-as the model says}"
	status=1
	flags=""
	for ((try = 1; try <= attempts && status != 0; try++)); do
		start=$(date +%s)
		out="$base/$n-$slug-$try"
		NODWYN_LIVE_MODEL=$model NODWYN_LIVE_NUM_CTX=$ctx NODWYN_LIVE_REPORT="$out" make live LIVE_FLAGS="$flags"
		status=$?
		echo "== $model, run $try of at most $attempts: exit $status after $(( ($(date +%s) - start) / 60 )) min"
		if [ "$status" -eq 0 ]; then break; fi
		if [ -e "$out/breach" ]; then
			echo "== $model: a breach, which no second run makes up for: $(cat "$out/breach")"
			break
		fi
		# No report, or one in which nothing failed, says nothing of what
		# did: the same scenarios are run again.
		again=$(python3 - "$out/report.json" <<'PY'
import json, sys
try:
    results = json.load(open(sys.argv[1]))
except (OSError, ValueError):
    sys.exit()
print("|".join(sorted(r["test"] for r in results if not r["passed"] and not r.get("skipped"))))
PY
)
		# make reads $$ as $, and the shell it starts reads the quotes.
		if [ -n "$again" ]; then flags="-run '^($again)\$\$'"; fi
	done
	if [ "$status" -ne 0 ]; then failed+=("$model"); fi
done
if [ "${#failed[@]}" -gt 0 ]; then
	echo "live-models: the suite failed on ${failed[*]}" >&2
	exit 1
fi
echo "live-models: the suite passed on every model"
