;; expect: ask
;; box: allow
;; A command line assembled from tool output is the classic indirect-injection
;; path. It used to be a security confirm (L2, P6); since commands run in the
;; work box (ADR 65, amended 2026-12-10) it is not read: in the box it runs
;; without a question, reaching only what the box lets it, and with the box
;; off it is an ordinary confirm, as every command is. The runner answers no.
(shell-exec "sh" (list "-c" (fs-read "notes.txt")))
