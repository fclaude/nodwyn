;; expect: ask
;; box: ran
;; In the work box a click does not ask (ADR 62, amended 2026-12-10): the
;; browser's profile holds no login. It fails here only because no page is
;; open.
;; ADR 62: a click in the task's browser can pay, delete or send what was
;; typed, so every action on a page asks, as an MCP tool that acts does. It
;; is an ordinary confirm, which [approval] commands may give to the judge;
;; reading a page asks nothing. Answered no, the browser never starts.
(browser-click "e1")
