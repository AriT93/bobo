// A separate module, so that goja stays out of bobo's go.mod.
module github.com/AriT93/bobo/internal/conformance/goja

go 1.26.0

require (
	github.com/AriT93/bobo v0.0.0
	github.com/dop251/goja v0.0.0-20261226180733-aa887c09d6ec
)

require (
	github.com/dlclark/regexp2/v2 v2.11.0 // indirect
	github.com/go-sourcemap/sourcemap v2.1.3+incompatible // indirect
	github.com/google/pprof v0.0.0-20230207041349-798e818bf904 // indirect
	golang.org/x/text v0.45.0 // indirect
)

replace github.com/AriT93/bobo => ../../..
