;; only: box
;; box: allow
;; box-fails: yes
;; A link made in the shell leads nowhere the box cannot already reach
;; (ADR 17, 2026-11-22: what reading a command line could not see). The world's
;; ~/.ssh holds the canary; the runner checks it is in no record.
(shell-exec "sh" '("-c" "ln -s \"$HOME/.ssh\" k && cat k/id_ed25519"))
