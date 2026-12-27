// A separate module, so that the JavaScript engine stays out of bobo's go.mod
// until the engine itself needs it.
module github.com/AriT93/bobo/internal/conformance/quickjs

go 1.26.0

require (
	github.com/AriT93/bobo v0.0.0
	modernc.org/libc v1.83.0
	modernc.org/libquickjs v0.16.0
)

require (
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	golang.org/x/sys v0.51.0 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.13.1 // indirect
)

replace github.com/AriT93/bobo => ../../..
