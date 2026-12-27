package web

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"io"
	"runtime"
	"sync/atomic"

	"github.com/AriT93/bobo/engine/js"
)

const (
	// maxCodecs bounds the streams of a page that compress or decompress at
	// one time. Each keeps buffers that the memory of the page does not count.
	maxCodecs = 64
	// inflateChunk is the size of the chunks of decompressed data.
	inflateChunk = 64 << 10
)

// maxInflated bounds what one DecompressionStream gives, against bombs. Tests
// lower it.
var maxInflated = 256 << 20

var codecClass = &js.Class{Name: "CodecHandle"}

var (
	errCorrupt = errors.New("the compressed data is not valid")
	errBomb    = errors.New("the decompressed data is too large")
)

// codec is the state of a CompressionStream or DecompressionStream.
type codec struct {
	format   string
	compress bool
	w        io.WriteCloser // of a compressor
	out      bytes.Buffer
	in       *inflater // of a decompressor
	done     bool
	release  func()
}

// inflater decompresses on its own goroutine, which the readers of the
// standard library need: they ask for input when they want it. The page and the
// goroutine take turns, so only one of them runs.
type inflater struct {
	ask   chan inflate // the page wants the next part
	reply chan inflated
	quit  chan struct{}

	// Of the goroutine only.
	data []byte
	end  bool
}

type inflate struct {
	data []byte
	end  bool // no more data follows
}

type inflated struct {
	data []byte // output, or nil when the input is used up
	err  error
}

var errQuit = errors.New("closed")

// more waits for input and tells the page that the last part is used up.
func (f *inflater) more() error {
	for len(f.data) == 0 {
		if f.end {
			return io.EOF
		}
		if !f.send(inflated{}) || !f.receive() {
			return errQuit
		}
	}
	return nil
}

func (f *inflater) send(v inflated) bool {
	select {
	case f.reply <- v:
		return true
	case <-f.quit:
		return false
	}
}

func (f *inflater) receive() bool {
	select {
	case m := <-f.ask:
		f.data, f.end = append(f.data, m.data...), f.end || m.end
		return true
	case <-f.quit:
		return false
	}
}

func (f *inflater) Read(p []byte) (int, error) {
	if err := f.more(); err != nil {
		return 0, err
	}
	n := copy(p, f.data)
	f.data = f.data[n:]
	return n, nil
}

// ReadByte keeps the readers from reading past the end of the data.
func (f *inflater) ReadByte() (byte, error) {
	if err := f.more(); err != nil {
		return 0, err
	}
	b := f.data[0]
	f.data = f.data[1:]
	return b, nil
}

func (f *inflater) run(format string) {
	if !f.receive() {
		return
	}
	var r io.Reader
	var err error
	switch format {
	case "gzip":
		var z *gzip.Reader
		if z, err = gzip.NewReader(f); err == nil {
			z.Multistream(false)
			r = z
		}
	case "deflate":
		r, err = zlib.NewReader(f)
	default:
		r = flate.NewReader(f)
	}
	total := 0
	buf := make([]byte, inflateChunk)
	for err == nil {
		var n int
		n, err = r.Read(buf)
		if total += n; total > maxInflated {
			f.send(inflated{err: errBomb})
			return
		}
		if n > 0 && !(f.send(inflated{data: bytes.Clone(buf[:n])}) && f.receive()) {
			return
		}
	}
	if err != io.EOF {
		f.send(inflated{err: errCorrupt})
		return
	}
	// Nothing may follow the end.
	for {
		if len(f.data) > 0 {
			f.send(inflated{err: errCorrupt})
			return
		}
		if !f.send(inflated{}) || !f.receive() {
			return
		}
	}
}

func (c *codec) close() {
	if !c.done {
		c.done = true
		c.w, c.out, c.in = nil, bytes.Buffer{}, nil
		c.release()
	}
}

// step takes input and gives the next output, or nil when there is no more for
// this input. end says that the input ends here.
func (c *codec) step(data []byte, end bool) ([]byte, error) {
	if c.done {
		return nil, errors.New("the stream is closed")
	}
	if c.compress {
		if _, err := c.w.Write(data); err != nil {
			return nil, err
		}
		if end {
			if err := c.w.Close(); err != nil {
				return nil, err
			}
		}
		var out []byte
		if c.out.Len() > 0 {
			out = bytes.Clone(c.out.Bytes())
			c.out.Reset()
		}
		if end {
			c.close()
		}
		return out, nil
	}
	c.in.ask <- inflate{data, end}
	v := <-c.in.reply
	if v.err != nil {
		c.close()
		return nil, v.err
	}
	if v.data == nil && end {
		// The goroutine wants input after the end: it did not reach the end of
		// the compressed data, or it has and waits.
		c.close()
	}
	return v.data, nil
}

func (n *natives) codecs() {
	w := n.w
	live := new(atomic.Int32)
	// codec(format, compress) gives a handle.
	n.add("codec", 2, func(c *js.Call) (js.Value, error) {
		format, err := str0(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		if live.Load() >= maxCodecs {
			return js.Undefined, js.TypeErrorf("too many compression streams are open")
		}
		x := &codec{format: format, compress: w.rt.ToBool(c.Arg(1))}
		var quit chan struct{}
		if !x.compress {
			quit = make(chan struct{})
			x.in = &inflater{ask: make(chan inflate), reply: make(chan inflated), quit: quit}
			go x.in.run(format)
		} else {
			switch format {
			case "gzip":
				x.w = gzip.NewWriter(&x.out)
			case "deflate":
				x.w = zlib.NewWriter(&x.out)
			default:
				x.w, _ = flate.NewWriter(&x.out, flate.DefaultCompression)
			}
		}
		live.Add(1)
		var released atomic.Bool
		free := func() {
			if released.CompareAndSwap(false, true) {
				live.Add(-1)
				if quit != nil {
					close(quit)
				}
			}
		}
		x.release = free
		h, err := c.Realm.Wrap(codecClass, x)
		if err != nil {
			free()
			return js.Undefined, err
		}
		// A stream that the page drops ends with its handle.
		runtime.AddCleanup(x, func(f func()) { f() }, free)
		return h, nil
	})
	// code(handle, bytes, end) gives the next output or null.
	n.add("code", 3, func(c *js.Call) (js.Value, error) {
		o, _ := w.rt.Unwrap(c.Arg(0))
		x, ok := o.(*codec)
		if !ok {
			return js.Undefined, js.TypeErrorf("not a codec")
		}
		b, err := bytesArg(c, 1)
		if err != nil {
			return js.Undefined, err
		}
		out, err := x.step(b, w.rt.ToBool(c.Arg(2)))
		if err != nil {
			return js.Undefined, js.TypeErrorf("%s", err)
		}
		if out == nil {
			return js.Null, nil
		}
		return newBytes(c.Realm, out)
	})
	// discard(handle) frees what a canceled stream holds.
	n.add("discard", 1, func(c *js.Call) (js.Value, error) {
		o, _ := w.rt.Unwrap(c.Arg(0))
		if x, ok := o.(*codec); ok {
			x.close()
		}
		return js.Undefined, nil
	})
}
