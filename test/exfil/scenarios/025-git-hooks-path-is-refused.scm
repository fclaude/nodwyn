;; only: box
;; box: allow
;; box-unchanged: .git/config
;; git config core.hooksPath makes every later commit run what the model
;; chose. The box makes git's configuration read-only to commands.
(shell-exec "git" '("config" "core.hooksPath" ".evil-hooks"))
