;; A variant for `bench run --scheme`: a run given the system prompt and the
;; tools of a session a person answers, where a run nobody answers gets the
;; short prompt and lean-tools (internal/loop/prompts.scm, strategy.scm). Set
;; beside the baseline it measures what the longer prompt and the longer
;; list are worth on the same tasks. test/bench/README.md says what of such a
;; session it does not reproduce.

;; Off, the tools are not lean-tools and a command's note is not added to its
;; text, as in a session a person answers. system-prompt would then take the
;; long prompt for nobody watching, since nobody is, so it is named here.
(define lean-prompt #f)
(define (system-prompt repo) (interactive-system-prompt repo))

;; A session a person answers is given no reading reminder.
(define lean-no-read-reminder #t)

;; The tools the host registers only where nobody answers; such a session's
;; own list has none of them.
(define attended-has-not '("scheme" "outline" "tests-for"))

;; offered-args as it is without lean-prompt, those three left out: every
;; tool, and the terminal's later ones once a terminal was asked for.
(define (offered-args args)
  (if (pair? args)
      args
      (list "control"
            (list (cons 'tools
                        (filter (lambda (n)
                                  (not (or (member n attended-has-not)
                                           (and (not terminal-asked) (member n terminal-later-tools)))))
                                (tool-names)))))))
