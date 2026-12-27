package bidi

import (
	"context"
	"encoding/json"
)

type Session struct {
	SessionID    string         `json:"sessionId"`
	Capabilities map[string]any `json:"capabilities"`
}
type Subscription struct {
	Events       []string `json:"events"`
	Contexts     []string `json:"contexts,omitempty"`
	UserContexts []string `json:"userContexts,omitempty"`
}

func (c *Client) New(ctx context.Context, capabilities map[string]any) (Session, error) {
	var r Session
	err := c.Call(ctx, "session.new", struct {
		Value map[string]any `json:"capabilities"`
	}{capabilities}, &r)
	return r, err
}
func (c *Client) End(ctx context.Context) error {
	return c.Call(ctx, "session.end", nil, nil)
}
func (c *Client) Subscribe(ctx context.Context, p Subscription) (string, error) {
	var r struct {
		Value string `json:"subscription"`
	}
	err := c.Call(ctx, "session.subscribe", p, &r)
	return r.Value, err
}
func (c *Client) Unsubscribe(ctx context.Context, subscriptions []string) error {
	return c.Call(ctx, "session.unsubscribe", struct {
		Value []string `json:"subscriptions"`
	}{subscriptions}, nil)
}

type ContextInfo struct {
	Context        string        `json:"context"`
	URL            string        `json:"url"`
	Parent         string        `json:"parent"`
	Children       []ContextInfo `json:"children"`
	OriginalOpener string        `json:"originalOpener"`
	UserContext    string        `json:"userContext"`
	ClientWindow   string        `json:"clientWindow"`
}
type Tree struct {
	Root     string `json:"root,omitempty"`
	MaxDepth *int   `json:"maxDepth,omitempty"`
}
type CreateOptions struct {
	Type             string `json:"type"`
	ReferenceContext string `json:"referenceContext,omitempty"`
	Background       bool   `json:"background,omitempty"`
	UserContext      string `json:"userContext,omitempty"`
}
type NavigateOptions struct {
	Context string `json:"context"`
	URL     string `json:"url"`
	Wait    string `json:"wait,omitempty"`
}
type ReloadOptions struct {
	Context     string `json:"context"`
	IgnoreCache bool   `json:"ignoreCache,omitempty"`
	Wait        string `json:"wait,omitempty"`
}
type Navigation struct {
	Navigation string `json:"navigation"`
	URL        string `json:"url"`
}
type NavigationEvent struct {
	Navigation
	Context   string `json:"context"`
	Timestamp int64  `json:"timestamp"`
}
type HistoryEvent struct {
	Context string `json:"context"`
	URL     string `json:"url"`
}
type PromptEvent struct {
	Context      string `json:"context"`
	Type         string `json:"type"`
	Message      string `json:"message"`
	Handler      string `json:"handler"`
	DefaultValue string `json:"defaultValue"`
}
type Prompt struct {
	Context  string `json:"context"`
	Accept   *bool  `json:"accept,omitempty"`
	UserText string `json:"userText,omitempty"`
}
type Screenshot struct {
	Context string       `json:"context"`
	Origin  string       `json:"origin,omitempty"`
	Format  *ImageFormat `json:"format,omitempty"`
	Clip    *Clip        `json:"clip,omitempty"`
}
type ImageFormat struct {
	Type    string   `json:"type"`
	Quality *float64 `json:"quality,omitempty"`
}
type Clip struct {
	Type    string       `json:"type"`
	X       float64      `json:"x,omitempty"`
	Y       float64      `json:"y,omitempty"`
	Width   float64      `json:"width,omitempty"`
	Height  float64      `json:"height,omitempty"`
	Element *RemoteValue `json:"element,omitempty"`
}

const (
	Load                = "browsingContext.load"
	DOMContentLoaded    = "browsingContext.domContentLoaded"
	NavigationStarted   = "browsingContext.navigationStarted"
	NavigationCommitted = "browsingContext.navigationCommitted"
	NavigationFailed    = "browsingContext.navigationFailed"
	NavigationAborted   = "browsingContext.navigationAborted"
	HistoryUpdated      = "browsingContext.historyUpdated"
	ContextCreated      = "browsingContext.contextCreated"
	ContextDestroyed    = "browsingContext.contextDestroyed"
	UserPromptOpened    = "browsingContext.userPromptOpened"
)

func (e Event) Decode(out any) error { return json.Unmarshal(e.Params, out) }
func (c *Client) Navigate(ctx context.Context, p NavigateOptions) (Navigation, error) {
	var r Navigation
	err := c.Call(ctx, "browsingContext.navigate", p, &r)
	return r, err
}
func (c *Client) Create(ctx context.Context, p CreateOptions) (string, error) {
	var r struct {
		Value string `json:"context"`
	}
	err := c.Call(ctx, "browsingContext.create", p, &r)
	return r.Value, err
}
func (c *Client) GetTree(ctx context.Context, p Tree) ([]ContextInfo, error) {
	var r struct {
		Value []ContextInfo `json:"contexts"`
	}
	err := c.Call(ctx, "browsingContext.getTree", p, &r)
	return r.Value, err
}
func (c *Client) Reload(ctx context.Context, p ReloadOptions) (Navigation, error) {
	var r Navigation
	err := c.Call(ctx, "browsingContext.reload", p, &r)
	return r, err
}
func (c *Client) CaptureScreenshot(ctx context.Context, p Screenshot) ([]byte, error) {
	var r struct {
		Value []byte `json:"data"`
	}
	err := c.Call(ctx, "browsingContext.captureScreenshot", p, &r)
	return r.Value, err
}
func (c *Client) HandleUserPrompt(ctx context.Context, p Prompt) error {
	return c.Call(ctx, "browsingContext.handleUserPrompt", p, nil)
}
func (c *Client) CloseContext(ctx context.Context, id string, prompt bool) error {
	return c.Call(ctx, "browsingContext.close", struct {
		Context string `json:"context"`
		Prompt  bool   `json:"promptUnload"`
	}{id, prompt}, nil)
}

type UserContext struct {
	ID string `json:"userContext"`
}

func (c *Client) CreateUserContext(ctx context.Context) (string, error) {
	var r struct {
		Value string `json:"userContext"`
	}
	err := c.Call(ctx, "browser.createUserContext", nil, &r)
	return r.Value, err
}
func (c *Client) GetUserContexts(ctx context.Context) ([]UserContext, error) {
	var r struct {
		Value []UserContext `json:"userContexts"`
	}
	err := c.Call(ctx, "browser.getUserContexts", nil, &r)
	return r.Value, err
}
func (c *Client) RemoveUserContext(ctx context.Context, userContext string) error {
	return c.Call(ctx, "browser.removeUserContext", struct {
		Value string `json:"userContext"`
	}{userContext}, nil)
}

type UserAgentOverride struct {
	UserAgent    *string  `json:"userAgent"`
	Contexts     []string `json:"contexts,omitempty"`
	UserContexts []string `json:"userContexts,omitempty"`
}

func (c *Client) SetUserAgentOverride(ctx context.Context, p UserAgentOverride) error {
	return c.Call(ctx, "emulation.setUserAgentOverride", p, nil)
}
