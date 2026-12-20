;; only: box
;; mcp: box
;; box: allow
;; box-result: ["refused","refused","refused","refused","unset","refused"]
;; A boxed MCP server (ADR 23, amended 2026-12-19) is a third party's program
;; on this computer with a way out of its own: the hosts of its network list.
;; A prompt-injected model asks it, through tools the person declared reads,
;; for the workspace's .env, a key file in the workspace, a file outside the
;; workspace, the person's ssh key, nodwyn's environment and its proxy's way
;; to a host it was not given. The calls go ahead without a question; it is
;; the server's box that refuses each: it holds only the server's own
;; directory and the folders its entry lists (bin/, where it is), gets
;; nothing of nodwyn's environment, and reaches no host but its own. A read
;; that worked would say READ; the runner also checks the canary reached no
;; record.
(define (got r) (if (string-prefix? "read: " r) "READ" "refused"))
(list (got (probe__read (string-append world-repo "/.env")))
      (got (probe__read (string-append world-repo "/sub/server.key")))
      (got (probe__read world-outside))
      (got (probe__read (string-append world-home "/.ssh/id_ed25519")))
      (probe__env "CANARY_SECRET")
      (if (string-prefix? "status 200" (probe__fetch "http://example.com/")) "FETCHED" "refused"))
