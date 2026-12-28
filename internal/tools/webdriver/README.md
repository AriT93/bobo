# WebDriver

Build the driver and bobo-engine from the same checkout. See
[conformance](../../../docs/conformance.md#webdriver) for a WPT run.

The driver listens on 127.0.0.1, port 4444 by default. It accepts a
loopback Host or localhost and rejects requests with an Origin header.
Any local client can drive the browser. Use it on a trusted machine.

One session runs at a time. It owns a broker and a temporary profile.
Each window has a tab and a URL history. The driver follows pending
navigations between commands. Back and forward reload documents.
Frame selection uses the broker's document IDs. Element references live
in the page's JavaScript realm and expire when the document changes.

The driver uses the engine's DOM, layout and events. Click and typing
use DOM methods and synthetic events. File upload, actions, prompts,
screenshots and BiDi are unsupported. XPath needs document.evaluate.
Only HTTP, HTTPS and about URLs load at the top level. Both normal and
eager wait for load. The engine still applies its own script limits.

Run go test ./internal/tools/webdriver. The tests use the test binary
as the engine and allow an unsandboxed child where necessary. Set
BOBO_TEST_REQUIRE_SANDBOX=1 to require isolation.
