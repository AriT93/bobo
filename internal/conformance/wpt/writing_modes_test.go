package wpt

import (
	"slices"
	"testing"

	"github.com/AriT93/bobo/internal/conformance"
)

func TestWritingModesUsePageHarness(t *testing.T) {
	for _, suite := range layoutSuites {
		for _, dir := range suite.dirs {
			if dir == "css/css-writing-modes" {
				t.Fatal("writing modes has no checkLayout tests")
			}
		}
	}
	for _, suite := range StyleSuites {
		if suite.dir == "css/css-writing-modes" {
			if !slices.Contains(conformance.WPTStyles.Paths, suite.dir) {
				t.Fatal("writing modes directory is missing from the page checkout")
			}
			return
		}
	}
	t.Fatal("writing modes testharness files are not routed to the page runner")
}
