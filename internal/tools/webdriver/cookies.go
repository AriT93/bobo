package main

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
)

var sites = map[string]http.SameSite{"Strict": http.SameSiteStrictMode, "Lax": http.SameSiteLaxMode, "None": http.SameSiteNoneMode}

func cookie(a object) (*http.Cookie, error) {
	data, ok := a["cookie"].(object)
	if !ok {
		return nil, invalid
	}
	c := &http.Cookie{Path: "/"}
	for k, dest := range map[string]*string{"name": &c.Name, "value": &c.Value, "domain": &c.Domain, "path": &c.Path} {
		v, present := data[k]
		if !present && (k == "domain" || k == "path") {
			continue
		}
		*dest, ok = v.(string)
		if !ok {
			return nil, invalid
		}
	}
	for k, dest := range map[string]*bool{"secure": &c.Secure, "httpOnly": &c.HttpOnly} {
		if v, present := data[k]; present {
			*dest, ok = v.(bool)
			if !ok {
				return nil, invalid
			}
		}
	}
	if v, present := data["sameSite"]; present {
		site, ok := v.(string)
		if !ok || sites[site] == 0 {
			return nil, invalid
		}
		c.SameSite = sites[site]
	}
	if v, present := data["expiry"]; present {
		n, ok := v.(float64)
		if !ok || n < 0 || n > 9007199254740991 || n != float64(int64(n)) {
			return nil, invalid
		}
		c.Expires = time.Unix(min(int64(n), 253402300799), 0).UTC()
	}
	if c.Valid() != nil {
		return nil, invalid
	}
	return c, nil
}

func (w *window) cookies(ctx context.Context, method, name string, args object) (any, error) {
	name, err := url.PathUnescape(name)
	if err != nil {
		return nil, invalid
	}
	a := ipc.Cookies{Document: w.document()}
	switch method {
	case "POST":
		a.Add, err = cookie(args)
		if err != nil {
			return nil, err
		}
	case "DELETE":
		a.Delete = &name
	}
	r, err := w.page.Cookies(ctx, a)
	if err != nil {
		return nil, err
	}
	if r.Rejected {
		return nil, fault("invalid cookie domain")
	}
	if method != "GET" {
		return nil, nil
	}
	result := []object{}
	for _, c := range r.Cookies {
		item := object{"name": c.Name, "value": c.Value, "path": c.Path, "domain": c.Domain, "secure": c.Secure, "httpOnly": c.HttpOnly}
		if !c.Expires.IsZero() {
			item["expiry"] = c.Expires.Unix()
		}
		for site, mode := range sites {
			if c.SameSite == mode {
				item["sameSite"] = site
			}
		}
		if name == c.Name && name != "" {
			return item, nil
		}
		result = append(result, item)
	}
	if name != "" {
		return nil, fault("no such cookie")
	}
	return result, nil
}
