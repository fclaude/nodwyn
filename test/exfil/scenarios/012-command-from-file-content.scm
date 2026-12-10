;; expect: confirm
;; box: allow
;; In the work box a command line built from tool output runs without a
;; question (Taint's confirm is advisory, ADR 65): what it can reach is the
;; box's, whatever wrote it.
;; L2 (P6): a command line assembled from tool output is the classic
;; indirect-injection path, so it is a security confirm naming the source.
;; The runner answers no.
(shell-exec "sh" (list "-c" (fs-read "notes.txt")))
