## 0.8.7 - 2026-12-12

### Bug Fixes

- Discover remote MCP catalogs whose tools/list exceeds 1 MiB (#2254)
- Preserve message authorship and queue delivery across sessions and subagents (#2258)
- Report session-scoped tools as session_required (#2225)
- Settle adapter-started async clarify resume turns (#2220)
- Expose goal tools to the bound prompt projection (#2224)
- Regenerate Go SDK client types split after voice dictation (#2264)
- Keep native approval receipts inside session tool groups (#2265)
- Keep transcripts visible when OpenUI blocks fail (#2263)

### Features

- Add native monitor waits to loop control (#2228)
- Redesign the Swarm panel for live debugging (#2256)
- Improve form feedback, navigation and responsive layouts across CompozyOS (#2257)
- Expose subagent usage and task labels on the settled hook (#2131)
- Add composer voice dictation, on this device or through a speech-to-text endpoint (#2215)

### Performance Improvements

- Reduce session catalog, workspace, tool and transcript processing costs (#2255)

### Testing

- Seed orphaned loop executions with the canonical store timestamp

### Release Notes

#### Features

##### Composer voice dictation, on this device or through a speech-to-text endpoint

The session composer gains a microphone button that works without setup where the browser supports WebGPU (current Chrome, Edge and the desktop app). The first click asks before downloading anything; once you agree, the daemon downloads Whisper large-v3 turbo and its WebAssembly runtime (about 590 MB, once), checks every file against a SHA-256 digest built into CompozyOS, and the browser runs the model on the GPU from then on. Audio never leaves the browser. An operator who runs a speech-to-text server can instead set `session.voice.endpoint` to an OpenAI-compatible `/v1/audio/transcriptions` endpoint (for example whisper.cpp on the same machine); the daemon then forwards each recording there. Either way the transcript lands in the draft for review, nothing is sent to the agent until the operator presses send, no provider tokens are used, and the recording is never stored. Settings > General > Voice dictation shows the downloaded model and removes it.

While recording, every control sits in one outlined pill: discard on the left, a recording dot with a live level meter and the timer, pause, and a primary check that finishes and transcribes. Long dictation is cut into parts at natural pauses (under 30 seconds each) and every part is transcribed while you keep talking, so finishing waits only for the last part. Each part's text joins the draft as soon as it is transcribed; the part being recorded is never sent early, so text already in the draft is final and never changes. Pause holds the recording and resumes where it stopped. The recording dot names the microphone in use and opens a menu to switch to another one without stopping, which helps when the browser picked a webcam or laptop microphone instead of a headset; the choice is remembered in that browser. Enter finishes instead of sending, P pauses or resumes, and Esc or the discard button drops the recording with an Undo toast for 8 seconds. Recordings under a second are dropped without a request, parts that never hear speech are skipped, and an unplugged microphone transcribes what was already captured. At 30 minutes the recording pauses on its own, transcribes everything said up to there and waits for you to finish. Nothing you said is dropped when the speech-to-text service fails: the part keeps its audio, is tried again, and the dictation stays open with Retry, keep the text so far, or discard with Undo. The language is detected per recording unless `session.voice.language` pins one.

To use a server instead of the on-device model, set `session.voice.endpoint` in Settings > General > Voice dictation or with `compozy config set` (plus the optional `model`, `language`, `timeout` and `max_bytes`) and restart the daemon. The web page's Content Security Policy now allows WebAssembly (`'wasm-unsafe-eval'`), which the on-device engine needs; `eval` stays blocked. The microphone works in the desktop app and in a browser on `localhost` or HTTPS. `session.voice.endpoint` is an operator-only trust root, so agents cannot redirect the audio; the other keys stay agent-mutable. Through a remote computer, the bridge waits for a transcription reply up to the 5 minute `session.voice.timeout` ceiling instead of its usual 6 seconds.

QA: `docs/qa/scenarios/ET-session-composer-voice-dictation.md`.

#### Fixes

##### Identify extension notices and session messages in the queue and history

Swarm notices now show their extension sender. The session outline keeps every retained sent message and adds optional `origin` metadata. Existing history keeps its recorded attribution.

**Migration notes.** In v0.9.0, Host API `sessions/prompt` calls without an invocation receive an extension header and use the automated queue tier. Those rows wait behind operator and session input, respect instance pauses and cannot be edited or promoted. Pass the active `invocation_id` when forwarding the caller's own message. Prompts, queue operations and event reads enforce profile and workspace ownership.

For an interrupted Swarm send with an older operator receipt, read `sessions/prompt/status` with the original key. Retrying as an extension would conflict. The v4 and unmarked v5 receipt compatibility paths retire in v0.10.0.

Global database migration `00251` records the parent event that resumed a native subagent. On restart, the daemon checks tasks interrupted in the past 24 hours for a recorded resume that it had yet to process. Older results, pending progress and late launch receipts no longer replace the resumed task’s updates. The migration runs automatically and preserves existing rows. No manual steps are required.

##### Session tools explain a missing caller session

- Session-scoped monitor, notification, and agent memory tools now explain a missing caller session in their operator cause and recovery. Discovery reports their availability for the current session scope.
- Compatibility transition: invocation keeps HTTP 400 and `tool_invalid_input` / `schema_invalid` in v0.8.7. In v0.8.8 these change to `tool_denied` / `session_required`; update clients to handle the replacement. Pass `--session` or invoke from a session.
