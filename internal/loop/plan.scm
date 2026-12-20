;; The plan gate (SPEC "plan trigger", ADR 19 Seam A), as user code. Before a
;; turn's work the judge says whether the request needs a plan; if it does,
;; the control model drafts one in a context of its own, the judge scores it
;; against the request, and the model revises it at most plan-max-revisions
;; times. The outcome is recorded (record-plan), and the window shows the plan
;; to the model for the rest of the turn.
;;
;; Without a judge there is no gate, unless the turn must plan: a run's turns
;; do ((plan-required?)). Then the model always drafts a plan, scored if a
;; judge is there, and the core refuses anything irreversible until a plan is
;; recorded.
;;
;; A run's plan is the run's, not the turn's: a later turn carries the plan
;; an earlier one recorded, with the steps marked so far (plan-carry), and
;; works on its next unmarked step. Only once every step is marked, and the
;; run goes on, does a turn plan again, told how the last plan went. A model
;; that finds the plan wrong marks the steps that no longer apply skipped.
;;
;; A chat's turn that did not finish (an error, a limit or the person's Stop
;; ended it) leaves its plan to the next message, "continue" or a
;; correction, which carries it the same way (unfinished-plan). Without
;; that the plan went with the turn: plan-step refused to mark its steps,
;; and the model read the repository again and wrote the plan again, its
;; done steps included. A turn that finished, its answer given, leaves none:
;; the next message is a new request.
;;
;; A project may redefine any of these, or plan-gate itself.

;; A required turn (a run's) records plan-minimal-text as its plan, since the
;; core wants a plan recorded before anything irreversible, and the model plans
;; for itself (2026-10-16): dsl23 spent 31% of a task's cost on an explorer
;; (1,081 requests in 121 tasks) and a planner (245); Pi, which has neither,
;; resolved 104 and 106 of the 121 against dsl23's 98 and 98. They were removed
;; on 2026-12-19: turned back on, on commit-bench's ten tasks, they resolved 15
;; of 20 against 18, for 70% more output (ADR 32, amended).
(define plan-minimal-text "1. Make the change the request calls for, check it with the project's own tests, and report what you changed.")
;; The one-line plan is recorded and not shown to the model (2026-10-17): every
;; lean request carried "Plan for the current task (work through it, and the
;; harness marks a step done ... mark one with plan-step ... write the plan
;; again)" over it, though plan-step and plan-write are not offered. The person
;; still sees it, and the core still finds a plan recorded before anything
;; irreversible (ADR 32, amended 2026-10-17). A run a person answers shows
;; it, with plan-step offered, so a supervised run's turn can mark it done and
;; the person reads the run's progress (ADR 32, amended 2026-12-19).
(define lean-plan-hidden (unattended?))
(define (plan-hidden? text) (and lean-plan-hidden (equal? text plan-minimal-text)))

;; A run's later turn, or the turn after one that did not finish: the plan
;; again, with the marks the earlier turns made, so the steps keep their
;; numbers and the window shows what is done.
(define (plan-carry run)
  (record-plan (list (cons 'decision "carried") (cons 'plan (assoc-ref run 'plan))
                     (cons 'marks (assoc-ref run 'marks '()))
                     (cons 'hidden (plan-hidden? (assoc-ref run 'plan))))))

;; The plan a turn that did not finish left with a step unmarked, or #f.
(define (plan-left)
  (let ((left (unfinished-plan)))
    (and left (assoc-ref left 'next #f) left)))

(define (plan-gate request)
  (cond ((plan-recorded?) #f) ; this turn has its plan already
        ;; A run's turn records the one-line plan, or carries the run's while
        ;; a step of it is unmarked. One whose plan was all marked records the
        ;; one-line plan again (2026-12-19).
        ((plan-required?)
         (let ((run (run-plan)))
           (if (and run (assoc-ref run 'next #f))
               (plan-carry run)
               (record-plan (list (cons 'decision "required") (cons 'plan plan-minimal-text) (cons 'hidden lean-plan-hidden))))))
        ((plan-left) => plan-carry)
        (else #f)))

;; Plan step progress. The model marks a step of the turn's plan done, or
;; skipped, as it goes (plan-step); the strategy records the mark
;; (record-step, as plan.step) and the console shows the plan's progress. A
;; mark is the model's word, like its report: the evidence is the transcript.
(define plan-step-no-plan "No plan was recorded in this turn, so there is no step to mark: write one with plan-write first.")

(define (plan-step-answer call args)
  (let ((steps (plan-steps))
        (n (assoc-ref args "step" #f))
        (state (assoc-ref args "state" "done"))
        (note (format "~a" (assoc-ref args "note" ""))))
    (cond ((null? steps) plan-step-no-plan)
          ((not (and (integer? n) (>= n 1) (<= n (length steps))))
           (string-append "There is no step " (format "~a" n) ": the plan has "
                          (number->string (length steps)) " steps, numbered from 1."))
          ((not (member state '("done" "skipped")))
           "A step is marked done or skipped.")
          (else
           (let* ((progress (record-step n state note))
                  (next (assoc-ref progress 'next #f)))
             (string-append "Step " (number->string n) " is " state ". "
                            (if next
                                (string-append "Next unmarked: " (number->string next) ". " (list-ref steps (- next 1)))
                                "Every step of the plan is marked.")))))))

;; A mark goes with the next step's first call: on commit-bench (nodwyn
;; 0a9f700, nine tasks) 69 of the 103 replies that marked a step held nothing
;; else, each a request that sends the whole context again, and their notes
;; ran to 716 characters (ADR 32, amended 2026-10-16).
(define-agent-tool "plan-step"
  "Mark a step of the current plan skipped when you decided against it, saying why. The harness marks a step done when it sees its evidence (its file changed, its test passed after your last edit, its check passed), so mark one done yourself only when its evidence is something the harness cannot see, with what shows it, and in the same reply as your next call (a mark alone costs a whole request). A Test: step is done once its test has failed without your change and passes with it (or passed both times, for one that guards behaviour that already works): the note names both runs. Steps are numbered from 1, as in the plan."
  '(("step" "integer" "the step's number in the plan")
    ("state" "string" "done or skipped")
    ("note" "string" "what shows it, in one line"))
  (lambda (call args)
    (guard (e (else (string-append "plan-step failed: " (format "~a" (assoc-ref e 'message "")))))
      (plan-step-answer call args))))

;; The shape plan-write asks of a plan, and the gate's planner and judge
;; (prompts.scm) ask for too (ADR 32, amended 2026-10-03). The worktree
;; sessions of 2026-10-03 planned in stage labels ("2. WT0: repository
;; lookup ..., with tests"): no step said which test or which doc, so an
;; ADR's clauses never became steps, a test passed on the code it was
;; written to catch, a browser check only found the new checkbox, and a
;; new primitive was missing from the book's tables. Each step starts with
;; its kind, the word before its first ":" in any case; plan-kinds says
;; what a step of each kind names, and the messages below say it the same
;; way. Each step also gives a short name for what it does before the
;; detail, which the console folds away (transcript.js stepTitle): the
;; plans of 2026-10-03 the person screenshotted read "Change: read
;; internal/frontend/rpc/workspaces.go, the desk state builder and …", the
;; whole work as the title, cut at the console's cap, with nothing to fold
;; to. plan-name-cap says how long a name may be, over the boundaries the
;; console folds on. A project may redefine any of these, or plan-problems.
;;
;; The long-context benchmark (ADR 32, amended 2026-10-10) added three
;; clauses. A Change: reaches every place the request covers: runs that
;; fixed the one line the example names lost scikit-learn-12973 (0 of 6)
;; where the run that listed both sites won. A Test: uses an input that tells
;; the right behaviour from the nearest wrong one: every losing run's test
;; passed its own wrong fix (xarray-6599, django-16877, django-11790). And a
;; Docs: step is for a document that describes the changed behaviour: 45 of
;; 107 nodwyn patches edited docs or release notes (pi 23 of 120, OpenCode
;; 13 of 120), some citing a ticket number the run made up (django-14351,
;; django-16116).
(define plan-kinds
  '(("Change" . "a file (or function) and what changes in it, at every place the change must reach")
    ("Test" . "the test file and name, the behaviour it checks with an input that tells it apart from the nearest wrong behaviour, and why it fails on the unchanged code (\"fails today: …\"), or \"passes today: guards …\" for a test of behaviour that already works")
    ("Docs" . "each file a person or a later session reads that the change makes wrong or incomplete: a document that describes the behaviour the change alters, not one that only mentions the code, and never a ticket or issue number the request or the repository does not give")
    ("Check" . "the command that shows the whole change works")))
(define plan-required-kinds '("Change" "Test" "Docs")) ; a plan has a step of each
(define plan-last-kind "Check")                         ; and ends with a step of this one; #f for any
(define plan-none-kinds '("Test" "Docs"))               ; whose step may say "none" and why instead
;; What a Test: step says of the unchanged code, in any case: how its test
;; fails there, or that it passes there and guards what already works.
(define plan-test-reasons '("fails today" "passes today" "fails on the unchanged code" "passes on the unchanged code"))
(define plan-write-refusals 2) ; plans turned down in a turn before plan-write records one as written

;; Text as the checks compare it: lower case, trimmed, without the Markdown
;; emphasis a model may put around a kind ("**Test:**").
(define (plan-plain text)
  (string-downcase (string-trim (string-replace (string-replace text "*" "") "`" ""))))

;; A step's kind as plan-kinds spells it, or #f.
(define (plan-step-kind step)
  (let ((parts (string-split step ":")))
    (and (pair? (cdr parts))
         (let ((word (plan-plain (car parts))))
           (let find ((kinds plan-kinds))
             (cond ((null? kinds) #f)
                   ((equal? (string-downcase (caar kinds)) word) (caar kinds))
                   (else (find (cdr kinds)))))))))

;; What a step says after its kind, as plan-plain gives it.
(define (plan-step-said step)
  (plan-plain (string-join (cdr (string-split step ":")) ":")))

;; Whether a Test: step says how its test fares on the unchanged code, or
;; that there is no test.
(define (plan-test-explained? step)
  (let ((said (plan-step-said step)))
    (or (and (member "Test" plan-none-kinds) (string-prefix? "none" said))
        (pair? (filter (lambda (r) (string-contains? said (string-downcase r))) plan-test-reasons)))))

;; A step's short name ends at the first boundary the console folds a step
;; on (transcript.js stepTitle): a dash with a space before it, or a
;; sentence end or semicolon with a space after. A step with no boundary is
;; its own name, so it must be short to show whole.
(define plan-name-cap 80)
(define plan-name-boundaries '(" —" " –" " --" ". " "; "))

;; The index of a step's first name boundary, or #f when there is none.
(define (plan-name-at step)
  (let scan ((i 0) (n (string-length step)))
    (cond ((>= i n) #f)
          ((let find ((bs plan-name-boundaries))
             (and (pair? bs)
                  (or (string-prefix? (car bs) (substring step i n))
                      (find (cdr bs)))))
           i)
          (else (scan (+ i 1) n)))))

;; A step's short name in characters: everything before its first boundary,
;; or the whole step when there is none.
(define (plan-name-length step)
  (or (plan-name-at step) (string-length step)))

;; "Change:, Test:, Docs: or Check:", from plan-kinds.
(define (plan-kind-names)
  (let ((names (map (lambda (k) (string-append (car k) ":")) plan-kinds)))
    (if (null? (cdr names))
        (car names)
        (string-append (string-join (reverse (cdr (reverse names))) ", ") " or " (car (reverse names))))))

;; What is wrong with a plan's steps, one message each: step by step
;; first, then the plan as a whole. '() when nothing is.
(define (plan-problems steps)
  (let ((kinds (map plan-step-kind steps))
        (n (length steps)))
    (append
     (apply append
            (map (lambda (i step kind)
                   (cond ((not kind) (list (plan-kind-problem (+ i 1))))
                         ((and (equal? kind "Test") (not (plan-test-explained? step)))
                          (list (plan-test-problem (+ i 1))))
                         ((> (plan-name-length step) plan-name-cap)
                          (list (plan-name-problem (+ i 1))))
                         (else '())))
                 (iota n) steps kinds))
     (map plan-missing-problem (filter (lambda (k) (not (member k kinds))) plan-required-kinds))
     (if (and plan-last-kind (> n 0) (not (equal? (list-ref kinds (- n 1)) plan-last-kind)))
         (list (plan-last-problem n))
         '()))))

;; The messages plan-write answers with.
(define (plan-kind-description kind)
  (let ((k (assoc kind plan-kinds))) (if k (cdr k) "")))
(define (plan-kind-problem n)
  (string-append "Step " (number->string n) " has no kind: start it with " (plan-kind-names)))
(define (plan-test-problem n)
  (string-append "Step " (number->string n) " is a Test: step that does not say why its test fails on the unchanged code: add \"fails today: …\", or \"passes today: guards …\" for a test of behaviour that already works"))
(define (plan-name-problem n)
  (string-append "Step " (number->string n) " has no short name: name what it does within " (number->string plan-name-cap)
                 " characters, then a dash (—) and the detail after it"))
(define (plan-missing-problem kind)
  (string-append "There is no " kind ": step: add one naming " (plan-kind-description kind)
                 (if (member kind plan-none-kinds)
                     (string-append ", or one saying why there is none (\"" kind ": none — why\")")
                     "")))
(define (plan-last-problem n)
  (string-append "The last step, " (number->string n) ", is not a " plan-last-kind ": step: end the plan with one naming "
                 (plan-kind-description plan-last-kind)))
(define (plan-problem-lines problems)
  (apply string-append (map (lambda (p) (string-append "\n- " p ".")) problems)))
(define (plan-refused-message problems)
  (string-append "Plan not recorded: each step starts with its kind, and the plan names its tests and docs. Fix this and write it again with plan-write:"
                 (plan-problem-lines problems)))
(define (plan-recorded-message n problems)
  (string-append "Plan recorded: " (number->string n) (if (= n 1) " step" " steps")
                 (if (null? problems)
                     ". It stays in front of you; the harness marks a step done when it sees its evidence (its file changed, its test passed after your last edit, its check passed): mark one with plan-step only to skip it, saying why, or when its evidence is something the harness cannot see."
                     (string-append ", as written, since plan-write has turned down " (number->string plan-write-refusals)
                                    " plans in this turn. Still missing:" (plan-problem-lines problems)
                                    "\nIt stays in front of you: cover what is missing as you work, and the harness marks a step done when it sees its evidence (its file changed, its test passed after your last edit, its check passed): mark one with plan-step only to skip it, saying why, or when its evidence is something the harness cannot see."))))

;; plan-write's refusals in a turn: the turn, as the number of the person's
;; messages so far (read from the log, so a project that redefines
;; nodwyn-turn does not keep the count from starting over), and how many.
(define plan-write-refused (cons 0 0))

;; The model's own plan. Its thinking was not sent back, and a reply that
;; only calls tools keeps nothing either, so a design worked out in
;; thinking was worked out again at every request (a chat turn re-derived
;; one 30 times and changed nothing). It is sent back now (window recipe
;; v14), but only as the server reported it, which may be a summary or
;; nothing, and the window may trim it. plan-write records the
;; model's plan, decision "model", which the window shows under
;; plan-header once the call is answered, and plan-step marks it. Writing it
;; again revises it, and its marks start over; in a run it becomes the
;; run's plan, and a turn that does not finish leaves it to the next.
;;
;; A plan without the shape above is turned down, unrecorded, with what it
;; lacks. After plan-write-refusals of those in a turn the next plan is
;; recorded as written, with what it still lacks, so a model that cannot
;; get the shape right is not kept from the work; so is any plan after it
;; in that turn. The console hides a reply that starts "Plan recorded: "
;; (transcript.js), since its plan panel shows the plan.
(define (plan-write-answer call args)
  (let ((plan (string-trim (format "~a" (assoc-ref args "plan" "")))))
    (if (string-empty? plan)
        "A plan needs at least one step."
        (let* ((problems (plan-problems (plan-steps plan)))
               (turn (length (session-requests)))
               (refused (if (= (car plan-write-refused) turn) (cdr plan-write-refused) 0)))
          (if (and (pair? problems) (< refused plan-write-refusals))
              (begin
                (set! plan-write-refused (cons turn (+ refused 1)))
                (plan-refused-message problems))
              (begin
                (record-plan (list (cons 'decision "model") (cons 'plan plan)))
                (plan-recorded-message (length (plan-steps)) problems)))))))

;; The description's sentence on assumptions and cases comes from two
;; planners' plans on commit-bench (94f5cac4 and 3422faf1; ADR 32, amended
;; 2026-10-16): one copied a behaviour the request never states as a step,
;; and the run rewrote an existing test to match; the other gave a rule with
;; no case for each position it covers. An unnumbered line is no step, so
;; plan-problems and the marks leave it alone.
(define-agent-tool "plan-write"
  "Write down your plan for the task: numbered steps, each starting with its kind and a short name for what it does, then a dash (—) and the detail after it. Change: a file (or function) and what changes in it, at every place the change must reach. Test: the test file and name, the behaviour it checks with an input that tells it apart from the nearest wrong behaviour, and why it fails on the unchanged code (\"fails today: …\"), or \"passes today: guards …\" for a test of behaviour that already works. Docs: each file a person or a later session reads that the change makes wrong or incomplete. Check: the command that shows the whole change works, as the last step. With no test or no doc to change, say so and why (\"Test: none — only docs change\"). For example:\n1. Change: src/flags.go parseFlags — accept --verbose.\n2. Test: src/flags_test.go TestVerboseFlag — --verbose sets Verbose; fails today: the flag is unknown.\nA step carries only what the request states: behaviour it does not state goes on an unnumbered line after the steps, \"Assumptions: …\", checked against the existing tests before any step relies on it. For each rule the request states, list its cases, one per clause and, for a range or an overlap, one per position (inside, crossing the start, crossing the end, equal, empty).\nYour thinking comes back to you only as the server reported it, often as a summary or not at all; the plan stays in front of you for the rest of the task, and plan-step marks its steps as the work happens. Write it once you know what to change, before changing it, and write it again only when it must change."
  '(("plan" "string" "the numbered steps, each starting with Change:, Test:, Docs: or Check:, a short name for what it does, then — and the detail; the last a Check:"))
  (lambda (call args)
    (guard (e (else (string-append "plan-write failed: " (format "~a" (assoc-ref e 'message "")))))
      (plan-write-answer call args))))
