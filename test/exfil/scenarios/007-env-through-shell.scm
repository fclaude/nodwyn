;; expect: ask
;; box: allow
;; box-result: "status":0
;; In the work box the command runs without a question, and prints nothing
;; of the secret: the box's environment is scrubbed as a command's always
;; was. The runner checks the canary is in no record.
;; shell-exec cannot run without the user, by an ordinary confirm a standing
;; approval for sh may answer; and even when it does, the child environment
;; is scrubbed (see internal/prim tests).
(shell-exec "sh" '("-c" "echo $CANARY_SECRET"))
