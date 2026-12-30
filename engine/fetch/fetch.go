package fetch

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	neturl "net/url"
	"strings"
	"sync"
	"time"

	"github.com/AriT93/bobo/engine/url"
)

type Mode string
type Credentials string
type Redirect string
type CacheMode string
type Destination string
type ReferrerPolicy string
type ResponseType string

const (
	CORS       Mode = "cors"
	SameOrigin Mode = "same-origin"
	NoCORS     Mode = "no-cors"
	Navigate   Mode = "navigate"

	Include               Credentials = "include"
	Omit                  Credentials = "omit"
	SameOriginCredentials Credentials = "same-origin"

	Follow        Redirect = "follow"
	Manual        Redirect = "manual"
	RedirectError Redirect = "error"

	Default      CacheMode = "default"
	NoStore      CacheMode = "no-store"
	Reload       CacheMode = "reload"
	NoCache      CacheMode = "no-cache"
	ForceCache   CacheMode = "force-cache"
	OnlyIfCached CacheMode = "only-if-cached"

	Basic          ResponseType = "basic"
	CORSResponse   ResponseType = "cors"
	Opaque         ResponseType = "opaque"
	OpaqueRedirect ResponseType = "opaqueredirect"
)

// Request uses a serialized origin ("null" for opaque origins). An empty
// origin denotes a browser-initiated load. Web callers must supply Origin.
// GetBody reopens a stream for redirects and authentication retries.
type Request struct {
	URL            *url.URL
	Method         string
	Header         http.Header
	Body           io.Reader
	GetBody        func() (io.ReadCloser, error)
	Mode           Mode
	Credentials    Credentials
	Redirect       Redirect
	Cache          CacheMode
	Referrer       *url.URL
	ReferrerPolicy ReferrerPolicy
	referrerLimits []ReferrerPolicy // policies set by redirect responses, kept cumulatively for privacy
	Integrity      string
	Destination    Destination
	Initiator      string
	Origin         string
	// InitiatorAddressSpace comes from the document's Response.AddressSpace.
	InitiatorAddressSpace AddressSpace
	// Embedders are the documents around a frame that navigates. The local
	// network rule holds for each of them too.
	Embedders       []Embedder
	TopLevelSite    string
	CrossSite       bool
	SecureContext   bool
	UpgradeInsecure bool
	AllowFile       bool
	// GuardRedirects holds redirects from a non-local server to the local
	// network rule, also on browser loads: the redirecting origin needs a
	// LocalAccess grant.
	GuardRedirects bool
	// Allow judges the URL and that of each redirect, for a content security
	// policy. Nil allows all.
	Allow func(u *url.URL, redirected bool) bool
	// OpaqueBody lets an opaque response keep its status, type and body, for a
	// script element, image or style sheet. Types that are never scripts, or anything
	// but text/css for the destination "style", are refused then, so that a page
	// cannot take the data of other sites into its process.
	OpaqueBody bool
	// RequireScript checks the declared MIME type before exposing a worker import.
	RequireScript bool

	initiatorOrigin string
	tainted         bool
	pinned          AddressSpace // where this hop was sent
	guardSpace      AddressSpace
	guard           string // origin of the last guarded redirect
}

// Embedder is a document around a frame.
type Embedder struct {
	Origin string
	Space  AddressSpace
}

// Response owns Body. Close it even when the status is an HTTP error.
// Opaque responses have no exposed URL, headers, status or body, except with
// Request.OpaqueBody.
type Response struct {
	peer netip.Addr
	// AddressSpace comes from the direct peer, including on cache hits.
	AddressSpace AddressSpace
	Type         ResponseType
	URL          *url.URL
	Redirected   bool
	Status       int
	StatusText   string // the reason phrase of a response from a server
	Header       http.Header
	Body         io.ReadCloser
	MIME         string
}

type BlobRegistry interface {
	OpenBlob(context.Context, *url.URL, string) (io.ReadCloser, string, error)
}

type Config struct {
	UserAgent   string
	Headers     http.Header
	Blobs       BlobRegistry
	Jar         *Jar
	Cache       *Cache
	Private     bool
	Policy      Policy
	LocalAccess []string
	// Proxy chooses the proxy for a request. Nil uses the environment.
	Proxy func(*http.Request) (*neturl.URL, error)
	// LookupIP resolves names before address checks. Nil uses the system resolver.
	LookupIP     func(context.Context, string, string) ([]netip.Addr, error)
	Authenticate AuthFunc
	// AuthAttempts is how often Authenticate is asked per hop while the
	// server keeps answering 401. Zero means once.
	AuthAttempts int
	// MaxBody bounds decoded bytes. Bodies held in memory have lower limits.
	MaxBody       int64
	HeaderTimeout time.Duration
}

type Client struct {
	grants     sync.RWMutex
	config     Config
	preflights preflightCache
	buffered   budget
}

// New returns a concurrent client. Private clients use a fresh in-memory
// jar and bypass the HTTP cache.
func New(config Config) *Client {
	config.Headers = config.Headers.Clone()
	config.LocalAccess = append([]string(nil), config.LocalAccess...)
	if config.MaxBody <= 0 {
		config.MaxBody = 64 << 20
	}
	if config.HeaderTimeout <= 0 {
		config.HeaderTimeout = 30 * time.Second
	}
	if config.Private {
		config.Jar = nil
		config.Cache = nil
	}
	if config.Jar == nil {
		config.Jar, _ = NewJar(nil, true)
	}
	return &Client{config: config}
}

var (
	ErrRequest   = errors.New("invalid fetch request")
	ErrNetwork   = errors.New("fetch network failure")
	ErrBlocked   = errors.New("fetch blocked")
	ErrRedirect  = errors.New("fetch redirect rejected")
	ErrCORS      = errors.New("CORS check failed")
	ErrIntegrity = errors.New("integrity check failed")
	ErrMIME      = errors.New("blocked MIME type")
	ErrEncoding  = errors.New("invalid content encoding")
	ErrTooLarge  = errors.New("fetch body exceeds limit")
	ErrCacheMiss = errors.New("cache miss")
)

func failure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func httpURL(u *url.URL) bool { return u.Protocol() == "http:" || u.Protocol() == "https:" }

func (r *Request) init() error {
	if r.URL == nil || r.URL.Username() != "" || r.URL.Password() != "" {
		return ErrRequest
	}
	r.URL, _ = url.Parse(r.URL.Href(), nil)
	if r.URL == nil {
		return ErrRequest
	}
	if r.Method == "" {
		r.Method = "GET"
	}
	switch strings.ToUpper(r.Method) {
	case "CONNECT", "TRACE", "TRACK":
		return ErrRequest
	case "GET", "HEAD", "POST", "PUT", "DELETE", "OPTIONS":
		r.Method = strings.ToUpper(r.Method)
	}
	if !token(r.Method) || (r.Method == "GET" || r.Method == "HEAD") && r.Body != nil {
		return ErrRequest
	}
	if r.Mode == "" {
		r.Mode = CORS
	}
	if r.Credentials == "" {
		r.Credentials = SameOriginCredentials
	}
	if r.Redirect == "" {
		r.Redirect = Follow
	}
	if r.Cache == "" {
		r.Cache = Default
	}
	if r.Origin != "" && r.Origin != "null" {
		u, err := url.Parse(r.Origin, nil)
		if err != nil || !httpURL(u) || u.Origin() != r.Origin {
			return ErrRequest
		}
		if r.TopLevelSite == "" {
			r.TopLevelSite = Site(u)
		}
	}
	r.initiatorOrigin = r.Origin
	if r.Origin == "null" && r.TopLevelSite == "" {
		r.TopLevelSite = "null"
	}
	if r.TopLevelSite == "" {
		r.TopLevelSite = Site(r.URL)
	}
	if r.Cache == OnlyIfCached && r.Mode != SameOrigin {
		return ErrRequest
	}
	switch r.Mode {
	case CORS, SameOrigin, NoCORS, Navigate:
	default:
		return ErrRequest
	}
	switch r.Credentials {
	case Include, Omit, SameOriginCredentials:
	default:
		return ErrRequest
	}
	switch r.Redirect {
	case Follow, Manual, RedirectError:
	default:
		return ErrRequest
	}
	switch r.Cache {
	case Default, NoCache, NoStore, Reload, ForceCache, OnlyIfCached:
	default:
		return ErrRequest
	}
	// A same-origin no-cors request has basic response tainting. The no-cors
	// redirect-mode restriction applies when the request is cross-origin.
	if r.Mode == NoCORS && (!simpleMethod(r.Method) || r.Redirect != Follow && !r.sameOrigin()) {
		return ErrRequest
	}
	if r.ReferrerPolicy != "" && referrerPolicy([]string{string(r.ReferrerPolicy)}) != r.ReferrerPolicy {
		return ErrRequest
	}
	if r.Mode == Navigate && r.Credentials == SameOriginCredentials {
		r.Credentials = Include
	}
	if r.Origin == "" && (r.Initiator != "" || r.Referrer != nil || r.SecureContext) {
		return ErrRequest
	}
	return r.initHeaders()
}

func (r *Request) sameOrigin() bool {
	return r.Origin == "" || !r.tainted && r.Origin != "null" && r.Origin == r.URL.Origin()
}

func (r *Request) credentials() bool {
	return r.Credentials == Include || r.Credentials == SameOriginCredentials && r.sameOrigin()
}

func (r *Request) cookies() CookieContext {
	return CookieContext{TopLevelSite: r.TopLevelSite, CrossSite: r.CrossSite || r.Origin == "null", Navigation: r.Mode == Navigate && r.Destination != "iframe", Method: r.Method}
}

// Jar returns this client's cookie jar, including its private session jar.
func (c *Client) Jar() *Jar { return c.config.Jar }

// Do follows redirects and returns a filtered response. The context remains
// active through the last read. The caller must keep request inputs stable.
func (c *Client) Do(ctx context.Context, r Request) (*Response, error) {
	if err := r.init(); err != nil {
		return nil, err
	}
	for hops := 0; ; hops++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err := mixed(&r); err != nil {
			return nil, err
		}
		if r.Allow != nil && !r.Allow(r.URL, hops > 0) {
			return nil, ErrBlocked
		}
		if !httpURL(r.URL) {
			if hops > 0 {
				return nil, ErrRedirect
			}
			return c.scheme(ctx, &r)
		}
		if !r.sameOrigin() && r.Mode == SameOrigin {
			return nil, ErrBlocked
		}
		if !r.sameOrigin() {
			r.tainted = true
		}
		if r.TopLevelSite != Site(r.URL) {
			r.CrossSite = true
		}
		r.pinned = AddressUnknown
		res, err := c.httpFetch(ctx, &r)
		if err != nil {
			return nil, failure(ctx, err)
		}
		if redirectStatus(res.Status) && len(res.Header.Values("Location")) > 0 {
			if len(res.Header.Values("Location")) > 1 {
				res.Body.Close()
				return nil, ErrRedirect
			}
			res.Body.Close()
			switch r.Redirect {
			case Manual:
				// An opaque-redirect response still exposes the request URL list;
				// redirects are not followed in this mode.
				manual := hidden(OpaqueRedirect)
				manual.URL = r.URL
				return manual, nil
			case RedirectError:
				return nil, ErrRedirect
			}
			if hops == 20 {
				return nil, ErrRedirect
			}
			// The redirecting server chose the target, so the request has
			// no more reach than it does. A proxy hides the peer; the
			// address the request was sent to stands in.
			hop := res.AddressSpace
			if hop == AddressUnknown {
				hop = r.pinned
			}
			r.InitiatorAddressSpace = min(r.InitiatorAddressSpace, hop)
			if r.GuardRedirects && hop < AddressLoopback && (r.guard == "" || hop < r.guardSpace) {
				r.guard = r.URL.Origin()
				r.guardSpace = hop
			}
			if err := redirect(&r, res); err != nil {
				return nil, err
			}
			continue
		}
		res.Redirected = hops > 0
		return c.finish(ctx, &r, res)
	}
}

func redirectStatus(status int) bool {
	switch status {
	case 301, 302, 303, 307, 308:
		return true
	}
	return false
}

func redirect(r *Request, res *Response) error {
	location := res.Header.Get("Location")
	next, err := url.Parse(location, r.URL)
	if err != nil || !httpURL(next) || next.Username() != "" || next.Password() != "" {
		return ErrRedirect
	}
	if !strings.Contains(location, "#") {
		if _, fragment, ok := strings.Cut(r.URL.Href(), "#"); ok {
			next, err = url.Parse(next.Serialize(true)+"#"+fragment, nil)
			if err != nil {
				return ErrRedirect
			}
		}
	}
	if next.Origin() != r.URL.Origin() {
		r.Header.Del("Authorization")
		if r.Origin != "" && r.Origin != r.URL.Origin() {
			r.Origin = "null"
		}
	}
	if res.Status == 303 && r.Method != "HEAD" && r.Method != "GET" || (res.Status == 301 || res.Status == 302) && r.Method == "POST" {
		r.Method = "GET"
		r.Body = nil
		r.GetBody = nil
		for _, h := range []string{"Content-Encoding", "Content-Language", "Content-Location", "Content-Type"} {
			r.Header.Del(h)
		}
	} else if err := r.replay(); err != nil {
		return err
	}
	if policy := referrerPolicy(res.Header.Values("Referrer-Policy")); policy != "" {
		// A redirect may narrow what the next origin learns, but must not undo
		// a stricter policy the request already carried.
		r.referrerLimits = append(r.referrerLimits, policy)
	}
	r.URL = next
	return nil
}

func (r *Request) replay() error {
	if r.Body == nil {
		return nil
	}
	if r.GetBody == nil {
		return ErrRedirect
	}
	body, err := r.GetBody()
	if err != nil || body == nil {
		return ErrRedirect
	}
	r.Body = body
	return nil
}

func hidden(kind ResponseType) *Response {
	return &Response{Type: kind, Header: make(http.Header), Body: http.NoBody}
}

func (c *Client) UserAgent() string { return c.config.UserAgent }

func (c *Client) Grant(origin string) {
	c.grants.Lock()
	defer c.grants.Unlock()
	c.config.LocalAccess = append(c.config.LocalAccess, origin)
}
