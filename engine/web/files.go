package web

import (
	"errors"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

type Upload struct {
	ipc.File
	Data []byte
}

type chosenFile struct {
	name  string
	value idl.Any
}

func (n *node) ShowPicker() error { return nil }

func (n *node) Files() idl.Any {
	if inputType(n.n) != "file" {
		return nil
	}
	s := n.state()
	if s.fileList == nil {
		values := make([]js.Value, len(s.files))
		for i, f := range s.files {
			v, err := bind.ToAny(nil)(&bind.Ctx{Realm: n.w.rl}, f.value)
			if err != nil {
				return nil
			}
			values[i] = v
		}
		array, err := n.w.rl.NewArray(values...)
		if err != nil {
			return nil
		}
		list, err := n.w.call("blob", "list", array)
		if err != nil {
			return nil
		}
		s.fileList, _ = bind.Any(&bind.Ctx{Realm: n.w.rl}, list)
	}
	return s.fileList
}

// SetFiles runs in the document's loop. Only the host supplies bytes.
func (p *Page) SetFiles(selector string, uploads []Upload) error {
	w := p.w
	el, err := w.doc.QuerySelector(selector)
	bad := errors.New("file input changed")
	if err != nil || el == nil {
		return bad
	}
	n := el.(based).base()
	if inputType(n.n) != "file" || disabled(n.n) || n.has("webkitdirectory") || len(uploads) > 1 && !n.has("multiple") {
		return bad
	}
	files := make([]chosenFile, len(uploads))
	for i, u := range uploads {
		data, err := newBytes(w.rl, u.Data)
		if err != nil {
			return err
		}
		name, err := w.rl.NewString(u.Name)
		if err != nil {
			return err
		}
		kind, err := w.rl.NewString(u.Type)
		if err != nil {
			return err
		}
		v, err := w.call("blob", "file", data, kind, name, js.Number(float64(u.Modified)))
		if err != nil {
			return err
		}
		file, err := bind.Any(&bind.Ctx{Realm: w.rl}, v)
		if err != nil {
			return err
		}
		files[i] = chosenFile{u.Name, file}
	}
	s := n.state()
	s.files, s.fileList = files, nil
	n.n.Changed()
	w.fire(n.n, "input", true, false)
	w.fire(n.n, "change", true, false)
	return nil
}
