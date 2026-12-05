;;; bobo-test.el --- ERT tests for bobo.el  -*- lexical-binding: t; -*-

;; Run: emacs -Q --batch -L contrib/emacs -l ert -l contrib/emacs/bobo-test.el \
;;        -f ert-run-tests-batch-and-exit

(require 'ert)
(require 'bobo)

(defvar bobo-test--dir nil)
(defvar org-roam-directory)

(defconst bobo-test--script "#!/bin/sh
# Fake bobo: the last argument is the URL.
for a; do url=$a; done
fmt=json
for a; do [ \"$a\" = org ] && fmt=org; done
if [ \"$1\" = -later ]; then
  echo \"$url\" >> \"$(dirname \"$0\")/later\"
  echo 'bobo: queued 1 (tour: 1)' >&2
  exit 0
fi
case $url in
  *fail3*) echo 'net::ERR_FAILED' >&2; exit 3;;
  *empty4*) exit 4;;
  *bot5*) echo '{\"blocked\":true}'; exit 5;;
esac
if [ $fmt = org ]; then
  printf ':PROPERTIES:\\n:ID: 1234-abcd\\n:ROAM_REFS: %s\\n:END:\\n#+title: Page One\\n\\nBody.\\n' \"$url\"
  exit 0
fi
case $url in
  *two*) printf '{\"url\":\"%s\",\"final_url\":\"%s\",\"title\":\"Page Two\",\"text\":\"Second page\",\"links\":[]}' \"$url\" \"$url\";;
  *) printf '{\"url\":\"%s\",\"final_url\":\"%s/\",\"title\":\"Page One\",\"byline\":\"\",\"text\":\"Hello world\\\\nSee more[1] and other[2].\",\"links\":[{\"n\":1,\"url\":\"https://example.com/two\",\"text\":\"more\"},{\"n\":2,\"url\":\"https://example.com/three\",\"text\":\"other\"}]}' \"$url\" \"$url\";;
esac
")

(defmacro bobo-test--with-env (&rest body)
  "Run BODY with a fake bobo and temporary directories."
  `(let* ((bobo-test--dir (make-temp-file "bobo-test" t))
          (bobo-executable (expand-file-name "fake-bobo" bobo-test--dir))
          (bobo-capture-directory (expand-file-name "cap/" bobo-test--dir)))
     (with-temp-file bobo-executable (insert bobo-test--script))
     (set-file-modes bobo-executable #o755)
     (unwind-protect
         (progn ,@body)
       (when (get-buffer bobo-buffer-name) (kill-buffer bobo-buffer-name))
       (delete-directory bobo-test--dir t))))

(defun bobo-test--wait (pred)
  "Wait until PRED is non-nil, for at most 10 seconds."
  (let ((end (+ (float-time) 10)))
    (while (and (not (funcall pred)) (< (float-time) end))
      (accept-process-output nil 0.05))
    (should (funcall pred))))

(defun bobo-test--loaded-p (title)
  (with-current-buffer bobo-buffer-name
    (equal bobo--title title)))

(ert-deftest bobo-test-render ()
  (bobo-test--with-env
   (bobo "https://example.com/one")
   (bobo-test--wait (lambda () (bobo-test--loaded-p "Page One")))
   (with-current-buffer bobo-buffer-name
     (should (derived-mode-p 'bobo-mode))
     (should buffer-read-only)
     (should (string-match-p "Hello world" (buffer-string)))
     (should (equal (bobo--header) "Page One  https://example.com/one/"))
     (goto-char (point-min))
     (search-forward "[1]")
     (should (equal (get-text-property (match-beginning 0) 'bobo-url)
                    "https://example.com/two"))
     (should (button-at (match-beginning 0)))
     ;; TAB moves between link buttons.
     (goto-char (point-min))
     (forward-button 1)
     (should (equal (bobo--link-at-point) "https://example.com/two"))
     (forward-button 1)
     (should (equal (bobo--link-at-point) "https://example.com/three"))
     (backward-button 1)
     (should (equal (bobo--link-at-point) "https://example.com/two")))))

(ert-deftest bobo-test-loading-indicator ()
  (bobo-test--with-env
   (bobo "https://example.com/one")
   (should (string-match-p "loading" (with-current-buffer bobo-buffer-name
                                       (buffer-string))))
   (bobo-test--wait (lambda () (bobo-test--loaded-p "Page One")))))

(ert-deftest bobo-test-history ()
  (bobo-test--with-env
   (bobo "https://example.com/one")
   (bobo-test--wait (lambda () (bobo-test--loaded-p "Page One")))
   (with-current-buffer bobo-buffer-name
     (goto-char (point-min))
     (search-forward "[1]")
     (goto-char (match-beginning 0))
     (bobo-follow))
   (bobo-test--wait (lambda () (bobo-test--loaded-p "Page Two")))
   (with-current-buffer bobo-buffer-name
     (should (string-match-p "Second page" (buffer-string)))
     (bobo-back))
   (bobo-test--wait (lambda () (bobo-test--loaded-p "Page One")))
   (with-current-buffer bobo-buffer-name
     (bobo-forward))
   (bobo-test--wait (lambda () (bobo-test--loaded-p "Page Two")))
   (with-current-buffer bobo-buffer-name
     (should-error (bobo-forward) :type 'user-error)
     (bobo-back))))

(ert-deftest bobo-test-error-exits ()
  (bobo-test--with-env
   (dolist (case '(("https://example.com/fail3" "failed to load")
                   ("https://example.com/empty4" "no visible content")
                   ("https://example.com/bot5" "bot check")))
     (bobo (car case))
     (bobo-test--wait
      (lambda () (with-current-buffer bobo-buffer-name
                   (string-match-p (cadr case) (buffer-string))))))))

(ert-deftest bobo-test-capture-fallback-dir ()
  (bobo-test--with-env
   (bobo "https://example.com/one")
   (bobo-test--wait (lambda () (bobo-test--loaded-p "Page One")))
   (with-current-buffer bobo-buffer-name (bobo-capture))
   (bobo-test--wait
    (lambda () (and (file-directory-p bobo-capture-directory)
                    (directory-files bobo-capture-directory nil "\\.org\\'"))))
   (let* ((f (car (directory-files bobo-capture-directory t "\\.org\\'")))
          (s (with-temp-buffer (insert-file-contents f) (buffer-string))))
     (should (string-match-p "^:ID: 1234-abcd" s))
     (should (string-match-p "^:ROAM_REFS: https://example.com/one/$" s))
     (should (string-match-p "page-one" f)))))

(ert-deftest bobo-test-capture-org-roam ()
  (bobo-test--with-env
   (let ((org-roam-directory (expand-file-name "roam/" bobo-test--dir)))
     (provide 'org-roam)
     (unwind-protect
         (progn
           (bobo "https://example.com/one")
           (bobo-test--wait (lambda () (bobo-test--loaded-p "Page One")))
           (with-current-buffer bobo-buffer-name (bobo-capture))
           (bobo-test--wait
            (lambda () (and (file-directory-p org-roam-directory)
                            (directory-files org-roam-directory nil "\\.org\\'"))))
           (should-not (file-directory-p bobo-capture-directory)))
       (setq features (delq 'org-roam features))))))

(ert-deftest bobo-test-later ()
  (bobo-test--with-env
   (let ((log (expand-file-name "later" bobo-test--dir))
         (msgs nil))
     (cl-letf (((symbol-function 'message)
                (lambda (fmt &rest args) (push (apply #'format fmt args) msgs))))
       ;; The link at point wins over the page.
       (bobo "https://example.com/one")
       (bobo-test--wait (lambda () (bobo-test--loaded-p "Page One")))
       (with-current-buffer bobo-buffer-name
         (goto-char (point-min))
         (search-forward "[2]")
         (goto-char (match-beginning 0))
         (call-interactively #'bobo-later)
         (bobo-test--wait (lambda () (member "bobo: queued 1 (tour: 1)" msgs)))
         ;; Off a link, the page itself is queued.
         (goto-char (point-min))
         (setq msgs nil)
         (call-interactively #'bobo-later)
         (bobo-test--wait (lambda () msgs)))
       ;; In another buffer, the URL at point.
       (with-temp-buffer
         (insert "see https://example.org/later for more")
         (goto-char 10)
         (setq msgs nil)
         (call-interactively #'bobo-later)
         (bobo-test--wait (lambda () msgs))))
     (should (equal (with-temp-buffer (insert-file-contents log) (buffer-string))
                    "https://example.com/three\nhttps://example.com/one/\nhttps://example.org/later\n")))))

(ert-deftest bobo-test-browse-url ()
  (bobo-test--with-env
   (let ((browse-url-browser-function #'bobo-browse-url))
     (browse-url "https://example.com/two")
     (bobo-test--wait (lambda () (bobo-test--loaded-p "Page Two")))
     (with-current-buffer bobo-buffer-name
       (should (derived-mode-p 'bobo-mode))))))

(provide 'bobo-test)
;;; bobo-test.el ends here
