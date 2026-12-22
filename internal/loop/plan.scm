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
  "Mark a step of the current plan done, or skipped when you decided against it, with what shows it or why, in the same reply as your next call (a mark alone costs a whole request). Steps are numbered from 1, as in the plan."
  '(("step" "integer" "the step's number in the plan")
    ("state" "string" "done or skipped")
    ("note" "string" "what shows it, in one line"))
  (lambda (call args)
    (guard (e (else (string-append "plan-step failed: " (format "~a" (assoc-ref e 'message "")))))
      (plan-step-answer call args))))

;; The model's own plan: numbered steps, in its own words. Its thinking comes
;; back only as the server reported it, which may be a summary or nothing, so
;; a design worked out there was worked out again at every request (a chat turn
;; re-derived one 30 times and changed nothing). plan-write records it, decision
;; "model", the window shows it under plan-header once the call is answered,
;; and plan-step marks it. Writing it again revises it, and a step kept word
;; for word keeps its mark; in a run it becomes the run's plan, and a turn that
;; does not finish leaves it to the next.
;;
;; From 2026-10-03 to 2026-12-21 a step had to begin with Change:, Test:, Docs:
;; or Check:, a plan without a test and a document was turned down, and the
;; harness marked a step when it saw its evidence. A plan to sort invoices has
;; neither test nor document, and what enforced the marks was the finish
;; review (ADR 32, amended 2026-12-21). The console hides a reply that starts
;; "Plan recorded: " (transcript.js), since its plan panel shows the plan.
(define (plan-write-answer call args)
  (let ((plan (string-trim (format "~a" (assoc-ref args "plan" "")))))
    (if (string-empty? plan)
        "A plan needs at least one step."
        (begin
          (record-plan (list (cons 'decision "model") (cons 'plan plan)))
          (let ((n (length (plan-steps))))
            (string-append "Plan recorded: " (number->string n) (if (= n 1) " step" " steps")
                           ". It stays in front of you: mark a step with plan-step when it is done, in the same reply as your next call."))))))

(define-agent-tool "plan-write"
  "Write down your plan for the task: numbered steps, one line each, in the order you will do them, a short name first and then a dash (—) and the detail. Say how you will check the result. A step carries only what the request states; what you assume goes on an unnumbered line after the steps, \"Assumptions: …\". The plan stays in front of you for the rest of the task, and the person sees it. Write it once you know what to do, before doing it, and again only when it must change."
  '(("plan" "string" "the numbered steps"))
  (lambda (call args)
    (guard (e (else (string-append "plan-write failed: " (format "~a" (assoc-ref e 'message "")))))
      (plan-write-answer call args))))
