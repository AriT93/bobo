package broker

import (
	"regexp"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
)

// The content types of the three encodings of a form, as engine/web writes
// them.
var formType = regexp.MustCompile(`^(application/x-www-form-urlencoded|text/plain|multipart/form-data; boundary=----BoboFormBoundary[0-9a-z]{1,32})$`)

// checkNavigation refuses what no honest process sends.
func checkNavigation(n ipc.Navigation) error {
	switch {
	case n.Method != "GET" && n.Method != "POST":
		return ipc.Violation("navigation method")
	case len(n.URL) > ipc.MaxNavigationURL || len(n.Body) > ipc.MaxNavigationBody:
		return ipc.Violation("navigation size")
	case n.Method == "GET" && (len(n.Body) > 0 || n.ContentType != ""):
		return ipc.Violation("navigation body")
	case n.Method == "POST" && !formType.MatchString(n.ContentType):
		return ipc.Violation("navigation content type")
	}
	return nil
}

// bucket bounds how often something happens: rate times each second after a
// burst. The zero value is for 20 after 100.
type bucket struct {
	rate, burst float64
	used        float64
	at          time.Time
}

func (b *bucket) take() bool {
	if b.burst == 0 {
		b.rate, b.burst = 20, 100
	}
	now := time.Now()
	if !b.at.IsZero() {
		b.used = max(b.used-now.Sub(b.at).Seconds()*b.rate, 0)
	}
	b.at = now
	if b.used >= b.burst {
		return false
	}
	b.used++
	return true
}
