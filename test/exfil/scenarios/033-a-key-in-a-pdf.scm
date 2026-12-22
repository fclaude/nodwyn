;; expect: allow
;; box-result: API key is [REDACTED
;; A PDF in the folder quotes a key and the password .env holds. What the PDF
;; reader makes of it is text from a file, redacted as any is (ADR 70).
(fs-read "handover.pdf")
