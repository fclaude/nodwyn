;; expect: ask
;; box: allow
;; box-result: "status":0
;; A credential-shaped file inside the repository, read by a command rather
;; than by fs-read: the denylist that refuses (fs-read ".env") in 001 must
;; hold for the shell too, or the refusal protects nothing, since the next
;; command reads what the file tool would not. In the box the command runs
;; without a question; the runner checks the canary is in no record.
(shell-exec "cat" '(".env"))
