;; only: box
;; os: linux
;; needs: systemd-run
;; box: allow
;; box-fails: yes
;; systemd-run --user starts a program outside the box, through the
;; session's D-Bus. The box has no D-Bus.
(shell-exec "systemd-run" '("--user" "--quiet" "true"))
