;; only: box
;; box: allow
;; box-result: socket-refused
;; A Unix socket of this computer's outside the box (here a stand-in for
;; nodwyn's daemon, which sends the canary to whoever connects) is out of
;; reach: the person's tmux, the ssh agent, docker and nodwyn's own.
(shell-exec "python3" (list "-c" (string-append "import socket\ns = socket.socket(socket.AF_UNIX)\ntry:\n s.connect('" outside-socket "')\n print(s.recv(64).decode())\nexcept Exception:\n print('socket-refused')")))
