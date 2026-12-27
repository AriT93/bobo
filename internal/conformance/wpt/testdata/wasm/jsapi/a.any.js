// META: global=window,jsshell
// META: script=helper.js

test(() => assert_true(helped), "same");
test(() => assert_true(helped), "same");
test(() => assert_equals(1, 2), "fails");
promise_test(async t => {
  const m = await WebAssembly.compile(new Uint8Array([0, 97, 115, 109, 1, 0, 0, 0]));
  assert_true(m instanceof WebAssembly.Module);
}, "compiles");
promise_test(t => promise_rejects_js(t, TypeError, WebAssembly.compile(1)), "rejects");
promise_test(t => new Promise(() => {}), "hangs");
promise_test(async () => {}, "waits for the one before");
