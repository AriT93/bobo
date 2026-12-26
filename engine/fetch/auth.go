package fetch

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

// AuthFunc supplies credentials for a single challenge. The client does
// not retain them across requests. It asks again after a rejected password
// only when Config.AuthAttempts allows it.
type AuthFunc func(ctx context.Context, origin, realm, scheme string) (username, password string, ok bool)

type attemptKey struct{}

// AuthAttempt is the number of rejected answers before the current call of
// an AuthFunc on this hop.
func AuthAttempt(ctx context.Context) int {
	n, _ := ctx.Value(attemptKey{}).(int)
	return n
}

func challenge(raw string) (string, map[string]string) {
	scheme, rest, _ := strings.Cut(strings.TrimSpace(raw), " ")
	params := make(map[string]string)
	for rest != "" {
		key, value, ok := strings.Cut(strings.TrimLeft(rest, " \t,"), "=")
		if !ok {
			return "", nil
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if !token(key) {
			return "", nil
		}
		if tail, quoted := strings.CutPrefix(value, "\""); quoted {
			var b strings.Builder
			for len(tail) > 0 && tail[0] != '"' {
				if tail[0] == '\\' && len(tail) > 1 {
					tail = tail[1:]
				}
				b.WriteByte(tail[0])
				tail = tail[1:]
			}
			if tail == "" {
				return "", nil
			}
			params[key] = b.String()
			rest = strings.TrimSpace(tail[1:])
			if rest != "" && rest[0] != ',' {
				return "", nil
			}
		} else {
			value, rest, _ = strings.Cut(value, ",")
			params[key] = strings.TrimSpace(value)
		}
	}
	return strings.ToLower(scheme), params
}

func (c *Client) authorization(ctx context.Context, r *Request, res *Response) string {
	if c.config.Authenticate == nil || !r.credentials() || r.Mode == CORS && !r.sameOrigin() {
		return ""
	}
	for _, kind := range []string{"digest", "basic"} {
		for _, raw := range res.Header.Values("WWW-Authenticate") {
			scheme, p := challenge(raw)
			realm, ok := p["realm"]
			if !ok || scheme != kind {
				continue
			}
			user, password, ok := c.config.Authenticate(ctx, r.URL.Origin(), realm, scheme)
			if !ok {
				return ""
			}
			if scheme == "basic" {
				if strings.Contains(user, ":") {
					return ""
				}
				return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))
			}
			return digest(r, user, password, p)
		}
	}
	return ""
}

func quote(s string) string {
	return "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"").Replace(s) + "\""
}

func digest(r *Request, user, password string, p map[string]string) string {
	nonce := p["nonce"]
	if nonce == "" || strings.EqualFold(p["userhash"], "true") {
		return ""
	}
	algorithm := strings.ToUpper(p["algorithm"])
	if algorithm == "" {
		algorithm = "MD5"
	}
	base, session := strings.CutSuffix(algorithm, "-SESS")
	hash := func(value string) string {
		switch base {
		case "MD5":
			return fmt.Sprintf("%x", md5.Sum([]byte(value)))
		case "SHA-256":
			return fmt.Sprintf("%x", sha256.Sum256([]byte(value)))
		case "SHA-512-256":
			return fmt.Sprintf("%x", sha512.Sum512_256([]byte(value)))
		}
		return ""
	}
	uri, err := r.URL.NetURL()
	if err != nil {
		return ""
	}
	target := uri.RequestURI()
	a1 := hash(user + ":" + p["realm"] + ":" + password)
	if a1 == "" {
		return ""
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return ""
	}
	client := hex.EncodeToString(random[:])
	if session {
		a1 = hash(a1 + ":" + nonce + ":" + client)
	}
	a2 := hash(r.Method + ":" + target)
	fields := "Digest username=" + quote(user) + ", realm=" + quote(p["realm"]) + ", nonce=" + quote(nonce) + ", uri=" + quote(target) + ", algorithm=" + algorithm
	if opaque, ok := p["opaque"]; ok {
		fields += ", opaque=" + quote(opaque)
	}
	input := a1 + ":" + nonce + ":"
	if qop, ok := p["qop"]; ok {
		if !tokens([]string{qop}, true)["auth"] {
			return ""
		}
		fields += ", qop=auth, nc=00000001, cnonce=" + quote(client)
		input += "00000001:" + client + ":auth:"
	} else if session {
		fields += ", cnonce=" + quote(client)
	}
	return fields + ", response=" + quote(hash(input+a2))
}
