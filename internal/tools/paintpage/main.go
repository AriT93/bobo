// paintpage is a developer preview of the engine's page painter.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"

	"github.com/AriT93/bobo/engine/html"
	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/paint"
	"github.com/AriT93/bobo/engine/paint/page"
)

func run() error {
	w, h := flag.Int("width", 800, "viewport width"), flag.Int("height", 600, "viewport height")
	out := flag.String("output", "page.png", "output PNG")
	flag.Parse()
	if flag.NArg() != 1 || *w < 1 || *h < 1 {
		return errors.New("usage: paintpage [-width px] [-height px] [-output file.png] input.html")
	}
	f, err := os.Open(flag.Arg(0))
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4<<20+1))
	if err != nil {
		return err
	}
	if len(data) > 4<<20 {
		return errors.New("paintpage: HTML exceeds 4 MiB")
	}
	doc, err := html.Parse(bytes.NewReader(data), html.Options{})
	if err != nil {
		return err
	}
	v := layout.NewView(doc, layout.Options{Width: float64(*w), Height: float64(*h), Scripting: false})
	list, err := v.DisplayList()
	if err != nil {
		return err
	}
	s, err := paint.NewSurface(*w, *h, paint.Limits{})
	if err != nil {
		return err
	}
	if err := page.Draw(context.Background(), s, list); err != nil {
		return err
	}
	pixels := image.NewRGBA(image.Rect(0, 0, *w, *h))
	copy(pixels.Pix, s.Pixels())
	output, err := os.Create(*out)
	if err != nil {
		return err
	}
	if err := png.Encode(output, pixels); err != nil {
		output.Close()
		return err
	}
	return output.Close()
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
