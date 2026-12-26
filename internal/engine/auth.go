package engine

import "context"

// AuthChallenge describes an HTTP authentication challenge (401 or 407).
type AuthChallenge struct {
	TabID uint64
	// Origin is the challenger's origin, e.g. "https://example.com:8443".
	Origin string
	// Realm is the server-supplied realm. It is untrusted text.
	Realm string
	// Scheme is "basic", "digest", ...
	Scheme string
	// Proxy is true when a proxy, not the origin server, asked.
	Proxy bool
	// Retry is true when credentials already given for this request were
	// rejected, so the caller should not offer the same ones again.
	Retry bool
}

// AuthResponse answers an AuthChallenge. Cancel refuses the challenge; the
// page then shows the server's 401 response.
type AuthResponse struct {
	Username string
	Password string
	Cancel   bool
}

// AuthHandler is asked for credentials. It may block (to prompt the user)
// until ctx ends. Implementations must not log the response.
type AuthHandler func(ctx context.Context, c AuthChallenge) AuthResponse
