//go:build reference && cgo

package jsrt

import "testing"

func BenchmarkReference(b *testing.B) { benchmarkReference(b) }
