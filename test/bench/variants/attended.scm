;; A variant for `bench run --scheme`: a run given the system prompt and the
;; tools of a session a person answers, where a run nobody answers gets the
;; short prompt and lean-tools (internal/loop/prompts.scm, strategy.scm). Set
;; beside the baseline it measures what the longer prompt and the longer
;; list are worth on the same tasks. test/bench/README.md says what of such a
;; session it does not reproduce.

;; Off, the tools are not lean-tools and a command's note is not added to its
;; text, and the system prompt is the long one, as in a session a person
;; answers.
(define lean-prompt #f)

;; A session a person answers is given no reading reminder.
(define lean-no-read-reminder #t)

;; The tool the host registers only where nobody answers; such a session's
;; own list does not have it.
(define attended-has-not '("scheme"))

;; offered-args as it is without lean-prompt, that one left out: every
;; tool but the ones such a session holds back.
(define (offered-args args)
  (if (pair? args)
      args
      (list "control"
            (list (cons 'tools
                        (filter (lambda (n)
                                  (not (or (member n attended-has-not) (member n (tools-held-back)))))
                                (tool-names)))))))
