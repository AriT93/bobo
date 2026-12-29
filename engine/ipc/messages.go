package ipc

// This file has the messages of both connections. In the names of methods,
// "page" is between bobo and the broker. The others are between the broker and
// a content process.

// Roles in the greeting.
const (
	RoleBobo    = "bobo"
	RoleBroker  = "bobo-engine"
	RoleContent = "bobo-engine content"
)

// Methods.
const (
	IDB          = "idb"
	StorageRead  = "storage.read"
	StorageWrite = "storage.write"
	StorageEvent = "storage.event"
	TabClose     = "tab.close"
	Ready        = "ready"
	PagePending  = "page.pending"
	PageSource   = "page.source"
	PageSettle   = "page.settle"
	PageDocument = "page.document"
	PageNavigate = "page.navigate"
	PageLocal    = "page.local"
	PageAppLink  = "page.app_link"
	Grant        = "grant"
	Auth         = "auth"
	PageOpen     = "page.open"    // PageOpenParams, PageOpened
	PageEval     = "page.eval"    // PageEvalParams with the source as body, Value
	PageClose    = "page.close"   // PageID
	PageConsole  = "page.console" // event: PageMessage
	PageGone     = "page.gone"    // event: PageEnd

	Load      = "load"       // LoadParams with the document as body, nothing. The reply comes after the last byte
	Settle    = "settle"     // SettleParams, Settled
	Document  = "document"   // DocumentParams, DocumentInfo with the document as body
	Cookie    = "cookie"     // nothing, CookieText: document.cookie
	SetCookie = "set_cookie" // CookieText
	Navigate  = "navigate"   // event: Navigation
	// NavigatePost takes a Navigation whose body is too long for an event, with
	// that body.
	NavigatePost = "navigate.post"

	// Of popups, for bobo. See PagePopup.
	PagePopup        = "page.popup"         // event: PagePopupParams
	PagePopupIgnored = "page.popup_ignored" // event: PagePopupParams without a number
	PageClosing      = "page.closing"       // event: PageID. window.close of a popup

	Eval    = "eval"    // EvalParams with the source as body, Value
	Ping    = "ping"    // nothing
	Fetch   = "fetch"   // FetchParams and a body, FetchResult and a body
	Console = "console" // event: ConsoleMessage
)

// Codes of errors that concern one page. Except for the first two and
// CodeException the page is gone.
const (
	CodeBadURL    = "bad_url"
	CodeTooMany   = "too_many_pages"
	CodeException = "exception" // a script threw

	CodeSandbox  = "page_sandbox"  // no sandbox, so no page
	CodeStart    = "page_start"    // the process did not start
	CodeScript   = "page_script"   // a script that cannot be stopped
	CodeCompile  = "page_compile"  // a compilation that takes too long
	CodeMemory   = "page_memory"   // too much memory
	CodeBroken   = "page_broken"   // the JavaScript engine failed
	CodeCrash    = "page_crash"    // the process ended by itself
	CodeSilent   = "page_silent"   // the process does not answer
	CodeProtocol = "page_protocol" // it broke the protocol
	CodeFlood    = "page_flood"    // it sent too much
	CodeClosed   = "page_closed"   // the caller closed the page
)

// Exit statuses of a content process that ends itself.
const (
	ExitScript  = 80
	ExitCompile = 81
	ExitBroken  = 82
)

// PageOpenParams names the document. Its origin and address space come from
// the response, in the broker. bobo picks a new number for the page, so that it
// knows the page of an event that overtakes the reply.
//
// Popup opens the page of a popup. From and Navigation follow a navigation.
type PageOpenParams struct {
	Popup      uint64
	Fresh      bool
	Tab        uint64
	From       uint64
	Navigation uint64
	Page       uint64 `json:"page"`
	URL        string `json:"url"`
}

// PageID names a page.
type PageID struct {
	Page uint64 `json:"page"`
}

// PageOpened describes a new page.
type PageOpened struct {
	Headers     map[string]string
	NoStore     bool
	Static      bool
	Status      int
	ContentType string
	URL         string `json:"url"`
	Origin      string `json:"origin"`
	Sandbox     string `json:"sandbox"` // for people
}

// PageEvalParams is a script for a page. If its value is a promise, the reply
// waits for it.
type PageEvalParams struct {
	Document uint64 `json:"document,omitempty"`
	Page     uint64 `json:"page"`
	Name     string `json:"name"`
	Timeout  int64  `json:"timeout_ms,omitempty"`
	// User tells that the user did what the script does. A popup needs that.
	User bool `json:"user,omitempty"`
}

// PagePopupParams tells that a page opened a popup. PageOpenParams.Popup takes
// its number.
type PagePopupParams struct {
	Page  uint64 `json:"page"`
	Popup uint64 `json:"popup,omitempty"`
	URL   string `json:"url"`
}

// PageMessage is a line on the console of a page.
type PageMessage struct {
	Page uint64 `json:"page"`
	ConsoleMessage
}

// PageEnd tells why a page is gone.
type PageEnd struct {
	Page  uint64 `json:"page"`
	Error Error  `json:"error"`
}

// ContentDetail is Hello.Detail of a content process.
type ContentDetail struct {
	Active  bool   `json:"active"` // the sandbox works
	Sandbox string `json:"sandbox"`
}

// LoadParams is what a page may know about its document.
type LoadParams struct {
	URL         string   `json:"url"`
	ContentType string   `json:"content_type"`
	Referrer    string   `json:"referrer,omitempty"`
	Policies    []string `json:"policies,omitempty"` // Content-Security-Policy

	// The rest is for documents that do not follow from their URL alone.
	Origin   string `json:"origin,omitempty"`   // if it is not that of URL
	Self     string `json:"self,omitempty"`     // the URL that 'self' in Policies is of
	Base     string `json:"base,omitempty"`     // of an about:blank or srcdoc document
	Insecure bool   `json:"insecure,omitempty"` // a document around it is not secure
	Sandbox  uint16 `json:"sandbox,omitempty"`  // csp.Sandbox
}

// SettleParams asks to wait until the page has loaded and nothing changed for a
// time. The reply comes at the timeout at the latest.
type SettleParams struct {
	Quiet   int64 `json:"quiet_ms"`
	Timeout int64 `json:"timeout_ms"`
}

// Settled tells how the wait ended.
type Settled struct {
	Loaded  bool `json:"loaded"`
	Settled bool `json:"settled"`
	// Lazy tells that scripts wait for something to scroll into view.
	Lazy bool `json:"lazy"`
}

// DocumentParams asks for the document as it is now.
type DocumentParams struct {
	Scripts bool `json:"scripts"` // keep script elements and event handlers
	// Labels gives a link whose rendered text is not its text content, such as
	// a hidden one, a data-bobo-link-label attribute with that text.
	Labels bool `json:"labels"`
}

// DocumentInfo describes a serialized document.
type DocumentInfo struct {
	URL         string `json:"url"` // scripts can change it within the origin
	Title       string `json:"title"`
	ContentType string `json:"content_type"`
}

// CookieText is what document.cookie gives and takes.
type CookieText struct {
	Text string `json:"text"`
}

// Navigation is the wish of a page to go somewhere else.
type Navigation struct {
	URL         string `json:"url"`
	Method      string `json:"method"`
	Body        []byte `json:"body,omitempty"`         // of a form
	ContentType string `json:"content_type,omitempty"` // of the body
	Replace     bool   `json:"replace,omitempty"`
	// TooLarge tells that the body of the form was longer than MaxFormBody, so
	// it is left out. Opening such a navigation fails.
	TooLarge bool `json:"too_large,omitempty"`
}

// The bounds of a Navigation.
const (
	MaxNavigationURL  = 16 << 10
	MaxNavigationBody = 128 << 10 // in the message
	MaxFormBody       = 16 << 20  // as the body of a NavigatePost
)

// EvalParams is a script.
type EvalParams struct {
	Name    string `json:"name"`
	Timeout int64  `json:"timeout_ms"`
}

// Value is the result of a script: a string as it is, an object as JSON and
// anything else as JavaScript converts it to a string.
type Value struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ConsoleMessage is what a page wrote to its console, or an error that nothing
// caught.
type ConsoleMessage struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

// FetchParams is what a page may choose about a request. It has no origin, no
// address space and no site. The broker knows those.
type FetchParams struct {
	URL            string      `json:"url"` // may be relative
	Method         string      `json:"method,omitempty"`
	Headers        [][2]string `json:"headers,omitempty"`
	Mode           string      `json:"mode,omitempty"`
	Credentials    string      `json:"credentials,omitempty"`
	Cache          string      `json:"cache,omitempty"`
	Redirect       string      `json:"redirect,omitempty"`
	Referrer       *string     `json:"referrer,omitempty"`
	ReferrerPolicy string      `json:"referrer_policy,omitempty"`
	Integrity      string      `json:"integrity,omitempty"`
	// Destination is "script", "json", "style", "image", "font" or "video", for elements and imports.
	Destination    string `json:"destination,omitempty"`
	Nonce          string `json:"nonce,omitempty"`
	ParserInserted bool   `json:"parser_inserted,omitempty"`
	// Keepalive lets the request go on when the page is gone.
	Keepalive bool `json:"keepalive,omitempty"`
}

// FetchResult is a filtered response.
type FetchResult struct {
	URL        string      `json:"url"`
	Status     int         `json:"status"`
	StatusText string      `json:"status_text,omitempty"`
	Type       string      `json:"type"`
	Redirected bool        `json:"redirected,omitempty"`
	Headers    [][2]string `json:"headers,omitempty"`
}

// WebSocket connections. The body of the reply to SocketOpen has the messages
// of the server, each after SocketFrame bytes: the kind, a close code of 2
// bytes and the length of the data in 4 bytes, all big endian. Its end is the
// end of the connection, and closing it drops the connection.
const (
	SocketOpen = "ws.open" // SocketParams, SocketOpened and a body
	SocketSend = "ws.send" // SocketMessage with the data as body, nothing
)

// The bounds of WebSocket connections.
const (
	SocketFrame      = 7
	MaxSocketMessage = 4 << 20 // bytes, in each direction
	MaxSockets       = 32      // of one page at a time
)

// The kinds of a WebSocket message.
const (
	SocketText byte = iota + 1
	SocketBinary
	SocketClose // the data is the reason
)

// SocketParams asks for a connection. The process chooses ID, which names the
// connection in SocketMessage.
type SocketParams struct {
	ID        uint32   `json:"id"`
	URL       string   `json:"url"`
	Protocols []string `json:"protocols,omitempty"`
}

type SocketOpened struct {
	Protocol string `json:"protocol,omitempty"`
}

type SocketMessage struct {
	ID   uint32 `json:"id"`
	Kind byte   `json:"kind"`
	Code int    `json:"code,omitempty"` // of a close, or 0 for none
}

type BrokerOptions struct {
	LoginOnly           bool
	AllowHeavyResources bool
	Profile             string
	UserAgent           string
	LocalAccess         []string
}
type Challenge struct {
	Blocked               bool // report only, never supply credentials
	Tab                   uint64
	Origin, Realm, Scheme string
	Retry                 bool
	Quiet                 bool // only a login that is known already
}
type Credentials struct {
	Username, Password string
	Cancel             bool
}
type PageNavigation struct {
	Page, ID    uint64
	URL, Method string
	Popup       uint64 `json:",omitempty"` // one that the page opened, not opened by bobo yet
	Closing     bool   `json:",omitempty"` // it is a popup that closed itself
}
type AppLink struct {
	Tab uint64
	URL string
}
type LocalBlock struct {
	Tab    uint64
	Origin string
}
type PageSettleParams struct {
	Timeout int64
	Page    uint64
	Quiet   int64
}
type PageDocumentParams struct {
	Page uint64
	DocumentParams
}

type StorageParams struct{ Session bool }
