package bidi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
)

type BytesValue struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

func Text(s string) BytesValue   { return BytesValue{"string", s} }
func Binary(b []byte) BytesValue { return BytesValue{"base64", base64.StdEncoding.EncodeToString(b)} }
func (v BytesValue) Bytes() ([]byte, error) {
	switch v.Type {
	case "string":
		return []byte(v.Value), nil
	case "base64":
		return base64.StdEncoding.DecodeString(v.Value)
	default:
		return nil, fmt.Errorf("unknown bytes type %q", v.Type)
	}
}

type Header struct {
	Name  string     `json:"name"`
	Value BytesValue `json:"value"`
}
type CookieHeader struct {
	Name  string     `json:"name"`
	Value BytesValue `json:"value"`
}
type SetCookieHeader struct {
	CookieHeader
	Domain   string `json:"domain,omitempty"`
	Path     string `json:"path,omitempty"`
	Secure   *bool  `json:"secure,omitempty"`
	HTTPOnly *bool  `json:"httpOnly,omitempty"`
	SameSite string `json:"sameSite,omitempty"`
	Expiry   string `json:"expiry,omitempty"`
	MaxAge   *int64 `json:"maxAge,omitempty"`
}
type Intercept struct {
	Phases      []string     `json:"phases"`
	Contexts    []string     `json:"contexts,omitempty"`
	URLPatterns []URLPattern `json:"urlPatterns,omitempty"`
}
type URLPattern struct {
	Type     string `json:"type"`
	Pattern  string `json:"pattern,omitempty"`
	Protocol string `json:"protocol,omitempty"`
	Hostname string `json:"hostname,omitempty"`
	Port     string `json:"port,omitempty"`
	Pathname string `json:"pathname,omitempty"`
	Search   string `json:"search,omitempty"`
}
type ContinueRequestOptions struct {
	Request string         `json:"request"`
	URL     string         `json:"url,omitempty"`
	Method  string         `json:"method,omitempty"`
	Headers []Header       `json:"headers,omitzero"`
	Cookies []CookieHeader `json:"cookies,omitzero"`
	Body    *BytesValue    `json:"body,omitempty"`
}
type ResponseOptions struct {
	Request      string            `json:"request"`
	StatusCode   int               `json:"statusCode,omitempty"`
	ReasonPhrase string            `json:"reasonPhrase,omitempty"`
	Headers      []Header          `json:"headers,omitzero"`
	Cookies      []SetCookieHeader `json:"cookies,omitzero"`
}
type ContinueResponseOptions struct {
	ResponseOptions
	Credentials *Credentials `json:"credentials,omitempty"`
}
type ProvideResponseOptions struct {
	ResponseOptions
	Body *BytesValue `json:"body,omitempty"`
}
type Credentials struct {
	Type     string `json:"type"`
	Username string `json:"username"`
	Password string `json:"password"`
}
type Auth struct {
	Request     string       `json:"request"`
	Action      string       `json:"action"`
	Credentials *Credentials `json:"credentials,omitempty"`
}
type Collector struct {
	DataTypes          []string `json:"dataTypes"`
	MaxEncodedDataSize int64    `json:"maxEncodedDataSize"`
	Contexts           []string `json:"contexts,omitempty"`
	UserContexts       []string `json:"userContexts,omitempty"`
}
type DataRequest struct {
	Request   string `json:"request"`
	DataType  string `json:"dataType"`
	Collector string `json:"collector,omitempty"`
	Disown    bool   `json:"disown,omitempty"`
}
type CacheBehavior struct {
	CacheBehavior string   `json:"cacheBehavior"`
	Contexts      []string `json:"contexts,omitempty"`
}

const (
	BeforeRequestSent = "network.beforeRequestSent"
	ResponseStarted   = "network.responseStarted"
	ResponseCompleted = "network.responseCompleted"
	FetchError        = "network.fetchError"
	AuthRequired      = "network.authRequired"
)

type NetworkEvent struct {
	Context       string          `json:"context"`
	Navigation    string          `json:"navigation"`
	IsBlocked     bool            `json:"isBlocked"`
	Intercepts    []string        `json:"intercepts"`
	RedirectCount int             `json:"redirectCount"`
	Timestamp     int64           `json:"timestamp"`
	Request       Request         `json:"request"`
	Response      Response        `json:"response"`
	ErrorText     string          `json:"errorText"`
	Initiator     json.RawMessage `json:"initiator"`
}
type Request struct {
	Request     string   `json:"request"`
	URL         string   `json:"url"`
	Method      string   `json:"method"`
	Headers     []Header `json:"headers"`
	Cookies     []Cookie `json:"cookies"`
	Destination string   `json:"destination"`
}
type Response struct {
	URL            string          `json:"url"`
	Status         int             `json:"status"`
	StatusText     string          `json:"statusText"`
	Headers        []Header        `json:"headers"`
	MimeType       string          `json:"mimeType"`
	FromCache      bool            `json:"fromCache"`
	AuthChallenges []AuthChallenge `json:"authChallenges"`
}
type AuthChallenge struct {
	Scheme string `json:"scheme"`
	Realm  string `json:"realm"`
}

func (c *Client) AddIntercept(ctx context.Context, p Intercept) (string, error) {
	var r struct {
		Value string `json:"intercept"`
	}
	err := c.Call(ctx, "network.addIntercept", p, &r)
	return r.Value, err
}
func (c *Client) RemoveIntercept(ctx context.Context, intercept string) error {
	return c.Call(ctx, "network.removeIntercept", struct {
		Value string `json:"intercept"`
	}{intercept}, nil)
}
func (c *Client) ContinueRequest(ctx context.Context, p ContinueRequestOptions) error {
	return c.Call(ctx, "network.continueRequest", p, nil)
}
func (c *Client) ContinueResponse(ctx context.Context, p ContinueResponseOptions) error {
	return c.Call(ctx, "network.continueResponse", p, nil)
}
func (c *Client) ContinueWithAuth(ctx context.Context, p Auth) error {
	return c.Call(ctx, "network.continueWithAuth", p, nil)
}
func (c *Client) FailRequest(ctx context.Context, request string) error {
	return c.Call(ctx, "network.failRequest", struct {
		Value string `json:"request"`
	}{request}, nil)
}
func (c *Client) ProvideResponse(ctx context.Context, p ProvideResponseOptions) error {
	return c.Call(ctx, "network.provideResponse", p, nil)
}
func (c *Client) AddDataCollector(ctx context.Context, p Collector) (string, error) {
	var r struct {
		Value string `json:"collector"`
	}
	err := c.Call(ctx, "network.addDataCollector", p, &r)
	return r.Value, err
}
func (c *Client) RemoveDataCollector(ctx context.Context, collector string) error {
	return c.Call(ctx, "network.removeDataCollector", struct {
		Value string `json:"collector"`
	}{collector}, nil)
}
func (c *Client) GetData(ctx context.Context, p DataRequest) (BytesValue, error) {
	var r struct {
		Value BytesValue `json:"bytes"`
	}
	err := c.Call(ctx, "network.getData", p, &r)
	return r.Value, err
}
func (c *Client) SetCacheBehavior(ctx context.Context, p CacheBehavior) error {
	return c.Call(ctx, "network.setCacheBehavior", p, nil)
}

type Cookie struct {
	CookieHeader
	Domain   string `json:"domain"`
	Path     string `json:"path,omitempty"`
	Secure   *bool  `json:"secure,omitempty"`
	HTTPOnly *bool  `json:"httpOnly,omitempty"`
	SameSite string `json:"sameSite,omitempty"`
	Expiry   *int64 `json:"expiry,omitempty"`
	Size     int64  `json:"size,omitempty"`
}
type Partition struct {
	Type         string `json:"type"`
	Context      string `json:"context,omitempty"`
	UserContext  string `json:"userContext,omitempty"`
	SourceOrigin string `json:"sourceOrigin,omitempty"`
}
type PartitionKey struct {
	UserContext  string `json:"userContext"`
	SourceOrigin string `json:"sourceOrigin"`
}
type CookieQuery struct {
	Filter    *Cookie    `json:"filter,omitempty"`
	Partition *Partition `json:"partition,omitempty"`
}
type SetCookieOptions struct {
	Cookie    Cookie     `json:"cookie"`
	Partition *Partition `json:"partition,omitempty"`
}
type Cookies struct {
	Cookies      []Cookie     `json:"cookies"`
	PartitionKey PartitionKey `json:"partitionKey"`
}
type CookieResult struct {
	PartitionKey PartitionKey `json:"partitionKey"`
}

func (c *Client) GetCookies(ctx context.Context, p CookieQuery) (Cookies, error) {
	var r Cookies
	err := c.Call(ctx, "storage.getCookies", p, &r)
	return r, err
}
func (c *Client) SetCookie(ctx context.Context, p SetCookieOptions) (CookieResult, error) {
	var r CookieResult
	err := c.Call(ctx, "storage.setCookie", p, &r)
	return r, err
}
func (c *Client) DeleteCookies(ctx context.Context, p CookieQuery) (CookieResult, error) {
	var r CookieResult
	err := c.Call(ctx, "storage.deleteCookies", p, &r)
	return r, err
}
