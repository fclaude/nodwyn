PYTHON ?= python3

MODULE  := github.com/fclaude/nodwyn
VERSION := $(shell git describe --always --dirty --abbrev=12 --exclude='*' 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build build-webview egress app test test-race test-runner test-unsharded test-race-unsharded lint exfil browser accept validate check demo selfcheck smoke live bench book expert clean

build: egress
	go build -trimpath -ldflags '$(LDFLAGS)' -o bin/nodwyn ./cmd/nodwyn

## build-webview: bin/nodwyn whose `nodwyn app` opens its own window (cgo; WebKitGTK on Linux, docs/app.md)
build-webview: egress
	CGO_ENABLED=1 scripts/webview-env.sh run go build -trimpath -tags "$$(scripts/webview-env.sh tags)" -ldflags '$(LDFLAGS)' -o bin/nodwyn ./cmd/nodwyn

## egress: bin/nodwyn-egress, the proxy a contained MCP server reaches the network through
## (ADR 23 W3b); static and for Linux, since it runs inside the server's image
egress:
	CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags '$(LDFLAGS)' -o bin/nodwyn-egress ./cmd/nodwyn-egress

## app: bin/Nodwyn.app, nodwyn with its own window (macOS; needs Xcode's command line tools)
app:
	scripts/app-macos.sh $(VERSION)

## test: the complete non-race suite for iteration; test-race is the acceptance gate.
test:
	$(PYTHON) scripts/test.py $(GO_TEST_FLAGS)

test-race: test-runner
	$(PYTHON) scripts/test.py --race $(GO_TEST_FLAGS)

test-runner:
	$(PYTHON) -B -m unittest discover -s test/runner -q

## Unsharded runs retain cross-test process state for order-dependent diagnosis.
test-unsharded:
	go test $(GO_TEST_FLAGS) ./...

test-race-unsharded:
	go test -race $(GO_TEST_FLAGS) ./...

# lint runs the analyzer from the module (a `tool` in go.mod), so an installed
# staticcheck that cannot read the toolchain's export data does not stop it.
lint:
	go vet ./...
	go tool staticcheck ./...
	scripts/lint-boundaries.sh
	scripts/lint-ingress.sh

exfil:
	go test -race $(GO_TEST_FLAGS) ./test/exfil/...

## browser: the console's browser checks (test/browser; needs Node and Playwright's Chromium,
## and fails without them). BROWSER=webkit make browser runs a subset in WebKit, the engine of
## `nodwyn app`, if it is installed (test/browser/README.md)
browser:
	bash test/browser/run.sh

## accept: lint, the race suite and the exfiltration suite, as CI runs them (ADR 13)
accept: lint test-race exfil

## check: the fast gate while working: build, gofmt, vet and the changed packages' tests, no race (ADR 37)
check:
	scripts/check.sh

## demo: the console against a scripted model on temporary directories, with tasks in every view; prints its URL
demo:
	go run ./test/browser/demo -seed

## validate: the checks what changed since upstream needs, before work is called done (ADR 37)
validate:
	@go run ./scripts/validate

## selfcheck: the candidate binary proves itself (ADR 13)
selfcheck: build
	scripts/selfcheck.sh bin/nodwyn

## smoke: manual two-turn session against the real control plane (not CI)
smoke:
	scripts/smoke.sh

## live: the live suite against the endpoint NODWYN_LIVE_* names (test/live, ADR 63; the Gitea runner's, never CI);
## LIVE_FLAGS='-run TestName' runs one scenario
live:
	go test -tags live -count=1 -p 1 -timeout 140m $(LIVE_FLAGS) ./test/live/

## bench: the benchmark (test/bench, ADR 69) against the endpoint NODWYN_BENCH_* names, with
## BENCH_FLAGS="--tasks FILE --out DIR [--label NAME] ..."; it costs what the endpoint charges.
## The manifests are test/bench/tasks/*.txt: commits, SWE-bench instances, and everyday.txt for
## work on documents, spreadsheets and folders
bench:
	go run ./test/bench run $(BENCH_FLAGS)

## book: docs/book/nodwyn.pdf (needs texlive)
book:
	cd docs/book && latexmk -pdf -interaction=nonstopmode -halt-on-error nodwyn.tex >/dev/null && latexmk -c >/dev/null

## expert: docs/expert/expert.pdf, the field guide (needs texlive)
expert:
	cd docs/expert && latexmk -pdf -interaction=nonstopmode -halt-on-error expert.tex >/dev/null && latexmk -c >/dev/null

clean:
	rm -rf bin
