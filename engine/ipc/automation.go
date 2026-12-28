package ipc

import "net/http"

// These commands belong to the host connection only.
const (
	PageChild   = "page.child"
	PageCookies = "page.cookies"
)

type Child struct {
	Page, Document uint64
	Index          int
}

type Cookies struct {
	Page, Document uint64
	Add            *http.Cookie
	Delete         *string // empty means all visible cookies
}

type CookieResult struct {
	Cookies  []http.Cookie
	Rejected bool
}
