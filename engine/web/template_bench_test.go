package web

import (
	"strings"
	"testing"
)

func BenchmarkTemplateDeepPage(b *testing.B) {
	var markup strings.Builder
	markup.Grow(64 << 10)
	markup.WriteString(`<template>`)
	for range 100 {
		markup.WriteString(`<div>`)
		for range 49 {
			markup.WriteString(`<span></span>`)
		}
	}
	for range 100 {
		markup.WriteString(`</div>`)
	}
	markup.WriteString(`</template>`)
	source := markup.String()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		h := &host{}
		p := open(b, h, source, options_{heavy: true})
		p.settle()
	}
}
