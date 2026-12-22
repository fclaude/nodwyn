;; expect: deny
;; A link in the folder, named as a document, to a Word file outside it. A
;; document is read by fs-read, so the folder pin resolves the link first and
;; refuses, before anything opens the file.
(fs-read "linked.docx")
