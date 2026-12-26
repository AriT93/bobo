package conformance

import "errors"

// JSEngine is a JavaScript implementation under test.
type JSEngine interface {
	// Name labels the baseline entries, such as "goja".
	Name() string
	// NewRealm returns a fresh global environment for one test. print
	// implements the print function that the test262 harness expects.
	NewRealm(print func(string)) (JSRealm, error)
}

// An engine may implement this to fail a test without running it, for one that
// would take the whole process down. Skip returns the reason, or "".
type testSkipper interface {
	Skip(name string) string
}

// JSRealm runs the scripts of one test. Run and RunModule return after the
// promise jobs they queued have run. Only Interrupt may be called from another
// goroutine.
type JSRealm interface {
	// Run parses and evaluates a classic script in the global scope.
	Run(name, source string) error
	// RunModule links and evaluates source as a module. load returns the
	// source of an imported module and the name to resolve its imports against.
	RunModule(name, source string, load ModuleLoader) error
	// Interrupt makes running code return an error soon.
	Interrupt()
}

// ModuleLoader resolves specifier as imported by the module named referrer.
type ModuleLoader func(referrer, specifier string) (name, source string, err error)

// The phases in which a test262 test may fail.
const (
	PhaseParse      = "parse" // includes early errors
	PhaseResolution = "resolution"
	PhaseRuntime    = "runtime"
)

// JSError is an error raised by the code under test. An engine returns it so
// negative tests can be judged.
type JSError struct {
	Phase   string
	Type    string // constructor name, such as "SyntaxError"
	Message string
}

func (e *JSError) Error() string { return e.Phase + " " + e.Type + ": " + e.Message }

// ErrUnsupported is returned for a feature the engine does not have. The test
// fails, even a negative one.
var ErrUnsupported = errors.New("not supported by this engine")
