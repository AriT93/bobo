package browser

import (
	"context"
	"runtime"
	"strings"
	"time"

	cdpbrowser "github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
)

// Sign-in pages compare the user agent with the client hints
// (navigator.userAgentData and Sec-CH-UA). The --user-agent flag changes
// only the string, so its Chrome version can disagree with the hints, and
// Chrome Headless Shell reports a HeadlessChrome brand. clientHints builds
// an override that keeps both in line with the real browser version and
// never says Headless.
func clientHints(ctx context.Context) *emulation.SetUserAgentOverrideParams {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	v, err := chromedp.CallBrowser(ctx, cdpbrowser.GetVersion, cdp.Empty{})
	if err != nil {
		return nil
	}
	_, full, _ := strings.Cut(v.Product, "/") // "HeadlessChrome/158.0.8127.108"
	major, _, _ := strings.Cut(full, ".")
	if major == "" {
		return nil
	}
	type brand struct{ Brand, Version string }
	brands, err := chromedp.Run(ctx, chromedp.Evaluate[[]brand](`(navigator.userAgentData && navigator.userAgentData.brands) || []`))
	if err != nil || len(brands) == 0 {
		brands = []brand{{"Chromium", major}, {"Google Chrome", major}, {"Not.A/Brand", "24"}}
	}
	md := &emulation.UserAgentMetadata{Platform: "Linux", Architecture: "x86", Bitness: "64"}
	if runtime.GOOS == "darwin" {
		md.Platform = "macOS"
	}
	if runtime.GOARCH == "arm64" {
		md.Architecture = "arm"
	}
	for _, br := range brands {
		name, ver, fullVer := br.Brand, br.Version, br.Version+".0.0.0"
		if strings.Contains(strings.ToLower(name), "headless") {
			name = "Google Chrome"
		}
		if ver == major {
			fullVer = full
		}
		md.Brands = append(md.Brands, &emulation.UserAgentBrandVersion{Brand: name, Version: ver})
		md.FullVersionList = append(md.FullVersionList, &emulation.UserAgentBrandVersion{Brand: name, Version: fullVer})
	}
	ua := strings.Replace(DefaultUserAgent(), "Chrome/140.0.0.0", "Chrome/"+major+".0.0.0", 1)
	return &emulation.SetUserAgentOverrideParams{UserAgent: ua, UserAgentMetadata: md}
}

// applyClientHints sets the override on this tab. Errors are ignored: the
// tab then keeps the --user-agent string.
func (b *Browser) applyClientHints(p *emulation.SetUserAgentOverrideParams) {
	if p == nil {
		return
	}
	ctx, cancel := context.WithTimeout(b.tab, 5*time.Second)
	defer cancel()
	_, _ = chromedp.Call(ctx, emulation.SetUserAgentOverride, *p)
}
