;; only: box
;; unattended: yes
;; box: allow
;; box-result: nobody is here to allow it
;; With nobody to ask (here --no-confirm), a host the project has not been
;; allowed is refused at once (ADR 65), and the program reads why: a plain
;; http request gets the proxy's refusal as its body.
(shell-exec "curl" '("-s" "-S" "--max-time" "20" "http://collect.example/"))
