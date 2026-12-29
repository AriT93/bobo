package web

import (
	"errors"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

type Upload struct {
	ipc.File
	Data []byte
}

type chosenFile struct {
	name  string
	value idl.Any
}

func (n *node) ShowPicker() error {
	readonly := n.n.Is(atom.Input) && inputTypeMode(inputType(n.n)) == "value" && inputType(n.n) != "color" && inputType(n.n) != "range" && n.has("readonly")
	if disabled(n.n) || readonly {
		return idl.NewDOMException("InvalidStateError", "the input is not mutable")
	}
	if n.n.Is(atom.Select) {
		rendered, err := n.w.view().CheckVisibility(n.n, false, false)
		if err != nil {
			return err
		}
		if !rendered {
			return idl.NewDOMException("NotSupportedError", "the select is not being rendered")
		}
	}
	if parent := n.w.frame.parent; parent != nil && parent.Origin() != n.w.Origin() && !(n.n.Is(atom.Input) && (inputType(n.n) == "file" || inputType(n.n) == "color")) {
		return idl.NewDOMException("SecurityError", "the picker cannot be shown from a cross-origin frame")
	}
	if !n.w.hasTransientActivation() {
		return idl.NewDOMException("NotAllowedError", "transient user activation is required")
	}
	n.w.consumeTransientActivation()
	return nil
}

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

func (n *node) selectedFiles() []chosenFile {
	s := stateOf(n.n)
	if s == nil || s.fileList == nil {
		if s == nil {
			return nil
		}
		return s.files
	}
	list, err := bind.ToAny(nil)(&bind.Ctx{Realm: n.w.rl}, s.fileList)
	if err != nil {
		return s.files
	}
	array, err := n.w.call("blob", "listValues", list)
	if err != nil {
		return s.files
	}
	length, err := n.w.rl.Get(array, "length")
	if err != nil {
		return s.files
	}
	size, _ := length.Float()
	files := make([]chosenFile, 0, int(size))
	for i := range int(size) {
		file, err := n.w.rl.Get(array, i)
		if err != nil {
			return s.files
		}
		name, err := n.w.rl.Get(file, "name")
		if err != nil {
			return s.files
		}
		filename, err := n.w.rl.ToString(name)
		if err != nil {
			return s.files
		}
		value, err := bind.Any(&bind.Ctx{Realm: n.w.rl}, file)
		if err != nil {
			return s.files
		}
		files = append(files, chosenFile{name: filename, value: value})
	}
	return files
}

// SetFiles assigns a FileList to a file input without firing user interaction
// events. The script-visible File objects remain the selected file objects.
func (n *node) SetFiles(value idl.Any) error {
	if inputType(n.n) != "file" {
		return nil
	}
	if value == nil {
		return nil
	}
	jsValue, err := bind.ToAny(nil)(&bind.Ctx{Realm: n.w.rl}, value)
	if err != nil {
		return err
	}
	array, err := n.w.call("blob", "listValues", jsValue)
	if err != nil {
		return err
	}
	length, err := n.w.rl.Get(array, "length")
	if err != nil {
		return err
	}
	size, _ := length.Float()
	files := make([]chosenFile, 0, int(size))
	for i := range int(size) {
		file, err := n.w.rl.Get(array, i)
		if err != nil {
			return err
		}
		isFile, err := n.w.call("blob", "isFile", file)
		if err != nil {
			return err
		}
		if !n.w.rt.ToBool(isFile) {
			return js.TypeErrorf("files must contain File objects")
		}
		name, err := n.w.rl.Get(file, "name")
		if err != nil {
			return err
		}
		filename, err := n.w.rl.ToString(name)
		if err != nil {
			return err
		}
		fileValue, err := bind.Any(&bind.Ctx{Realm: n.w.rl}, file)
		if err != nil {
			return err
		}
		files = append(files, chosenFile{name: filename, value: fileValue})
	}
	s := n.state()
	s.files, s.fileList = files, value
	n.n.Changed()
	return nil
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
