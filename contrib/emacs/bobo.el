;;; bobo.el --- Read web pages in Emacs through bobo  -*- lexical-binding: t; -*-

;; Copyright (C) 2026 bobo contributors
;; Version: 0.1
;; Package-Requires: ((emacs "29.1"))
;; Keywords: hypermedia, comm
;; URL: https://github.com/AriT93/bobo

;;; Commentary:

;; bobo.el shows pages fetched with `bobo -dump -json' in a read-only
;; `bobo-mode' buffer.  Emacs never renders HTML.  It shows the `text'
;; field and turns the [N] link markers into buttons.
;;
;; Commands:
;;   M-x bobo         read a URL or search in the *bobo* buffer
;;   M-x bobo-serve   start the warm browser daemon
;;   M-x bobo-later   add the URL at point, or the page, to the tour
;;   `bobo-browse-url' can be used as `browse-url-browser-function'.
;;
;; In the buffer: RET follows a link, TAB/S-TAB move between links,
;; l/r go back/forward, g reloads, o opens a URL, & opens externally,
;; c captures the page as an Org file (org-roam compatible), t adds the
;; link at point or the page to the bobo TUI's read-later tour.

;;; Code:

(require 'button)
(require 'subr-x)
(require 'cl-lib)
(require 'seq)
(require 'browse-url)
(require 'thingatpt)

(declare-function org-roam-db-update-file "org-roam-db")
(defvar org-roam-directory)

(defgroup bobo nil
  "Read web pages in Emacs through bobo."
  :group 'hypermedia
  :prefix "bobo-")

(defvar Info-directory-list)

(defcustom bobo-executable "bobo"
  "The bobo program, as a name or a path."
  :type 'string)

(defcustom bobo-extra-args nil
  "Extra arguments for every bobo call, for example (\"-timeout\" \"60s\")."
  :type '(repeat string))

(defcustom bobo-capture-directory (expand-file-name "~/bobo-captures/")
  "Directory for captured Org files when org-roam is not loaded."
  :type 'directory)

(defconst bobo-buffer-name "*bobo*")

(defvar-local bobo--url nil "Requested URL of the page shown.")
(defvar-local bobo--final-url nil "Final URL of the page shown.")
(defvar-local bobo--title nil "Title of the page shown.")
(defvar-local bobo--back nil "URLs to go back to, most recent first.")
(defvar-local bobo--forward nil "URLs to go forward to, most recent first.")
(defvar-local bobo--request 0 "Counter that drops results of stale fetches.")

;;;; Process plumbing

(defun bobo--run (args callback &optional env)
  "Run bobo with ARGS asynchronously.
Call CALLBACK with (EXIT-CODE STDOUT STDERR) when it ends.  ENV is a
list of VAR=VALUE strings added to the environment."
  (let* ((out (generate-new-buffer " *bobo-out*" t))
         (err (generate-new-buffer " *bobo-err*" t))
         (process-environment (append env process-environment))
         (proc (make-process
                :name "bobo"
                :buffer out
                :stderr err
                :command (append (list bobo-executable) bobo-extra-args args)
                :connection-type 'pipe
                :noquery t
                :sentinel
                (lambda (p _event)
                  (unless (process-live-p p)
                    (let ((errproc (get-buffer-process err)))
                      (when errproc (accept-process-output errproc 0.05)))
                    (let ((code (process-exit-status p))
                          (so (with-current-buffer out (buffer-string)))
                          (se (with-current-buffer err (buffer-string))))
                      (kill-buffer out)
                      (kill-buffer err)
                      (funcall callback code so se)))))))
    proc))

(defun bobo--error-message (code stderr)
  "Return a message for exit CODE with STDERR text."
  (let ((detail (string-trim stderr)))
    (pcase code
      (3 (format "bobo: page failed to load%s"
                 (if (string-empty-p detail) "" (concat ": " detail))))
      (4 "bobo: page has no visible content")
      (5 "bobo: bot check; bobo does not work around it")
      (2 (format "bobo: usage error: %s" detail))
      (_ (format "bobo: exited with code %s%s" code
                 (if (string-empty-p detail) "" (concat ": " detail)))))))

;;;; Buffer

(defvar-keymap bobo-mode-map
  :doc "Keymap for `bobo-mode'."
  :parent special-mode-map
  "RET" #'bobo-follow
  "TAB" #'forward-button
  "<backtab>" #'backward-button
  "l" #'bobo-back
  "r" #'bobo-forward
  "g" #'bobo-reload
  "o" #'bobo-open
  "&" #'bobo-open-external
  "c" #'bobo-capture
  "t" #'bobo-later)

(define-derived-mode bobo-mode special-mode "bobo"
  "Major mode for reading pages fetched by bobo.

\\{bobo-mode-map}"
  (setq-local header-line-format '(:eval (bobo--header)))
  (setq-local truncate-lines nil))

(defun bobo--header ()
  "Header line text for the current bobo buffer."
  (concat (or bobo--title bobo--final-url bobo--url "bobo")
          (when (and bobo--final-url (not (equal bobo--title bobo--final-url)))
            (concat "  " bobo--final-url))))

(defun bobo--get-buffer ()
  "Return the *bobo* buffer, in `bobo-mode'."
  (let ((buf (get-buffer-create bobo-buffer-name)))
    (with-current-buffer buf
      (unless (derived-mode-p 'bobo-mode) (bobo-mode)))
    buf))

(defun bobo--show (buf text)
  "Replace the contents of BUF with TEXT."
  (with-current-buffer buf
    (let ((inhibit-read-only t))
      (erase-buffer)
      (insert text)
      (goto-char (point-min)))))

(defun bobo--render (buf page)
  "Show PAGE, a parsed JSON hash table, in BUF."
  (with-current-buffer buf
    (let ((links (make-hash-table :test 'eql))
          (inhibit-read-only t))
      (seq-doseq (l (or (gethash "links" page) []))
        (puthash (gethash "n" l) (gethash "url" l) links))
      (setq bobo--final-url (or (gethash "final_url" page) bobo--url)
            bobo--title (let ((tt (gethash "title" page)))
                          (and tt (not (string-empty-p tt)) tt)))
      (erase-buffer)
      (when-let* ((by (gethash "byline" page))
                  ((not (string-empty-p by))))
        (insert by "\n\n"))
      (insert (or (gethash "text" page) ""))
      (goto-char (point-min))
      (while (re-search-forward "\\[\\([0-9]+\\)\\]" nil t)
        (let* ((n (string-to-number (match-string 1)))
               (url (gethash n links)))
          (when url
            (make-text-button (match-beginning 0) (match-end 0)
                              'bobo-url url
                              'action #'bobo--button-action
                              'follow-link t
                              'help-echo url))))
      (goto-char (point-min)))))

(defun bobo--button-action (button)
  "Follow BUTTON."
  (bobo--visit (button-get button 'bobo-url)))

(defun bobo--link-at-point ()
  "Return the link URL at point, or nil."
  (get-text-property (point) 'bobo-url))

;;;; Fetching

(defun bobo--visit (input &optional mode)
  "Fetch INPUT, a URL or search, into the *bobo* buffer.
MODE is nil for a new page (pushes history), `back', `forward' or
`reload' (history is handled by the caller)."
  (let* ((buf (bobo--get-buffer))
         (req (with-current-buffer buf (cl-incf bobo--request))))
    (with-current-buffer buf
      (when (and (null mode) bobo--url)
        (push bobo--url bobo--back)
        (setq bobo--forward nil))
      (setq bobo--url input bobo--final-url nil bobo--title input))
    (bobo--show buf "loading…")
    (pop-to-buffer-same-window buf)
    (bobo--run
     (list "-dump" "-json" input)
     (lambda (code so se)
       (when (buffer-live-p buf)
         (with-current-buffer buf
           (when (= req bobo--request)
             (if (/= code 0)
                 (let ((msg (bobo--error-message code se)))
                   (bobo--show buf msg)
                   (message "%s" msg))
               (condition-case e
                   (bobo--render
                    buf (json-parse-string so :object-type 'hash-table))
                 (error
                  (let ((msg (format "bobo: bad JSON from bobo: %s"
                                     (error-message-string e))))
                    (bobo--show buf msg)
                    (message "%s" msg))))))))))
    buf))

;;;; Commands

;;;###autoload
(defun bobo (input)
  "Read INPUT, a URL or a search, in a `bobo-mode' buffer."
  (interactive (list (read-string "bobo URL or search: ")))
  (when (string-empty-p (string-trim input))
    (user-error "Nothing to open"))
  (bobo--visit (string-trim input)))

;;;###autoload
(defun bobo-browse-url (url &rest _args)
  "Open URL in bobo.  Usable as `browse-url-browser-function'."
  (interactive "sURL: ")
  (bobo--visit url))

(defun bobo-open (input)
  "Open INPUT, a URL or search, from inside a bobo buffer."
  (interactive (list (read-string "bobo URL or search: ")))
  (bobo input))

(defun bobo-follow ()
  "Follow the link at point."
  (interactive)
  (if-let* ((url (bobo--link-at-point)))
      (bobo--visit url)
    (user-error "No link at point")))

(defun bobo-back ()
  "Go back in history."
  (interactive)
  (unless bobo--back (user-error "No earlier page"))
  (let ((cur bobo--url) (target (pop bobo--back)))
    (push cur bobo--forward)
    (bobo--visit target 'back)))

(defun bobo-forward ()
  "Go forward in history."
  (interactive)
  (unless bobo--forward (user-error "No later page"))
  (let ((cur bobo--url) (target (pop bobo--forward)))
    (push cur bobo--back)
    (bobo--visit target 'forward)))

(defun bobo-reload ()
  "Reload the current page."
  (interactive)
  (unless bobo--url (user-error "No page to reload"))
  (bobo--visit bobo--url 'reload))

(defun bobo-open-external ()
  "Open the link at point, or else the current page, in the external browser."
  (interactive)
  (let ((url (or (bobo--link-at-point) bobo--final-url bobo--url)))
    (unless url (user-error "No URL"))
    ;; A page chooses its links; one may name a local file or start an app.
    (when (or (string-match-p "\\`\\(?:https?\\|mailto\\):" url)
              (y-or-n-p (format "Open %s outside Emacs? " url)))
      (browse-url-default-browser url))))

;;;###autoload
(defun bobo-later (url)
  "Add URL to the bobo read-later tour with `bobo -later'.
Interactively, URL is the bobo link at point, else the URL at point,
else the page shown in a bobo buffer.  Read it later in the bobo TUI
with `.' or `bobo -tour'."
  (interactive
   (list (or (bobo--link-at-point)
             (thing-at-point 'url t)
             (and (derived-mode-p 'bobo-mode) (or bobo--final-url bobo--url))
             (read-string "bobo later URL: "))))
  (when (string-empty-p (string-trim (or url "")))
    (user-error "No URL"))
  (bobo--run
   (list "-later" (string-trim url))
   (lambda (code _so se)
     (message "%s"
              (if (= code 0)
                  (string-trim se)
                (bobo--error-message code se))))))

;;;###autoload
(defun bobo-serve ()
  "Start the warm bobo browser daemon.
Later fetches use it automatically.  It exits after it has been idle."
  (interactive)
  (let ((buf (get-buffer-create "*bobo-serve*")))
    (make-process :name "bobo-serve" :buffer buf
                  :command (append (list bobo-executable) bobo-extra-args
                                   (list "-serve"))
                  :noquery t)
    (message "bobo: daemon started")))

;;;###autoload
(defun bobo-info ()
  "Open the bobo Info manual."
  (interactive)
  (require 'info)
  (let* ((dir (expand-file-name "~/.local/share/info"))
         (file (expand-file-name "bobo.info" dir)))
    (when (and (file-readable-p file) (not (member dir Info-directory-list)))
      (add-to-list 'Info-directory-list dir))
    (info "bobo")))

;;;; Capture

(defun bobo--slug (s)
  "Return a file name slug for S."
  (let ((slug (downcase (replace-regexp-in-string
                         "[^[:alnum:]]+" "-" (or s "")))))
    (setq slug (string-trim slug "-+" "-+"))
    (if (string-empty-p slug) "page"
      (substring slug 0 (min 60 (length slug))))))

(defun bobo--capture-dir ()
  "Directory that captures are saved to."
  (file-name-as-directory
   (if (and (boundp 'org-roam-directory) org-roam-directory
            (featurep 'org-roam))
       (expand-file-name org-roam-directory)
     (expand-file-name bobo-capture-directory))))

(defun bobo--org-title (org)
  "Return the #+title of ORG text, or nil."
  (when (string-match "^#\\+title:[ \t]*\\(.*\\)$" org)
    (match-string 1 org)))

(defun bobo--save-org (org url)
  "Write ORG text for URL under the capture directory.  Return the path."
  (let* ((dir (bobo--capture-dir))
         (base (format "%s-%s" (format-time-string "%Y%m%d")
                       (bobo--slug (or (bobo--org-title org) url))))
         (path (expand-file-name (concat base ".org") dir))
         (n 1))
    (make-directory dir t)
    (while (file-exists-p path)
      (setq n (1+ n)
            path (expand-file-name (format "%s-%d.org" base n) dir)))
    (with-temp-file path (insert org))
    (when (and (featurep 'org-roam) (fboundp 'org-roam-db-update-file))
      (ignore-errors (org-roam-db-update-file path)))
    path))

(defun bobo-capture ()
  "Capture the current page as an Org file.
bobo produces the Org text, with :ID: and :ROAM_REFS:.  The file goes to
`org-roam-directory' when org-roam is loaded, else to
`bobo-capture-directory'."
  (interactive)
  (let ((url (or bobo--final-url bobo--url)))
    (unless url (user-error "No page to capture"))
    (let ((export-dir (make-temp-file "bobo-export" t)))
      (message "bobo: capturing %s…" url)
      (bobo--run
       (list "-dump" "-format" "org" url)
       (lambda (code so se)
         (unwind-protect
             (if (/= code 0)
                 (message "%s" (bobo--error-message code se))
               (let ((path (bobo--save-org so url)))
                 (message "bobo: captured to %s" path)))
           (delete-directory export-dir t)))
       ;; bobo also writes its own copy; send it to a throwaway directory.
       (list (concat "BOBO_EXPORT_DIR=" export-dir))))))

(provide 'bobo)
;;; bobo.el ends here
