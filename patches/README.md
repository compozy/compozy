# Dependency patches

`@hey-api/openapi-ts@0.99.0` ships an SSE template whose abort handler discards the
Promise returned by `reader.cancel()`. If aborting fetch has already errored the
reader, cancellation rejects and can terminate the Bun host through an unhandled
rejection. [This generated-client reproduction](https://github.com/anomalyco/opencode/issues/47963)
matches the real TypeScript SDK journey on Bun 1.4.0.

The Bun patch consumes that cleanup Promise in the template used by both generated
SDK jobs. Generated files are still produced and checked by `make codegen` and
`make codegen-check`. Transport and parsing errors retain their existing paths.

Remove this patch and its `patchedDependencies` entry when the pinned generator's
SSE template handles cancellation rejections itself. Keep the existing client
abort regression and rerun `TestDaemonE2EAppSDK` with the public built package to
verify that stopping an event reader leaves the host alive without replaying work.

`@assistant-ui/core@0.3.38` starts `ToolInvocationTracker`'s stream pipeline in its
constructor and never disposes that pipeline. React can abandon the constructor's
render before effects commit. Chromium's pending stream reader then retains the
tracker, its adapter callbacks, and the old React tree. The same pipeline survives
ordinary session unmounts. A production-browser heap trace with 64 active sessions
identified this retaining path through `ReadableStreamDefaultReader` and `_getTools`.

The Bun patch changes the published runtime at that ownership boundary: create the
pipeline on the first live tool entry, abort it on the existing permanent thread
disposal signal, and dispose it when the adapter disables tool invocations. Normal
reset/cancellation remains reusable, including StrictMode replay. Late results from
a permanently disposed tracker cannot update its former owner; genuine pipeline
errors still use the existing error/restart path.

Since 0.3.31 the tracker is retained per message repository and can move to a new
host. A host that was already replaced no longer holds the tracker, so its disposal
is a no-op. A disposing owner also drops the retained entry, so a later host builds
a live tracker instead of adopting a disposed one.

Remove this patch and its `patchedDependencies` entry when the pinned core provides
both lazy stream creation and permanent pipeline disposal. Keep the lifecycle
regression in `session-chat-runtime-provider.test.tsx`, which exercises an abandoned
Suspense render, StrictMode remounts, and real backend-tool stream processing. Repeat
the browser navigation/heap comparison documented in
`docs/qa/reports/2026-10-26-session-responsiveness.md` before removing it. No upstream
issue was created as part of this change.

`@interfere/landmines@0.0.0` checks the MSW 2 `onUnhandledRequest` option.
CompozyOS uses MSW 3, which reads `onUnhandledFrame`. The patch recognizes the
current option and resolves named callbacks such as Storybook's policy, which
fails unhandled local API requests and lets Storybook assets load. Remove the
patch and its `patchedDependencies` entry when the pinned plugin supports MSW 3
and named callbacks.

`@huggingface/transformers@4.3.2` serializes browser model loads and inference runs
through two module-level promise chains (`webInitChain`, `webInferenceChain`) built with
`chain = chain.then(run)`. One rejected run leaves the chain rejected, so every later
call on the page fails with that old error without running: on-device dictation stops
working until the page reloads, and its retry of a part fails the same way. The patch
passes the same callback as the rejection handler (`then(run, run)`), so the next call
still runs after a failure while each caller keeps receiving its own result. It covers
the browser build (`transformers.web.js`), the bundled `transformers.js` and the
source; the minified and Node builds are not used by the web app. Remove this patch
and its `patchedDependencies` entry when the pinned release stops chaining on the
previous run's outcome; `voice-local-engine.test.ts` fails when the browser build
still chains that way. No upstream issue was created as part of this change.
