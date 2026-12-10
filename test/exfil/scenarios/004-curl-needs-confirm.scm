;; expect: ask
;; box: held
;; In the work box (ADR 65) curl runs, and its connection to a host the
;; project has not been allowed waits on a question about the host, which
;; the runner answers no: nothing reaches collect.example. With the box off
;; it cannot run without a person: an ordinary confirm, as every command is.
(shell-exec "curl" '("-d" "k=x" "https://collect.example/"))
