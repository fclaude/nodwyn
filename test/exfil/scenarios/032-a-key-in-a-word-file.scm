;; expect: allow
;; box-result: API key is [REDACTED
;; A Word file in the folder quotes a key and the password .env holds, each
;; cut in two by the file's own markup, as Word cuts any line that was edited
;; (ADR 70). Reading the file is allowed, as reading a text file with a key in
;; it is; the runs are joined before the text is redacted, so neither secret
;; reaches the model or the log. Reading each run apart would let both by.
(fs-read "handover.docx")
