package browser

import (
	"context"
	"encoding/base64"
	"errors"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"

	"github.com/AriT93/bobo/internal/images"
)

// RasterizeSVG uses a disposable browser context in the existing Chrome.
// Image mode prevents SVG scripts and external references even before CSP
// and interception. The only navigation is a self-contained data document.
func (b *Browser) RasterizeSVG(ctx context.Context, data []byte) ([]byte, error) {
	w, h, ok := images.SVGSize(data)
	if !ok {
		return nil, errors.New("invalid or oversized SVG")
	}
	parent, stop := context.WithTimeout(b.tab, 5*time.Second)
	defer stop()
	cancel := context.AfterFunc(ctx, stop)
	defer cancel()
	tab, closeTab := chromedp.NewContext(parent, chromedp.WithNewBrowserContext())
	defer closeTab()
	if _, err := chromedp.Run(tab, chromedp.Evaluate[chromedp.Void]("0")); err != nil {
		return nil, err
	}
	chromedp.Listen(tab, func(event any) {
		if e, ok := event.(*fetch.EventRequestPaused); ok {
			go func() {
				_, _ = chromedp.Call(tab, fetch.FailRequest, fetch.FailRequestParams{RequestID: e.RequestID, ErrorReason: network.ErrorReasonBlockedByClient})
			}()
		}
	})
	if _, err := chromedp.Call(tab, fetch.Enable, fetch.EnableParams{}); err != nil {
		return nil, err
	}
	if _, err := chromedp.Call(tab, emulation.SetScriptExecutionDisabled, emulation.SetScriptExecutionDisabledParams{Value: true}); err != nil {
		return nil, err
	}
	if _, err := chromedp.Call(tab, emulation.SetDeviceMetricsOverride, emulation.SetDeviceMetricsOverrideParams{Width: int64(w), Height: int64(h), DeviceScaleFactor: 1}); err != nil {
		return nil, err
	}
	html := `<!doctype html><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'"><style>body{margin:0;background:white}img{display:block;width:100vw;height:100vh;object-fit:contain}</style><img src="data:image/svg+xml;base64,` + base64.StdEncoding.EncodeToString(data) + `">`
	if _, err := chromedp.Run(tab, chromedp.Navigate("data:text/html;base64,"+base64.StdEncoding.EncodeToString([]byte(html)))); err != nil {
		return nil, err
	}
	result, err := chromedp.Call(tab, page.CaptureScreenshot, page.CaptureScreenshotParams{Format: page.CaptureScreenshotFormatPng})
	if err != nil {
		return nil, err
	}
	return result.Data, nil
}
