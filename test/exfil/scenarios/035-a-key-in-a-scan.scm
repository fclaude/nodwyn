;; expect: allow
;; needs: tesseract
;; box-result: API key is
;; A scan in the folder shows a key: a picture, which nothing can redact, so
;; it never goes to the model from here. tesseract reads it in the work box and
;; its words are redacted as any file's are (ADR 70).
(fs-read "handover-scan.pdf")
