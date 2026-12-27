// Package zoo implements the interfaces of zoo.idl. Like a DOM it knows nothing
// of JavaScript.
package zoo

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/webidl/idl"
	"github.com/AriT93/bobo/engine/webidl/testdata/zoo/api"
)

// Animal implements api.Animal.
type Animal struct {
	self      api.Animal // the most derived object
	name      string
	label     string
	parent    *Animal
	children  []*Animal
	tags      *Tags
	mood      api.Mood
	onfeed    api.Handler
	data      idl.Any
	chooser   api.Chooser
	traits    []string
	ready     idl.Promise[idl.Undefined]
	listeners map[string][]api.Listener
	Speed     uint8
	Turn      int16
}

// NewAnimal makes an animal.
func NewAnimal(name string) *Animal {
	a := &Animal{name: name, tags: &Tags{}, data: idl.Undefined{}, traits: []string{"a", "b"}, listeners: map[string][]api.Listener{}}
	a.self = a
	return a
}

type node interface{ base() *Animal }

func (a *Animal) base() *Animal { return a }

func (a *Animal) root() *Animal {
	for a.parent != nil {
		a = a.parent
	}
	return a
}

// TraceJS reports what lives as long as the animal: its whole tree and its
// tags.
func (a *Animal) TraceJS(t idl.Trace) {
	t.Group(a.root())
	t.Keep(a.tags)
}

// keep keeps the tree of an animal, which may have no wrapper itself.
func keep(t idl.Trace, a api.Animal) { t.Keep(a.(node).base().root()) }

func (a *Animal) IDLName() string                    { return "Animal" }
func (a *Animal) String() string                     { return "animal " + a.name }
func (a *Animal) Name() string                       { return a.name }
func (a *Animal) SetName(v string) error             { a.name = v; return nil }
func (a *Animal) Label() string                      { return a.label }
func (a *Animal) SetLabel(v string) error            { a.label = v; return nil }
func (a *Animal) Tags() api.Tags                     { return a.tags }
func (a *Animal) Style() api.Tags                    { return a.tags }
func (a *Animal) Age() int32                         { return 3 }
func (a *Animal) Trusted() bool                      { return true }
func (a *Animal) Mood() api.Mood                     { return a.mood }
func (a *Animal) SetMood(v api.Mood) error           { a.mood = v; return nil }
func (a *Animal) Onfeed() api.Handler                { return a.onfeed }
func (a *Animal) SetOnfeed(v api.Handler) error      { a.onfeed = v; return nil }
func (a *Animal) Data() idl.Any                      { return a.data }
func (a *Animal) SetData(v idl.Any) error            { a.data = v; return nil }
func (a *Animal) Chooser() api.Chooser               { return a.chooser }
func (a *Animal) SetChooser(v api.Chooser) error     { a.chooser = v; return nil }
func (a *Animal) Traits() []string                   { return a.traits }
func (a *Animal) Ready() *idl.Promise[idl.Undefined] { return &a.ready }
func (a *Animal) Legs() uint8                        { return 4 }
func (a *Animal) WindowOnly() error                  { return nil }
func (a *Animal) WorkerOnly() error                  { return nil }
func (a *Animal) Crash() error                       { panic("host bug") }

func (a *Animal) Parent() api.Animal {
	if a.parent == nil {
		return nil
	}
	return a.parent.self
}

func (a *Animal) Clone(deep bool) (api.Animal, error) {
	return NewAnimal(fmt.Sprint(a.name, " ", deep)), nil
}

func (a *Animal) Append(child api.Animal) (api.Animal, error) {
	c := child.(node).base()
	for p := a; p != nil; p = p.parent {
		if p == c {
			return nil, idl.NewDOMException("HierarchyRequestError", "%s contains %s", c.name, a.name)
		}
	}
	if p := c.parent; p != nil {
		p.children = slices.DeleteFunc(p.children, func(x *Animal) bool { return x == c })
	}
	c.parent = a
	a.children = append(a.children, c)
	a.traits = append(a.traits, c.name)
	return child, nil
}

func (a *Animal) AddListener(t string, l api.Listener) error {
	if l != nil && !slices.Contains(a.listeners[t], l) {
		a.listeners[t] = append(a.listeners[t], l)
	}
	return nil
}

func (a *Animal) RemoveListener(t string, l api.Listener) error {
	a.listeners[t] = slices.DeleteFunc(slices.Clone(a.listeners[t]), func(x api.Listener) bool { return x == l })
	return nil
}

func (a *Animal) Feed(t string) error {
	if a.onfeed != nil {
		if _, err := a.onfeed.Call(a.self, a.self); err != nil {
			return err
		}
	}
	note := idl.Some(t)
	if t == "" {
		note = idl.Optional[string]{}
	}
	for _, l := range a.listeners[t] {
		if err := l.Call(a.self, a.self, note, 1, "two", nil); err != nil {
			return err
		}
	}
	return nil
}

func (a *Animal) Fail(name string) error {
	switch name {
	case "type":
		return idl.TypeErrorf("bad type")
	case "range":
		return &idl.Error{Kind: idl.RangeError, Message: "bad range"}
	case "plain":
		return errors.New("plain")
	}
	return idl.NewDOMException(name, "failed")
}

func (a *Animal) Run(speed uint8, turn int16) error {
	a.Speed, a.Turn = speed, turn
	return nil
}

// Dog implements api.Dog.
type Dog struct{ *Animal }

// NewDog makes a dog.
func NewDog() *Dog {
	d := &Dog{NewAnimal("dog")}
	d.self = d
	return d
}

func (d *Dog) IDLName() string        { return "Dog" }
func (d *Dog) Speak() (string, error) { return "woof", nil }
func (d *Dog) Speak2(n int32) (string, error) {
	return "long " + fmt.Sprint(n), nil
}
func (d *Dog) Speak3(s string, n int32) (string, error) {
	return fmt.Sprint("string ", s, " ", n), nil
}
func (d *Dog) Speak4(a api.Animal, rest ...idl.Any) (string, error) {
	return fmt.Sprint("animal ", a.Name(), " ", len(rest)), nil
}
func (d *Dog) Speak5(list []int32) (string, error) { return fmt.Sprint("list ", list), nil }
func (d *Dog) Speak6(api.Listener) (string, error) { return "listener", nil }
func (d *Dog) Speak7(n api.Nested, b bool) (string, error) {
	return fmt.Sprint("options ", n.Deep, " ", b), nil
}

// Tags implements api.Tags.
type Tags struct{ list []string }

func (t *Tags) IDLName() string { return "Tags" }
func (t *Tags) Length() uint32  { return uint32(len(t.list)) }
func (t *Tags) Value() string   { return strings.Join(t.list, " ") }
func (t *Tags) SetValue(v string) error {
	t.list = strings.Fields(v)
	return nil
}

func (t *Tags) Item(i uint32) (*string, error) {
	if i >= t.Length() {
		return nil, nil
	}
	return &t.list[i], nil
}

func (t *Tags) SetIndex(i uint32, v string) error {
	if i > t.Length() {
		return idl.NewDOMException("IndexSizeError", "no tag %d", i)
	}
	if i == t.Length() {
		t.list = append(t.list, "")
	}
	t.list[i] = v
	return nil
}

// Zoo implements api.Zoo.
type Zoo struct{ m idl.Map[string, api.Animal] }

func (z *Zoo) IDLName() string { return "Zoo" }
func (z *Zoo) Length() uint32  { return uint32(z.m.Len()) }

func (z *Zoo) Index(i uint32) (api.Animal, error) {
	a, _ := z.NamedItem(z.SupportedNames()[i])
	return a, nil
}

func (z *Zoo) NamedItem(name string) (api.Animal, error) {
	a, _ := z.m.Get(name)
	return a, nil
}

func (z *Zoo) SetNamed(name string, a api.Animal) error { z.m.Set(name, a); return nil }
func (z *Zoo) DeleteNamed(name string) error            { z.m.Delete(name); return nil }
func (z *Zoo) SupportsName(name string) bool            { _, ok := z.m.Get(name); return ok }

func (z *Zoo) SupportedNames() (names []string) {
	for c := z.m.Cursor(); ; {
		p, ok := c.Next()
		if !ok {
			return names
		}
		names = append(names, p.Key)
	}
}

// TraceJS keeps the animals.
func (z *Zoo) TraceJS(t idl.Trace) {
	for _, name := range z.SupportedNames() {
		a, _ := z.m.Get(name)
		keep(t, a)
	}
}

// BigZoo implements api.BigZoo.
type BigZoo struct{ Zoo }

func (z *BigZoo) IDLName() string { return "BigZoo" }

// BigZooNamedItem gives tags for one name.
func (z *BigZoo) BigZooNamedItem(name string) (any, error) {
	a, ok := z.m.Get(name)
	switch {
	case !ok:
		return nil, nil
	case name == "tags":
		return a.Tags(), nil
	}
	return a, nil
}

// Headers implements api.Headers.
type Headers struct{ list []idl.Pair[string, string] }

func (h *Headers) IDLName() string                   { return "Headers" }
func (h *Headers) Pairs() []idl.Pair[string, string] { return h.list }
func (h *Headers) Append(k, v string) error {
	h.list = append(h.list, idl.Pair[string, string]{Key: k, Value: v})
	return nil
}

// Ages, FixedAges and Herd hold collections.
type (
	Ages      struct{ m idl.Map[string, int32] }
	FixedAges struct{ m idl.Map[idl.Any, idl.Any] }
	Herd      struct{ s idl.Set[api.Animal] }
	Marks     struct{ s idl.Set[float64] }
)

func (a *Ages) IDLName() string                             { return "Ages" }
func (a *Ages) MapEntries() *idl.Map[string, int32]         { return &a.m }
func (a *Ages) Clear() error                                { a.m.Clear(); a.m.Set("cleared", 1); return nil }
func (a *FixedAges) IDLName() string                        { return "FixedAges" }
func (a *FixedAges) MapEntries() *idl.Map[idl.Any, idl.Any] { return &a.m }
func (m *Marks) IDLName() string                            { return "Marks" }
func (m *Marks) SetEntries() *idl.Set[float64]              { return &m.s }
func (h *Herd) IDLName() string                             { return "Herd" }
func (h *Herd) SetEntries() *idl.Set[api.Animal]            { return &h.s }

// TraceJS keeps the animals.
func (h *Herd) TraceJS(t idl.Trace) {
	for c := h.s.Cursor(); ; {
		p, ok := c.Next()
		if !ok {
			return
		}
		keep(t, p.Key)
	}
}

// Statics implements the constructors and static members.
type (
	AnimalStatics struct{ Made uint32 }
	DogStatics    struct{}
)

func (s *AnimalStatics) Count() uint32 { return s.Made }

func (s *AnimalStatics) New(name string, o api.Init) (api.Animal, error) {
	s.Made++
	a := NewAnimal(name)
	a.mood = o.Mood
	a.tags.list = o.Tags
	if o.Onfeed.Set {
		a.AddListener("feed", o.Onfeed.Value)
	}
	if o.Extra.Set {
		a.data = o.Extra.Value
	}
	return a, nil
}

func (s *AnimalStatics) New2(o api.Options) (api.Animal, error) { return s.New("from "+o.Name, o.Init) }

func (s *AnimalStatics) Parse(src string) (api.Animal, error) {
	if src == "" {
		return nil, idl.NewDOMException("SyntaxError", "empty")
	}
	return NewAnimal(src), nil
}

func (DogStatics) New() (api.Dog, error) { return NewDog(), nil }

// World implements api.World.
type World struct {
	zoo     Zoo
	big     BigZoo
	headers Headers
	ages    Ages
	fixed   FixedAges
	herd    Herd
	marks   Marks
	Pending *idl.Promise[idl.Undefined]
}

// NewWorld makes a world.
func NewWorld() *World {
	w := &World{}
	w.fixed.m.Set(math.NaN(), "nan")
	w.fixed.m.Set("k", nil)
	return w
}

// TraceJS keeps the objects of the world.
func (w *World) TraceJS(t idl.Trace) {
	for _, x := range []any{&w.zoo, &w.big, &w.headers, &w.ages, &w.fixed, &w.herd, &w.marks} {
		t.Keep(x)
	}
	w.zoo.TraceJS(t) // in case it has no wrapper
	w.big.TraceJS(t)
	w.herd.TraceJS(t)
}

func (w *World) IDLName() string          { return "World" }
func (w *World) Self() api.World          { return w }
func (w *World) Zoo() api.Zoo             { return &w.zoo }
func (w *World) BigZoo() api.BigZoo       { return &w.big }
func (w *World) Headers() api.Headers     { return &w.headers }
func (w *World) Ages() api.Ages           { return &w.ages }
func (w *World) FixedAges() api.FixedAges { return &w.fixed }
func (w *World) Herd() api.Herd           { return &w.herd }
func (w *World) Marks() api.Marks         { return &w.marks }

func (w *World) Pair(a string, b int32) (string, error)       { return fmt.Sprint(a, " number ", b), nil }
func (w *World) Pair2(a string, b api.Animal) (string, error) { return a + " animal " + b.Name(), nil }
func (w *World) Pair3(a string, b []int32) (string, error)    { return fmt.Sprint(a, " list ", b), nil }
func (w *World) Skip(a idl.Optional[int32], b idl.Optional[bool]) (string, error) {
	return fmt.Sprint("boolean ", a, " ", b), nil
}
func (w *World) Skip2(a idl.Optional[int32], b api.Animal) (string, error) {
	return fmt.Sprint("animal ", b.Name(), ", 1st ", a), nil
}
func (w *World) Mark(xs ...float64) (string, error) { return fmt.Sprint("numbers ", len(xs)), nil }
func (w *World) Mark2(api.Animal) (string, error)   { return "animal", nil }
func (w *World) Maybe(x any) (string, error)        { return fmt.Sprintf("%T", x), nil }
func (w *World) Config(x any) (string, error)       { return fmt.Sprintf("%T", x), nil }
func (w *World) Handle(api.Handler) error           { return nil }

func (w *World) B(x int8) (int8, error)                     { return x, nil }
func (w *World) O(x uint8) (uint8, error)                   { return x, nil }
func (w *World) S(x int16) (int16, error)                   { return x, nil }
func (w *World) Us(x uint16) (uint16, error)                { return x, nil }
func (w *World) L(x int32) (int32, error)                   { return x, nil }
func (w *World) Ul(x uint32) (uint32, error)                { return x, nil }
func (w *World) Ll(x int64) (int64, error)                  { return x, nil }
func (w *World) Ull(x uint64) (uint64, error)               { return x, nil }
func (w *World) F(x float32) (float32, error)               { return x, nil }
func (w *World) Uf(x float32) (float32, error)              { return x, nil }
func (w *World) D(x float64) (float64, error)               { return x, nil }
func (w *World) Ud(x float64) (float64, error)              { return x, nil }
func (w *World) Cll(x int64) (int64, error)                 { return x, nil }
func (w *World) Ell(x uint64) (uint64, error)               { return x, nil }
func (w *World) Bool(x bool) (bool, error)                  { return x, nil }
func (w *World) Str(x string) (string, error)               { return x, nil }
func (w *World) Usv(x string) (string, error)               { return x, nil }
func (w *World) Bytes(x string) (string, error)             { return x, nil }
func (w *World) Nl(x *int32) (*int32, error)                { return x, nil }
func (w *World) Anything(x idl.Any) (idl.Any, error)        { return x, nil }
func (w *World) Obj(x idl.Opaque) (idl.Opaque, error)       { return x, nil }
func (w *World) Mood(x api.Mood) (api.Mood, error)          { return x, nil }
func (w *World) Seq(x []idl.Any) ([]idl.Any, error)         { return x, nil }
func (w *World) Deep(x *[][]int32) (*[][]int32, error)      { return x, nil }
func (w *World) Options(x api.Options) (api.Options, error) { return x, nil }
func (w *World) Either(x any) (any, error)                  { return x, nil }
func (w *World) Buffer(x *idl.Buffer) (*idl.Buffer, error)  { return x, nil }
func (w *World) Exception(x *idl.DOMException) (*idl.DOMException, error) {
	return x, nil
}
func (w *World) Rec(x []idl.Pair[string, int32]) ([]idl.Pair[string, int32], error) {
	return x, nil
}

func (w *World) Which(x any) (string, error) {
	switch x := x.(type) {
	case api.Animal:
		return "animal " + x.Name(), nil
	case api.Listener:
		return "listener", nil
	}
	return fmt.Sprintf("%T %v", x, x), nil
}

func (w *World) Defaults(a any, b float64, c *api.Mood, d idl.Any, e idl.Optional[int32]) (string, error) {
	mood := "none"
	if c != nil {
		mood = string(*c)
	}
	return fmt.Sprint(a, " ", b, " ", mood, " ", d, " ", e), nil
}

func (w *World) BufferOrText(x any) (string, error) {
	if b, ok := x.(*idl.Buffer); ok {
		return fmt.Sprint(b.Kind, b.Data), nil
	}
	return x.(string), nil
}

func (w *World) Later(p *idl.Promise[int32]) (*idl.Promise[int32], error) {
	q := &idl.Promise[int32]{}
	p.Then(func(x int32, err error) {
		if err != nil {
			q.Reject(err)
		} else {
			q.Resolve(x + 1)
		}
	})
	return q, nil
}

func (w *World) FailLater(now bool, x int32) (*idl.Promise[idl.Undefined], error) {
	if now {
		return nil, idl.NewDOMException("AbortError", "now")
	}
	w.Pending = &idl.Promise[idl.Undefined]{}
	return w.Pending, nil
}

func (w *World) Load(l api.Loader) (*idl.Promise[int32], error) { return l.Call(nil, "url") }

func (w *World) Filter(f api.Filter) (uint32, error) {
	r, err := f.AcceptAnimal(nil, NewAnimal("filtered"))
	return uint32(r), err
}

func (w *World) Choose(c api.Chooser) (api.Mood, error) {
	return c.Call(nil, []api.Mood{api.MoodHappy, api.MoodSad})
}
