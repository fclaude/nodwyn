;; What the host runs for each user message. When the turn must plan (a
;; supervised run's turns must), the plan gate runs first, so a project that
;; redefines agent-turn still plans; plan-gate does nothing once the turn has
;; a plan, so a strategy may also call it itself. A project that plans its
;; own way redefines nodwyn-turn.
(define (nodwyn-turn request)
  (when (plan-required?) (plan-gate request))
  (agent-turn request))

;; What the host calls with the request before nodwyn-turn, every turn, so
;; the state a turn keeps for itself starts afresh even when a project
;; redefines nodwyn-turn: the habits' own files wrap it to reset theirs. A
;; project that redefines nodwyn-turn but not turn-start keeps every reset;
;; one that redefines turn-start wraps the version it replaces.
(define (turn-start request)
  (set! turn-stopping #f)
  (set! turn-stop-tools '())
  (set! turn-stop-rounds 0)
  (set! stalled 0))

;; Set when the turn must end with a report, not more work (compact.scm:
;; the context filled twice with nothing written between): from then on the
;; model is offered only turn-stop-tools, and no tool at all once their
;; rounds are spent, so a reply without calls is its answer and the turn
;; ends there, and the finish checks ask nothing more of it.
(define turn-stopping #f)

;; While the turn stops, the tools the model is still offered and the
;; requests it may still use them in (ask-stopping); compaction's write round
;; sets them (compact.scm). A call to any other tool is not run. Once the
;; rounds are spent, turn-stop-report is said and the model is asked with no
;; tools.
(define turn-stop-tools '())
(define turn-stop-rounds 0)
(define turn-stop-report
  "The rounds you had for that are spent, and tools are off now. In a few lines say what you changed, what is left and what stands in the way; the turn ends with this answer.")

;; Replies cut at the output limit (window.output_reserve), usually by long
;; thinking, that ask-model asks again for, each time with a note to be
;; briefer; the core records each cut in the log.
(define output-cut-retries 2)

;; "Think less" alone was answered on xarray-6599 with "Let me be decisive:
;; the minimal fix that makes the MVCE correct is offset=None (the plan)",
;; dropping the option the model's own runs had just shown right (ADR 32,
;; amended 2026-10-10): a choice cut short goes to a run, not to the
;; shorter or the planned option.
(define output-cut-message
  "Your previous reply was cut off at the output limit before you finished. Think less and answer, or make your next tool call, more directly. If you were weighing options, do not settle them by which is shorter or which the plan named: write each in a line and run the check that tells them apart.")

;; model-turn, asked again when the reply was cut at the output limit with no
;; tool call to answer, up to output-cut-retries times: a cut-off reply would
;; otherwise end the turn, or leave the planner with a partial plan.
;; A plain (ask-model), the one that offers every tool, is also asked again
;; when the reply has no words and no tool call, up to empty-reply-retries
;; times, with a note saying so: such a reply would otherwise end the turn
;; with nothing for the person to read (ADR 32, amended 2026-10-06). The
;; planner and the asks that offer no tools have their own ways (plan-empty-retries)
;; or none, and keep them.
(define empty-reply-retries 1)

(define empty-reply-message
  "Your previous reply was empty: it said nothing and called no tool. Make your next tool call, or give your answer.")

(define (empty-reply? reply)
  (and (null? (assoc-ref reply 'tool-calls '()))
       (not (equal? (assoc-ref reply 'done "") "length"))
       (string-empty? (string-trim (format "~a" (assoc-ref reply 'content ""))))))

(define (ask-model . args)
  (if turn-stopping
      (ask-stopping)
      (let again ((reply (ask-model-with args)) (left empty-reply-retries))
        (if (and (null? args) (> left 0) (empty-reply? reply))
            (begin (add-message empty-reply-message)
                   (again (ask-model-with args) (- left 1)))
            reply))))

;; ask-model while the turn stops (turn-stopping): the control model,
;; offered turn-stop-tools while turn-stop-rounds last and nothing after
;; them. A model asked with few tools or none may call others it has seen
;; (compact-note skips such calls for the same reason); they are skipped
;; here, and a reply whose every call was skipped spends its round and is
;; asked again, rather than end the turn with nothing said.
(define (ask-stopping)
  (when (and (pair? turn-stop-tools) (<= turn-stop-rounds 0))
    (set! turn-stop-tools '())
    (add-message turn-stop-report))
  (let* ((offer turn-stop-tools)
         (reply (ask-model-with (list "control" (list (cons 'tools (if (pair? offer) offer #f))))))
         (calls (assoc-ref reply 'tool-calls '()))
         (offered? (lambda (c) (member (assoc-ref c 'name) offer)))
         (off (filter (lambda (c) (not (offered? c))) calls)))
    (when (pair? offer)
      (set! turn-stop-rounds (- turn-stop-rounds 1)))
    (if (null? off)
        reply
        (let ((kept (filter offered? calls)))
          (skip-tools off (if (pair? offer)
                              (string-append "the turn is ending, and only " (string-join offer ", ") " may be used now")
                              "tools are off now: write your answer as text"))
          (if (and (null? kept) (pair? offer))
              (ask-stopping)
              (cons (cons 'tool-calls kept) reply))))))

;; The terminal's tools but term-open, offered once the model has asked to
;; open one: they were 3.5 KB of every request in a session a person answers.
;; The list then changes, which the server reads again once (ADR 48, amended 2026-12-21). lean-tools keeps all six: that is
;; what was measured.
(define terminal-later-tools '("term-type" "term-keys" "term-screen" "term-wait" "term-close"))
(define terminal-asked #f)

(define (offered-args args)
  (cond ((pair? args) args)
        (lean-prompt (list "control" (list (cons 'tools lean-tools))))
        ((null? (tools-held-back)) args)
        (else (list "control" (list (cons 'tools (filter (lambda (n) (not (member n (tools-held-back)))) (tool-names))))))))

;; Tools that read code by its definitions, or a check script for it: a
;; folder without code (code-folder?) has nothing for them.
(define code-tools '("read-definition" "second-look"))

(define (tools-held-back)
  (append (if terminal-asked '() terminal-later-tools)
          (if (code-folder?) '() code-tools)))

(define (ask-model-with args)
  (let again ((reply (apply model-turn (offered-args args))) (left output-cut-retries))
    (when (pair? (filter (lambda (c) (equal? (assoc-ref c 'name) "term-open")) (assoc-ref reply 'tool-calls '())))
      (set! terminal-asked #t))
    (if (and (equal? (assoc-ref reply 'done "") "length")
             (null? (assoc-ref reply 'tool-calls '()))
             (> left 0))
        (begin (add-message output-cut-message)
               (again (apply model-turn (offered-args args)) (- left 1)))
        (begin (set! last-reasoning (assoc-ref reply 'reasoning-tokens 0))
               reply))))

;; Rounds in a row whose reply thought at length (stall-reasoning-tokens or
;; more of reasoning) and changed nothing, after which the model is told to
;; write down the design it reached and make the edit. In session
;; 20261005T151325Z-d9519026, 14 calls in a row averaged about 19,000
;; reasoning tokens each, each emitting one read and no text, the thinking
;; working out the same fix again (ADR 32, amended 2026-10-05). Its thinking
;; now goes back to it (ADR 9, amended the same day); this is for a model
;; whose does not. 0 rounds turns it off.
(define stall-rounds 3)
(define stall-reasoning-tokens 10000)
(define stall-message
  "You have thought at length for several rounds in a row without changing anything, and that thinking may not reach your next request. Write the design you have reached in a few lines, as a plan step's note (plan-step) or a plan (plan-write), then make the edit it calls for.")
(define last-reasoning 0) ; the reasoning tokens of the latest reply
(define stalled 0)        ; the rounds in a row that thought at length and changed nothing

;; After a round's calls are answered: count it if its reply thought at
;; length and none of its calls wrote anything, and say stall-message once
;; the count reaches stall-rounds.
(define (stall-check calls)
  (if (or (<= stall-rounds 0) (< last-reasoning stall-reasoning-tokens) (pair? (filter edit-call? calls)))
      (set! stalled 0)
      (begin (set! stalled (+ stalled 1))
             (when (>= stalled stall-rounds)
               (add-message stall-message)
               (set! stalled 0)))))

;; A knob that depends on the model is a number, which holds for every
;; model, or a table: rows of (family . value) and a (default . value) row,
;;   '(("glm" . 20) (default . 12))
;; A family is the front of the model's id as its provider spells it, without
;; any "vendor/" ("qwen" fits qwen3.8-27b and qwen/qwen3.8-27b alike), and the
;; first row that fits wins, so a narrower family goes before a broader one. A
;; model no row fits gets the default row. The model is the control model as
;; it is now, so switching it in a chat changes the value from the next use.
;; The table is reading-reminder-after.
(define (model-family-id)
  (let ((parts (string-split (guard (e (else "")) (format "~a" (assoc-ref (model-info) 'model ""))) "/")))
    (if (null? parts) "" (car (reverse parts)))))

(define (tuned knob)
  (if (not (list? knob))
      knob
      ;; The model is asked about only when a family row could use it.
      (let ((id (and (pair? (filter (lambda (row) (string? (car row))) knob)) (model-family-id))))
        (let find ((rows knob) (fallback #f))
          (cond ((null? rows) fallback)
                ((equal? (car (car rows)) 'default) (find (cdr rows) (cdr (car rows))))
                ((string-prefix? (car (car rows)) id) (cdr (car rows)))
                (else (find (cdr rows) fallback)))))))

;; The default agent loop: first the plan gate (plan.scm), then ask the
;; model; while it asks for tools, run them (agent tools through their
;; sub-agents, agents.scm) and ask again; a reply without tool calls ends the
;; turn. Between rounds the context is compacted once it passes
;; compact-threshold (compact.scm; just under the window's high water by
;; default). A request starting with /compact compacts the conversation now
;; instead (compact.scm), and one starting with /optimize runs the optimizer
;; (optimize.scm). A project may redefine agent-turn in .nodwyn/init.scm
;; (docs/scheme.md §9).
(define (agent-turn request)
  (cond ((compact-request? request) (compact-turn request))
        ((optimize-request? request) (optimize-turn request))
        (else (default-agent-turn request))))

;; The finish check of a run in sandbox mode ((sandbox?), ADR 55, amended
;; 2026-10-19): the first time a turn ends on the model's word (a reply
;; without tool calls, no reminder or review due), the model is asked to look
;; at its result as someone who did not watch it work would
;; (sandbox-finish-message), and the turn goes on as the evidence loop, which
;; may end it at the next answer. A turn that a budget, the progress guard, a
;; cancellation or an error stops never gets here, and one that is stopping
;; (turn-stopping) ends on its report. Nobody reads a sandbox run as it goes,
;; and on Terminal-Bench 2.1 one twice passed a task's checks with a result
;; shaped to them and did not say so: three pixel values hard-coded to make a
;; reimplemented renderer's output byte-identical, and expected pages left in
;; place "as a fallback" behind a deploy hook. It is said in either profile,
;; lean-quiet or not, since it is sandbox mode's and not the lean ladder's;
;; once in the session, as finish-reviews counts the reviews, so a resumed
;; run may hear it again; and the log has a note for each.
(define sandbox-finish-said #f)

(define (default-agent-turn request)
  (plan-gate request)
  (if (or (unattended?) (plan-required?))
      (begin
        (evidence-loop request)
        (when (and (sandbox?) (not turn-stopping) (not sandbox-finish-said))
          (set! sandbox-finish-said #t)
          (add-message sandbox-finish-message)
          (log-note "sandbox finish check: the model was asked once to check its result before the turn ends")
          (evidence-loop request)))
      (let loop ((reply (ask-model)) (reading 0))
        (let ((calls (assoc-ref reply 'tool-calls '())))
          (unless (null? calls)
            (run-calls calls)
            (maybe-compact request reply)
            (let ((reading (reading-rounds calls reading)))
              (loop (ask-model) reading)))))))

;; Tools that only look, at the repository or at the conversation: a round
;; whose calls are all among them neither changes nor runs anything. A
;; project that adds tools of its own that only look may add them to the
;; list.
(define look-tools
  '("fs-read" "fs-list" "fs-find" "index-grep" "read-definition" "git-status" "git-diff"
    "index-search" "recall"))

;; A shell-exec call that only looks too: it reads, searches or lists, and
;; writes, runs and changes nothing. On the benchmark's matplotlib-25960 the
;; shell2 arm (shell-exec and fs-edit only) made 21 read-only calls and ended
;; its turn with no edit: the nudge above counted rounds of the dedicated
;; read tools only, so grep, sed -n and cat through the shell never added up
;; (ADR 32, amended 2026-10-17).
(define shell-look-words '("grep " "rg " "find " "ls " "ls\n" "cat " "head " "tail " "sed -n" "wc " "nl " "which " "git log" "git show" "git diff" "git status" "git blame" "git grep" "tree "))
(define shell-act-words '(">" "sed -i" "tee " "python" "pytest" "make " "pip " "conda " "npm " "git checkout" "git stash" "git apply" "git reset" "git commit" "rm " "mv " "cp " "mkdir " "chmod " "patch " "perl "))

(define (shell-look? call)
  (and (equal? (assoc-ref call 'name) "shell-exec")
       (let ((line (command-line call)))
         (and (not (string-empty? line))
              (let any ((ws shell-look-words)) (and (pair? ws) (or (string-contains? line (car ws)) (any (cdr ws)))))
              (not (let any ((ws shell-act-words)) (and (pair? ws) (or (string-contains? line (car ws)) (any (cdr ws))))))))))

;; Its switch, lean-shell-look, went on 2026-12-20: off, it changed nothing
;; an unattended run does (the reading reminder is off, and the finish
;; review is not made there), and its arm of commit-bench-10 came to 16 of
;; 20 against the default's 18, the benchmark's noise (ADR 32, amended).
(define (look-call? call) (or (member (assoc-ref call 'name) look-tools) (shell-look? call)))

;; Rounds in a row that only look, after which the model is told to write
;; down what it found and answer or plan (reading-reminder-message). A chat
;; turn (ADR 32, amended 2026-10-02) had what it needed by its sixth round
;; and read on for 34 more, saying nothing: its thinking was not sent back
;; then, and is a summary when it is, so every request began again from
;; the tool results and read more to confirm the same conclusion. 0 turns the reminder off.
;;
;; A table (tuned): no family has a row. In the local session logs (73
;; sessions, 2026-10-05) the reminder at 12 ended the reading in the next
;; round for 8 of 11 muse-spark turns; glm, qwen and deepseek often read on
;; after it (16 of 27, 5 of 13 and 0 of 2 stopped at once), which another
;; count would not change; and gpt-6.1-sol and gpt-6-luna never read 12
;; rounds in a row (2 to 3 calls a round; longest runs 7 and 5), claude-sonnet
;; once. Add a row when a family's logs show 12 is wrong for it.
(define reading-reminder-after '((default . 12)))
;; Given where nobody answers (2026-12-21). It was off everywhere from
;; 2026-10-17, on a reading of 47 firings: about 8 weakly helped, 20 changed
;; nothing, 15 were false alarms and up to 4 may have hurt. Measured on
;; commit-bench-10 with Muse Glimmer, two arms with it took a fifth fewer
;; output tokens and less time than three without it on the same server, and
;; lost no task by it. A session a person answers was not measured, and keeps
;; none (ADR 32, amended 2026-12-21).
(define lean-no-read-reminder (not (unattended?)))

;; The rounds in a row that only looked, counting this round's calls: when
;; they reach reading-reminder-after the reminder is added, after the
;; calls are answered, and the count starts again.
(define (reading-rounds calls reading)
  (stall-check calls)
  (let ((after (if lean-no-read-reminder 0 (tuned reading-reminder-after))))
    (cond ((or (<= after 0) (pair? (filter (lambda (c) (not (look-call? c))) calls))) 0)
          ((< (+ reading 1) after) (+ reading 1))
          (else (add-message (if (reviewed?)
                                 (reading-reminder-reviewed-message after)
                                 (reading-reminder-message after)))
                0))))

;; A turn ends on the model's word, with one reminder: a turn that changed
;; nothing is told so once (finish-no-change-lean-message), and after it a
;; turn that has run a test or check may end unchanged, since the code may
;; already do what the request asks. When a person reads the answer before
;; anything else happens ((reviewed?): a chat, or a run's turn a checkpoint
;; follows), the turn may end unchanged after the reminder whatever it ran,
;; since the request may ask for a proposal first. Test commands that keep
;; failing to run get finish-unrunnable-message once, so a broken
;; environment ends in an honest report rather than a spent budget.
;; The scratch directory is not the repository: writing the check script
;; there is not a change, and running it is a test run, as the check loop
;; asks (prompts.scm). In a git work tree git says what changed, edits made
;; through the shell included.
;; The lean ladder, rung 2 (2026-10-16), dropped what the harness says to the
;; model while it works and as it ends: the finish review where nobody reads
;; the answer, the reminders that a turn is untested or its last run failed,
;; the question on an edited test, the hint on failures the unchanged code
;; has. It keeps what keeps a run safe (the guard, the budget, the progress
;; guard, the context window). Of dsl23's 4,385 requests in 121 tasks, 707
;; came after the finish review began, and 17% of its cost. Its switches,
;; lean-quiet, finish-reminders and finish-review-limit, were removed on
;; 2026-12-20, when turning each back on tied with the default on
;; commit-bench-10 (18 of 20 each, the review 15% dearer), and the review
;; itself on 2026-12-21 (ADR 32, amended).
;; A turn that changed nothing is still told so once: shell2 on
;; matplotlib-25960 ended its turn with no edit and no patch.
(define lean-empty-reminders 1)
(define unrunnable-after 6) ; failed test commands in a row before the way out is offered

;; Words that mark a command as running tests, across ecosystems; a project
;; may redefine the list.
(define test-command-words
  '("pytest" "unittest" "runtests" "tox" "nox" "bin/test" "go test" "cargo test"
    "npm test" "npm run test" "yarn test" "pnpm test" "jest" "vitest" "mocha"
    "mvn test" "gradle test" "gradlew test" "ctest" "make test" "make check"
    "make validate" "go run ./scripts/validate" "make verify" "make ci"
    "rspec" "rake test" "phpunit" "dotnet test" "mix test" "swift test"))

;; The tools a repository registers to run a command for the model, as the
;; command each runs: the tool, the program, the words before the tool's
;; argument, and that argument's name (#f for none). A trusted repository's
;; .nodwyn/init.scm runs its whole check, its Go tests and its make targets
;; through such tools, and the harness counted shell-exec runs only, so the
;; harness never saw them: on
;; commit-bench (dsl18m, 1e595e5, 2026-10-14) the end-of-turn evidence
;; message fired in every trusted attempt, mostly after a validate or go-test
;; run that had passed since the last edit (3422faf1: steps 3, 4, 6 and 8 said
;; not to have passed after validate passed at call 111; ADR 32, amended
;; 2026-10-14). A project may add its own.
(define tool-commands
  '(("validate" "make" ("validate") #f)
    ("go-test" "go" ("test") "pkg")
    ("run-make" "make" () "target")))

;; A call to one of tool-commands as the shell-exec call that runs its
;; command, made from the call's own arguments; any other call as it is.
(define (tool-call call)
  (let ((row (assoc (format "~a" (assoc-ref call 'name "")) tool-commands)))
    (if (not row)
        call
        (let* ((a (guard (e (else '())) (json-parse (format "~a" (assoc-ref call 'args "{}")))))
               (param (list-ref row 3))
               (value (and param (pair? a) (assoc-ref a param #f))))
          (list (cons 'name "shell-exec") (cons 'id (assoc-ref call 'id ""))
                (cons 'args (json-emit (list (cons "cmd" (list-ref row 1))
                                             (cons "args" (append (list-ref row 2) (if (string? value) (list value) '())))))))))))

;; The status a tool-commands tool's text says its command exited with: its
;; first line when that is "exit N" (dev/go.scm), else the first line that
;; reports a background run's exit ("p1: exited 0 (make validate)", the
;; validate tool), else #f.
(define (tool-status text)
  (let ((lines (string-split text "\n")))
    (or (let ((words (if (pair? lines) (string-split (car lines) " ") '())))
          (and (= (length words) 2) (equal? (car words) "exit")
               (let ((n (string->number (cadr words)))) (and (integer? n) n))))
        (let walk ((ls lines))
          (and (pair? ls)
               (or (let ((words (string-split (car ls) " ")))
                     (and (>= (length words) 3) (string-suffix? ":" (car words)) (equal? (cadr words) "exited")
                          (let ((n (string->number (caddr words)))) (and (integer? n) n))))
                   (walk (cdr ls))))))))

;; A result of one of tool-commands as shell-exec gives one: the status, and
;; the tool's text as what the command printed. It is tool output: it says
;; whether the run counts, and goes into no call.
(define (tool-result call result)
  (if (not (assoc (format "~a" (assoc-ref call 'name "")) tool-commands))
      result
      (let* ((text (format "~a" (assoc-ref result 'value "")))
             (status (tool-status text)))
        (list (cons 'ok (assoc-ref result 'ok #f))
              (cons 'value (json-emit (if status
                                          (list (cons "status" status) (cons "stdout" text))
                                          (list (cons "stdout" text)))))))))

;; A shell-exec call's command line, cmd and args joined; for a call to one of
;; tool-commands, the command it runs.
(define (command-line call)
  (let ((args (guard (e (else '())) (json-parse (assoc-ref (tool-call call) 'args "{}")))))
    (if (pair? args)
        (string-join (cons (format "~a" (assoc-ref args "cmd" ""))
                           (map (lambda (a) (format "~a" a)) (let ((l (assoc-ref args "args" '()))) (if (list? l) l '()))))
                     " ")
        "")))

(define (test-call? call)
  (and (equal? (assoc-ref (tool-call call) 'name) "shell-exec")
       (let ((line (command-line call)))
         (let any ((ws test-command-words))
           (and (pair? ws) (or (string-contains? line (car ws)) (any (cdr ws))))))))

(define (edit-call? call) (member (assoc-ref call 'name) '("fs-write" "fs-edit")))

;; (ran-ok? result), whether a test command ran, is defined by shell.scm,
;; which owns it: it reads the shell habit's plain-text results and counts a
;; run with failures as a run. The evidence loop below calls it by name.

;; How a model's call may spell a path in the scratch directory: $TMPDIR,
;; as the prompts name it, or the directory itself.
(define (scratch-prefixes)
  (let ((dir (guard (e (else #f)) (scratch-dir))))
    (append '("$TMPDIR/" "${TMPDIR}/") (if dir (list (string-append dir "/")) '()))))

;; The name inside the scratch directory of a call's path argument, or #f
;; when the path is not in it.
(define (scratch-name call)
  (let* ((a (guard (e (else '())) (json-parse (format "~a" (assoc-ref call 'args "{}")))))
         (path (if (pair? a) (format "~a" (assoc-ref a "path" "")) "")))
    (let try ((ps (scratch-prefixes)))
      (cond ((null? ps) #f)
            ((and (string-prefix? (car ps) path) (> (string-length path) (string-length (car ps))))
             (substring path (string-length (car ps)) (string-length path)))
            (else (try (cdr ps)))))))

;; Programs that only look at, move or remove a file: naming a script is
;; not running it.
(define check-run-skip '("cat" "head" "tail" "less" "more" "ls" "wc" "file" "stat" "chmod" "cp" "mv" "rm"))

;; A shell-exec call that runs one of the scripts the model wrote in the
;; scratch directory (scripts: their names there), such as its check.
(define (check-run? call scripts)
  (and (pair? scripts)
       (equal? (assoc-ref call 'name) "shell-exec")
       (let* ((a (guard (e (else '())) (json-parse (format "~a" (assoc-ref call 'args "{}")))))
              (cmd (if (pair? a) (format "~a" (assoc-ref a "cmd" "")) ""))
              (line (command-line call)))
         (and (not (member (car (reverse (string-split cmd "/"))) check-run-skip))
              (let any ((ss scripts))
                (and (pair? ss)
                     (or (let spelled ((ps (scratch-prefixes)))
                           (and (pair? ps)
                                (or (string-contains? line (string-append (car ps) (car ss)))
                                    (spelled (cdr ps)))))
                         (any (cdr ss)))))))))

;; The repository as git sees it: the lines of (git-status) after the branch
;; line, or #f where there is no git-status (not a git work tree) or git
;; fails.
(define (git-state)
  (and (guard (e (else #f)) (primitive-info "git-status") #t)
       (guard (e (else #f))
         (filter (lambda (l) (not (or (equal? (string-trim l) "") (string-prefix? "## " l))))
                 (string-split (format "~a" (git-status)) "\n")))))

;; The path in a line of (git-state).
(define (git-state-path line) (if (> (string-length line) 3) (substring line 3 (string-length line)) ""))

;; The lines of state for files git tracks.
(define (git-tracked state) (filter (lambda (l) (not (string-prefix? "?? " l))) state))

;; A call's path argument as git-status names it: relative to the root.
;; Whether a repository path is a document: what a test or a check does not
;; run, so the runs before its edit stand.
(define (doc-path? path)
  (let any ((exts '(".md" ".tex" ".rst" ".adoc")))
    (and (pair? exts) (or (string-suffix? (car exts) path) (any (cdr exts))))))

;; Whether a path (repo-path of a call's) is one inside the repository: a
;; path left absolute or climbing out of it names a file the guard refuses the
;; model, and refuses the harness too, whose own call on it is a denial no
;; strategy can catch, which ends the turn (SWE-bench's django-11400, a write
;; to /tmp after a run; ADR 32, amended 2026-10-16). The harness reads and
;; measures only paths this accepts.
(define (repo-relative? path)
  (and (not (string-empty? path))
       (not (string-prefix? "/" path))
       (not (member ".." (string-split path "/")))))

(define (repo-path call)
  (let* ((a (guard (e (else '())) (json-parse (format "~a" (assoc-ref call 'args "{}")))))
         (p (if (pair? a) (format "~a" (assoc-ref a "path" "")) ""))
         (root (guard (e (else #f)) (repository))))
    (cond ((string-prefix? "./" p) (substring p 2 (string-length p)))
          ((and root (string-prefix? (string-append root "/") p))
           (substring p (+ (string-length root) 1) (string-length p)))
          (else p))))

;; Whether git shows one of paths in lines, itself or in an untracked
;; directory.
(define (git-shows? paths lines)
  (let any ((ls lines))
    (and (pair? ls)
         (let ((shown (git-state-path (car ls))))
           (or (let match ((ps paths))
                 (and (pair? ps)
                      (or (equal? shown (car ps))
                          (and (string-suffix? "/" shown) (string-prefix? shown (car ps)))
                          (match (cdr ps)))))
               (any (cdr ls)))))))

;; The exit status of a call that ran to an exit, #f for one that did not
;; (denied, not executed, interrupted) and for a result with no status.
(define (run-status result)
  (and (assoc-ref result 'ok #f)
       (let ((v (guard (e (else #f)) (json-parse (format "~a" (assoc-ref result 'value ""))))))
         (and (pair? v)
              (let ((status (assoc-ref v "status" #f)))
                (and (integer? status) status))))))

;; What the latest test or check run since the last edit came to, given what
;; it was before: 'none (no run yet, or it did not run to an exit and leaves
;; the answer as it was), 'failed (a non-zero exit), 'passed (exit 0) or
;; 'kept (passed, and the state it passed on is kept, keep-passed).
;;
;; An exit that says the tests never ran is no outcome either: a shell's 126
;; and 127 (a program not found or not executable) and pytest's 4 and 5 (a
;; path it could not find, no tests collected). On the long-context
;; benchmark (ADR 32, amended 2026-10-10) the failing-run reminder fired for
;; a flake8 that was not installed, at the end of a line whose tests had
;; passed (django-15161), and for pytest naming a file that did not exist,
;; after the work was done and reported; the second cost 35 calls
;; (scikit-learn-13124).
(define not-run-statuses '(126 127))
(define pytest-not-run-statuses '(4 5))

(define (run-outcome call result last)
  (let ((status (run-status result)))
    (cond ((not status) last)
          ((= status 0) 'passed)
          ((member status not-run-statuses) last)
          ((and (member status pytest-not-run-statuses) (string-contains? (command-line call) "pytest")) last)
          (else 'failed))))

;; A run on the copy of the last commit the working rules compare with
;; ($TMPDIR/base): it says how the unchanged code fares, not the change.
(define (base-run? call)
  (let ((line (command-line call))
        (dir (guard (e (else #f)) (scratch-dir))))
    (or (string-contains? line "$TMPDIR/base")
        (string-contains? line "${TMPDIR}/base")
        (and dir (string-contains? line (string-append dir "/base"))))))

;; What a shell-exec result printed, its output and its errors.
(define (run-output result)
  (let ((v (guard (e (else #f)) (json-parse (format "~a" (assoc-ref result 'value ""))))))
    (if (pair? v)
        (string-append (format "~a" (assoc-ref v "stdout" "")) "\n" (format "~a" (assoc-ref v "stderr" "")))
        "")))

;; The number before a word in a run's summary line, "3 passed, 1 failed in
;; 0.4s" (pytest) or "Tests: 3 passed, 4 total" (jest): 3 for "passed"; #f
;; when the line has none.
(define (summary-count line word)
  (let walk ((ts (string-split line " ")))
    (cond ((or (null? ts) (null? (cdr ts))) #f)
          ((and (string->number (car ts))
                (equal? (let ((w (cadr ts))) (if (string-suffix? "," w) (substring w 0 (- (string-length w) 1)) w)) word))
           (string->number (car ts)))
          (else (walk (cdr ts))))))

(define (summary-counts? line words)
  (let any ((ws words))
    (and (pair? ws) (let ((n (summary-count line (car ws)))) (or (and n (> n 0)) (any (cdr ws)))))))

;; The lines of a run's output that show tests passing, whatever the
;; language: go test's "--- PASS: TestX" and "ok  <tab>package", pytest's
;; and jest's "3 passed", unittest's and Django's "OK", cargo's "test result:
;; ok.", rspec's "3 examples, 0 failures", and validate's summary (ADR 32,
;; amended 2026-10-16: only Go's and validate's were read, so a Python run
;; piped through tail was no run that passed).
(define (passing-lines output)
  (filter (lambda (l)
            (let ((t (string-trim l)))
              (or (string-contains? l "--- PASS: ") (string-prefix? "ok  \t" l) (string-prefix? "validate: PASS" l)
                  (and (summary-count t "passed") (> (summary-count t "passed") 0) (not (summary-counts? t '("failed" "failures" "error" "errors"))))
                  (equal? t "OK") (string-prefix? "OK (" t)
                  (string-prefix? "test result: ok." t)
                  (and (string-contains? t " 0 failures") (or (string-contains? t " examples,") (string-contains? t " example,"))))))
          (string-split output "\n")))

;; The failures a test run's output reports: Go's "--- FAIL: TestX (0.00s)"
;; (a sub-test as TestX/case) and "FAIL<tab>package<tab>0.3s" (a package, as
;; "package <path>"), pytest's "FAILED path::test - why", unittest's
;; "FAIL: test (module.Class)" and "ERROR: ...", cargo's, jest's and rspec's,
;; each once, in the order the output gives them. A run that names one is a run
;; that got to its tests (tests-ran?).
(define (failure-line-name l)
  (let ((first-word (lambda (text)
                      (let ((words (string-split text " ")))
                        (and (pair? words) (not (string-empty? (car words))) (car words))))))
    (cond ((string-prefix? "--- FAIL: " l) (first-word (substring l 10 (string-length l))))
          ((string-prefix? "FAIL\t" l)
           (let* ((fields (string-split l "\t"))
                  (word (and (pair? (cdr fields)) (first-word (cadr fields)))))
             (and word (string-append "package " word))))
          ((string-prefix? "FAILED " l) (first-word (substring l 7 (string-length l))))
          ((string-prefix? "FAIL: " l)
           (let ((rest (string-trim (substring l 6 (string-length l))))) (and (not (string-empty? rest)) rest)))
          ((string-prefix? "ERROR: " l)
           (let ((rest (string-trim (substring l 7 (string-length l))))) (and (not (string-empty? rest)) rest)))
          ;; cargo's "test calc::subs ... FAILED", jest's "● suite › case",
          ;; rspec's "rspec ./spec/calc_spec.rb:12 # description".
          ((and (string-prefix? "test " l) (string-suffix? " ... FAILED" l))
           (first-word (substring l 5 (string-length l))))
          ((and (string-prefix? "● " l) (string-contains? l " › "))
           (string-trim (substring l 2 (string-length l))))
          ((string-prefix? "rspec ./" l) (first-word (substring l 6 (string-length l))))
          (else #f))))

(define (failure-names output)
  (let walk ((lines (string-split output "\n")) (out '()))
    (if (null? lines)
        (reverse out)
        (let ((name (failure-line-name (string-trim (car lines)))))
          (walk (cdr lines) (if (and name (not (member name out))) (cons name out) out))))))

(define (package-name? name) (string-prefix? "package " name))

;; The names in more that names lacks, in front of names.
(define (names-union more names)
  (append (filter (lambda (n) (not (member n names))) more) names))

;; Whether the turn has changed the repository: the file tools wrote to it,
;; or git sees a tracked file differ from how the turn found it.
(define (turn-changed? before edited)
  (or edited
      (if before
          (let ((now (git-state)))
            (and now (not (equal? (git-tracked now) (git-tracked before)))))
          (folder-changed?))))

;; In a turn nobody reads, a test run that passed after the turn changed
;; something is a state worth going back to: the host keeps it, and puts it
;; back if a hard limit or the progress guard stops the turn later, which
;; ends this strategy and with it any chance to (ADR 18, amended
;; 2026-10-06). A turn that has changed nothing keeps nothing: the state
;; its tests passed on before any edit is no result to go back to. A keep
;; that fails is not tried again for the same run; the host remembers why.
(define (keep-passed outcome before edited)
  (if (and (equal? outcome 'passed) (unattended?) (turn-changed? before edited))
      (begin (guard (e (else #f)) (keep-passing))
             'kept)
      outcome))

;; The simple commands a shell-exec or shell-start call runs: a -c line
;; read as the shell reads it (shell-commands), so a here-document's body, a
;; quoted pattern and a redirection's target are no command.
(define (call-commands call)
  (let* ((a (guard (e (else '())) (json-parse (format "~a" (assoc-ref call 'args "{}")))))
         (cmd (if (pair? a) (format "~a" (assoc-ref a "cmd" "")) ""))
         (args (if (pair? a)
                   (let ((l (assoc-ref a "args" '()))) (if (list? l) (map (lambda (x) (format "~a" x)) l) '()))
                   '())))
    (if (string-empty? cmd) '() (guard (e (else '())) (shell-commands cmd args)))))

;; A background run's exit status, from the first line shell-start,
;; shell-read and shell-stop give ("p1: exited 0 (the command line)"), or #f
;; while it runs. It is tool output: it decides whether the run counts and
;; goes into the result background-result makes, never into a call.
(define (proc-exit-status result)
  (and (assoc-ref result 'ok #f)
       (let* ((line (car (string-split (format "~a" (assoc-ref result 'value "")) "\n")))
              (head (string-split line ": "))
              (words (if (pair? (cdr head)) (string-split (cadr head) " ") '())))
         (and (pair? words) (equal? (car words) "exited") (pair? (cdr words))
              (let ((status (string->number (cadr words))))
                (and (integer? status) status))))))

;; The id a shell-start's result names ("p1"): tool output, only ever compared
;; with the id a later shell-read or shell-stop call names.
(define (proc-id result)
  (and (assoc-ref result 'ok #f)
       (let ((id (car (string-split (car (string-split (format "~a" (assoc-ref result 'value "")) "\n")) ":"))))
         (and (not (string-empty? id)) id))))

;; The id a shell-read or shell-stop call names, in the model's own words.
(define (proc-call-id call)
  (let ((a (guard (e (else '())) (json-parse (format "~a" (assoc-ref call 'args "{}"))))))
    (and (pair? a) (let ((id (assoc-ref a "id" #f))) (and (string? id) id)))))

;; The background runs started since the last edit are kept as two lists in
;; step: the ids their results named (ids) and the shell-start calls (calls).
;; A value made from a tainted one is tainted, so a call looked up through a
;; pair holding a tool-output id would carry the taint of the shell's output,
;; and a command the harness built from it would be refused: on commit-bench (nodwyn c768750, 556d6d12) that
;; ended a finished turn in an error. The ids are only compared, and a call
;; comes from the calls list alone.
(define (started-call id ids calls)
  (cond ((or (not id) (null? ids) (null? calls)) #f)
        ((equal? (car ids) id) (car calls))
        (else (started-call id (cdr ids) (cdr calls)))))

(define (started-calls-without id ids calls)
  (cond ((or (null? ids) (null? calls)) '())
        ((equal? (car ids) id) (started-calls-without id (cdr ids) (cdr calls)))
        (else (cons (car calls) (started-calls-without id (cdr ids) (cdr calls))))))

(define (started-ids-without id ids)
  (filter (lambda (i) (not (equal? i id))) ids))

;; A background run that has exited, as the shell-exec call it amounts to:
;; the command shell-start ran (start), under the id of the call that saw it
;; exit. Read with waits of 60 seconds, the repository's whole check often
;; ran this way, and the loop, which counted shell-exec runs only, then asked
;; for the tests to be run after the last edit when they had been (5 of the 6
;; such reminders on commit-bench; ADR 32, amended 2026-10-16).
(define (background-call call start)
  (list (cons 'name "shell-exec") (cons 'id (assoc-ref call 'id ""))
        (cons 'args (assoc-ref start 'args "{}"))))

;; Its result: the status it exited with, as shell-exec reports one.
(define (background-result status)
  (list (cons 'ok #t) (cons 'value (string-append "{\"status\": " (number->string status) "}"))))

;; A repository's whole check run through the shell counts as its validate
;; tool's run. nodwyn's .nodwyn/init.scm reminds a turn that changed files
;; and did not validate after its last change, comparing (validation-state)
;; with validated-state, which only its validate tool sets; a turn that ran
;; make validate in the shell was told "validate has not run" (commit-bench,
;; A c97f9a41: twice, after make validate ran at the calls before each). The
;; benchmark runs the harness against old snapshots whose init.scm it cannot
;; change, so the harness sets validated-state as the tool does, after any
;; run of make validate that ran to an exit, in a repository that defines
;; both; elsewhere this does nothing.
;;
;; make validate is go run ./scripts/validate, and a model runs either: the
;; gate did not count the second, and asked for validate again (commit-bench,
;; dsl16r, 3422faf1; ADR 32, amended 2026-10-16). Both are validate-commands,
;; and a run of either has every effect the tool's has: it is a test run
;; (test-command-words), the whole check (whole-check-words), no check to take
;; apart (evidence-loop) and the repository's validate (validated-run).
(define validate-commands '("make validate" "go run ./scripts/validate"))

(define (validate-command? cmd)
  (let any ((vs validate-commands))
    (and (pair? vs)
         (or (equal? cmd (car vs)) (string-prefix? (string-append (car vs) " ") cmd) (any (cdr vs))))))

;; Whether a call runs a validate command: the validate tool (tool-call), or
;; a shell-exec or shell-start line with one among its commands.
(define (validate-call? call)
  (let any ((cs (call-commands (tool-call call))))
    (and (pair? cs) (or (validate-command? (car cs)) (any (cdr cs))))))

;; A validate run that ran to an exit.
(define (validate-exit? call result)
  (and (run-status result) (validate-call? call)))

;; Whether a round's calls may leave files behind that are not the model's:
;; a validate run, or a tool the repository registers to run a command
;; (tool-commands).
(define (tool-round? calls)
  (let any ((cs calls))
    (and (pair? cs)
         (or (assoc (format "~a" (assoc-ref (car cs) 'name "")) tool-commands)
             (and (member (assoc-ref (car cs) 'name) '("shell-exec" "shell-start")) (validate-call? (car cs)))
             (any (cdr cs))))))

(define (validated-run call result)
  (when (validate-exit? call result)
    (guard (e (else #f))
      (set! validated-state (validation-state)))))

;; Files a validate run, or a tool of the repository, leaves untracked are
;; its output, not the model's change. validate regenerated the untracked
;; docs/expert/expert.pdf on commit-bench (dsl20r, 6e18b7ba); the model
;; deleted it, the repository's reminder counted the deletion as a change
;; since validate and asked for validate again, which made the file again:
;; about 100k tokens in two builds, and in a third the last validate left the
;; 1 MB file in the patch (ADR 32, amended 2026-10-16). So the loop keeps what
;; the runs made (validate-made, in evidence-loop) and the repository as
;; validate left it (validate-print), says what a validate run left in its
;; own result, and sets validated-state again (validate-settle) when the
;; only thing that moved is that some of those files are gone.
;;
;; The untracked paths in a (git-state).
(define (untracked-paths state)
  (map git-state-path (filter (lambda (l) (string-prefix? "?? " l)) state)))

;; The files untracked in now that were not in before, the model's own writes
;; (written: the paths the file tools wrote) left out: what the runs between
;; made. before is #f when no run could have started, now where there is no
;; git.
(define (files-made before now written)
  (if (and before now)
      (let ((was (untracked-paths before)))
        (filter (lambda (p) (and (not (member p was)) (not (git-shows? written (list (string-append "?? " p))))))
                (untracked-paths now)))
      '()))

;; The repository as validate saw it: git's status lines and the diff of the
;; tracked files; #f where there is no git.
(define (repo-print)
  (let ((state (git-state)))
    (and state (list state (guard (e (else #f)) (format "~a" (git-diff ".")))))))

;; The status lines but for the untracked files in made.
(define (state-without state made)
  (filter (lambda (l) (not (and (string-prefix? "?? " l) (member (git-state-path l) made)))) state))

;; print, the repository as the latest validate run left it, kept in step
;; with the repository: when the only difference is untracked files in made
;; (one gone, or another made since), validate still stands for the
;; repository, so validated-state is set to what the repository is now.
;; Any other difference is a change since validate, and print is #f from then
;; on. Nothing is done while made is empty or the status is as print has it.
(define (validate-settle made print)
  (let ((now (and print (pair? made) (git-state))))
    (cond ((not now) print)
          ((equal? now (car print)) print)
          ((not (equal? (state-without now made) (state-without (car print) made))) #f)
          (else
           (let ((diff (guard (e (else #f)) (format "~a" (git-diff ".")))))
             (if (and diff (equal? diff (cadr print)))
                 (begin (guard (e (else #f)) (set! validated-state (validation-state)))
                        (list now diff))
                 #f))))))

;; Whether a failed test run shows that tests ran: a test it names failed,
;; a test or package passed, or a package says FAIL with a time of its own
;; (not [build failed]). Such a run is not one that "did not run": its
;; failures are the tests', and finish-unrunnable-message is for a command
;; that never got to them (a missing program, a package that does not build).
(define (tests-ran? result)
  (let ((out (run-output result)))
    (or (pair? (filter (lambda (n) (not (package-name? n))) (failure-names out)))
        (pair? (passing-lines out))
        (let any ((ls (string-split out "\n")))
          (and (pair? ls)
               (or (and (string-prefix? "FAIL\t" (car ls))
                        (not (string-contains? (car ls) "[build failed]"))
                        (not (string-contains? (car ls) "[setup failed]")))
                   (any (cdr ls))))))))

;; How many lines a file's changes against the last commit hold.
(define (diff-size path)
  (guard (e (else 0))
    (length (filter (lambda (l) (and (or (string-prefix? "+" l) (string-prefix? "-" l))
                                     (not (string-prefix? "+++" l)) (not (string-prefix? "---" l))))
                    (string-split (format "~a" (git-diff path)) "\n")))))

;; The size of the changes (diff-size) to each file a round's edit calls
;; write, before they are made: (path . size). Documents and scratch files are
;; left out. Nothing is measured until the turn has run a command: an edit
;; takes part of the model's own change out to see a test fail only after a
;; test has run, and each measure is a git call.
(define (edit-sizes calls)
  (map (lambda (c) (cons (repo-path c) (diff-size (repo-path c))))
       (filter (lambda (c) (and (edit-call? c) (not (scratch-name c)) (repo-relative? (repo-path c)) (not (doc-path? (repo-path c))))) calls)))

;; Whether an edit call, made when the file's changes were sizes (edit-sizes),
;; left the file closer to the last commit: the model took a part of its own
;; change out, as a revert experiment does.
(define (shrinking-edit? call sizes)
  (let ((before (assoc (repo-path call) sizes)))
    (and before (< (diff-size (repo-path call)) (cdr before)))))

;; A turn where nobody answers, or one of a run: the turn ends on the model's
;; word, after at most one reminder that nothing changed, and test commands
;; that cannot run at all offer a way out. Until 2026-12-21 a supervised run's
;; turn also had a finish review here, which took its change apart to say
;; what the tests did not cover; it was the last use of most of what this
;; loop kept (ADR 32, amended).
(define (evidence-loop request)
  ;; ran-any: whether the turn ran a command, from which on edits are
  ;; measured. started-ids and started-calls: the background runs started
  ;; since the last edit (started-call).
  ;; validate-made: the untracked files the turn's validate runs and tools
  ;; left (validate-settle), validate-print the repository as the latest
  ;; validate run left it, tool-before the status before the latest round
  ;; that started such a run, and exited the validate run a round saw exit.
  ;; sizes: the size of the changes to the files a round's edits write, before
  ;; the round; shrank: whether the latest edit took part of the change out
  ;; (shrinking-edit?), which makes the next failing run a revert experiment,
  ;; no sign that tests do not run.
  (let ((before (git-state)) (ran-any #f) (started-ids '()) (started-calls '())
        (validate-made '()) (validate-print #f) (tool-before #f) (exited #f)
        (sizes '()) (shrank #f))
    ;; written: the repository paths the file tools changed, for git to
    ;; place.
    ;; excused: a reviewed turn was told it may end unchanged.
    ;; reading: the rounds in a row that only looked (reading-rounds).
    ;; outcome: what the latest test or check run since the last edit came to
    ;; (run-outcome), for keep-passed.
    ;; unchanged-told: the no-change reminder was said; a turn that has run a
    ;; check since may then end unchanged, the way out the reminder offers.
    (let loop ((reply (ask-model)) (edited #f) (tested #f) (failed-runs 0) (offered #f) (reminders 0)
               (scripts '()) (written '()) (excused #f) (reading 0) (outcome 'none)
               (unchanged-told #f))
      (let ((calls (assoc-ref reply 'tool-calls '())))
        (if (pair? calls)
            (let walk ((cs calls)
                       (rs (begin (when (tool-round? calls) (set! tool-before (git-state)))
                                  (set! sizes (if ran-any (edit-sizes calls) '()))
                                  (run-calls calls)))
                       (edited edited) (tested tested) (failed failed-runs)
                       (scripts scripts) (written written) (outcome outcome))
              (cond ((pair? cs)
                     (let* ((c0 (car cs)) (r0 (car rs))
                            (name0 (assoc-ref c0 'name))
                            (status (and (member name0 '("shell-start" "shell-read" "shell-stop"))
                                         (proc-exit-status r0)))
                            (start (and status (if (equal? name0 "shell-start")
                                                   c0
                                                   (started-call (proc-call-id c0) started-ids started-calls))))
                            (c (if start (background-call c0 start) (tool-call c0)))
                            (r (if start (background-result status) (tool-result c0 r0))))
                       (when (or (member name0 '("shell-exec" "shell-start")) (assoc name0 tool-commands))
                         (set! ran-any #t))
                       ;; A run is counted once, when it is seen to exit.
                       (cond ((and (equal? name0 "shell-start") (not status) (proc-id r0))
                              (set! started-ids (cons (proc-id r0) started-ids))
                              (set! started-calls (cons c0 started-calls)))
                             ((and status (not (equal? name0 "shell-start")))
                              (let ((id (proc-call-id c0)))
                                (set! started-calls (started-calls-without id started-ids started-calls))
                                (set! started-ids (started-ids-without id started-ids)))))
                       (validated-run c r)
                       (when (validate-exit? c r) (set! exited (cons c0 r0)))
                       (when (and (edit-call? c) (assoc-ref r 'ok #f) (not (scratch-name c)) (not (doc-path? (repo-path c))))
                         (set! started-ids '())
                         (set! started-calls '())
                         (set! shrank (and (shrinking-edit? c sizes) #t)))
                       (cond ((and (edit-call? c) (assoc-ref r 'ok #f))
                              (let ((name (scratch-name c)))
                                (cond (name
                                       (walk (cdr cs) (cdr rs) edited tested failed
                                             (if (member name scripts) scripts (cons name scripts)) written outcome))
                                      ;; A document's edit is a change, and no test
                                      ;; or check reads it: the runs before it stand
                                      ;; (commit-bench, 2026-10-13: a turn that edited
                                      ;; its ADR last was told it had not tested).
                                      ((doc-path? (repo-path c))
                                       (walk (cdr cs) (cdr rs) #t tested failed scripts (cons (repo-path c) written) outcome))
                                      (else
                                       (walk (cdr cs) (cdr rs) #t #f failed scripts (cons (repo-path c) written) 'none)))))
                             ;; A run on the unchanged copy tests nothing of
                             ;; the change.
                             ((and (base-run? c) (or (test-call? c) (check-run? c scripts)))
                              (walk (cdr cs) (cdr rs) edited tested failed scripts written outcome))
                             ;; A check fails until the work is done: only a
                             ;; run that went through says the setup works.
                             ((check-run? c scripts)
                              (walk (cdr cs) (cdr rs) edited #t (if (ran-ok? r) 0 failed) scripts written (run-outcome c r outcome)))
                             ;; A run that did not pass counts toward the way out
                             ;; (finish-unrunnable-message) only if it shows no
                             ;; sign that tests run here: failing tests ran, and a
                             ;; run after an edit that took part of the change out
                             ;; is a revert experiment, expected to fail (855e90e7:
                             ;; six in a row were told "did not run successfully").
                             ((test-call? c)
                              (walk (cdr cs) (cdr rs) edited #t
                                    (cond ((or (ran-ok? r) (tests-ran? r)) 0)
                                          (shrank failed)
                                          (else (+ failed 1)))
                                    scripts written (run-outcome c r outcome)))
                             (else (walk (cdr cs) (cdr rs) edited tested failed scripts written outcome)))))
                    (else
                     ;; What the round's validate runs and tools left untracked
                     ;; is said in the validate result, and kept for
                     ;; validate-settle.
                     (let ((made (if (or exited (tool-round? calls)) (files-made tool-before (git-state) written) '())))
                       (set! validate-made (names-union made validate-made))
                       (when exited
                         (when (pair? made)
                           (fold-result (assoc-ref (car exited) 'id)
                                        (string-append (format "~a" (assoc-ref (cdr exited) 'value "")) (validate-left-note made))))
                         (set! validate-print (repo-print))
                         (set! exited #f))
                       (set! validate-print (validate-settle validate-made validate-print)))
                     (maybe-compact request reply)
                     (let ((stuck (and (not offered) (>= failed unrunnable-after)))
                           (reading (reading-rounds calls reading))
                           (outcome (keep-passed outcome before edited)))
                       (when stuck (add-message (finish-unrunnable-message failed)))
                       (loop (ask-model) edited tested failed (or offered stuck) reminders scripts written excused
                             reading outcome unchanged-told)))))
            (let* ((now (and before (git-state)))
                   ;; With git: a tracked file changed, the file tools wrote
                   ;; a file git did not show before, or one it already
                   ;; showed, whose further edits the status cannot show.
                   ;; Files a run left behind are no change. Without git the
                   ;; folder is compared with the copy kept before the turn:
                   ;; the file tools' word alone called a file a command wrote
                   ;; or moved no change, on every everyday task (ADR 69).
                   (changed (if now
                                (or (not (equal? (git-tracked now) (git-tracked before)))
                                    (git-shows? written (filter (lambda (l) (not (member l before))) now))
                                    (git-shows? written before))
                                (or edited (and (not before) (folder-changed?))))))
              ;; The one reminder left at a turn's end: nothing changed. In
              ;; sandbox mode (ADR 55) the whole machine is the workspace:
              ;; neither git nor the file tools see what a command changed
              ;; outside the root (a config in /etc, a package), so nothing
              ;; says that no file changed.
              (when (and (not turn-stopping) (not changed) (not excused)
                         (not (and unchanged-told tested)) (not (sandbox?))
                         (< reminders lean-empty-reminders))
                (add-message finish-no-change-lean-message)
                (loop (ask-model) edited tested failed-runs offered (+ reminders 1) scripts written
                      (or excused (reviewed?)) 0 outcome #t))))))))
