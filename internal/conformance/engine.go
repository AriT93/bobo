package conformance

import "errors"

// JSEngine is a JavaScript implementation under test.
type JSEngine interface {
	// Name labels the baseline entries, such as "quickjs".
	Name() string
	// NewRealm returns a fresh global environment for one test.
	NewRealm(JSHost) (JSRealm, error)
}

// JSHost is what the runner provides to a realm.
type JSHost struct {
	// Print implements the print function that the test262 harness expects.
	Print func(string)
	// Load finds the modules that scripts and modules import.
	Load ModuleLoader
	// CanBlock lets Atomics.wait block the test's own agent.
	CanBlock bool
}

// JSRealm runs the scripts of one test. Run and RunModule return after the
// promise jobs they queued have run. Only Interrupt may be called from another
// goroutine.
type JSRealm interface {
	// Run parses and evaluates a classic script in the global scope.
	Run(name, source string) error
	// RunModule links and evaluates source as a module.
	RunModule(name, source string) error
	// Interrupt makes running code return an error soon.
	Interrupt()
	// Close releases the realm.
	Close()
}

// ModuleLoader returns the source of the module with a resolved name, which is
// its path in the test262 checkout.
type ModuleLoader func(name string) (source string, err error)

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
