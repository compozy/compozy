---
id: ET-session-composer-voice-dictation
area: ET
title: Dictate into the session composer
persona: Bruno
journey: J-use-session-slash-commands
expected: With session.voice.endpoint set, the composer shows a mic. Recording turns it into one outlined pill (discard on the left, recording dot, level meter and timer, pause, finish check on the right); interim text appears after the draft while recording, pause holds the recording without requests, and finishing (check or Enter) replaces the interim text with the final transcript without sending it. Esc or discard restores the draft and offers Undo for 8 s; a recording under 1 s makes no request; no prompt reaches the agent. With the endpoint unset, no mic is shown.
entry_points: web session composer; GET /api/voice; POST /api/voice/transcriptions; Settings > General > Voice dictation
qa_status: partial
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: docs/qa/evidence/2026-12-10-composer-voice-dictation/01-recording-pill-live-text.png; docs/qa/evidence/2026-12-10-composer-voice-dictation/02-paused.png; docs/qa/evidence/2026-12-10-composer-voice-dictation/03-transcript-in-draft.png; docs/qa/evidence/2026-12-09-composer-voice-dictation/01-recording.png (earlier control)
last_report:
overlaps: ET-web-session-composer-text-entry; ET-session-composer-skill-chip
---

Status: partial. The first walk below used the earlier control (a red stop button and an X beside it) and its screenshots show that UI. The pill, pause, Undo and keyboard controls are covered by automated tests (see the last sections) and still need an operator walk with a real microphone before this returns to `pass`.

QA verdict 2026-12-09 (earlier control): passed in an isolated lab daemon built from the PR head, serving the freshly built `web/dist`, with an `acpmock` agent so no provider or model was involved. The speech-to-text endpoint was a local whisper.cpp server (`large-v3-turbo`, q5_0, CUDA) behind `/v1/audio/transcriptions`.

Walk (Chrome with a fake microphone playing a 19 s Portuguese recording):

1. Open a session; the mic appears next to the attachment button once `GET /api/voice` reports `enabled: true`.
2. Type `Rascunho antes:` in the composer, press the mic. The control turns into a red stop button with the elapsed time and a discard X.
3. Press stop. A spinner shows "Transcribing…"; about 8 s later the transcript is appended after the draft with one space, and the draft is not sent.
4. Press the mic again, then Esc after 2 s. The control returns to the mic, the draft is unchanged and no second `POST /api/voice/transcriptions` is made.
5. Across the walk the only non-GET calls were window-manager bookkeeping, session presence, the model catalog refresh and one `POST /api/voice/transcriptions`; no prompt request was sent.

Daemon checks on the same lab: a missing `file` part returns 400, a 27 MB upload returns 413, a non-audio file returns 502 with the endpoint's message, and with `session.voice.endpoint` unset `GET /api/voice` reports `enabled: false` and the mic is hidden (covered by `session-thread.test.tsx`).

Automated coverage 2026-12-09: `web/e2e/__tests__/session-composer-voice-dictation.spec.ts` (`E2E-VOICE-001`) runs the same journey against the daemon with Chromium's fake capture device and a fake OpenAI-compatible endpoint (`web/e2e/fixtures/speech-to-text-server.ts`): the transcript is appended after the typed draft, the endpoint receives one multipart upload, Esc discards a second recording with no request, and no prompt request is made. Passed locally on this head.

Operator walk 2026-12-09: passed with a real microphone in a Windows browser against the lab daemon on `localhost` (speech in Portuguese, local whisper.cpp). The desktop app was not walked: the operator runs Windows with the daemon in WSL, and the WSLg Electron build is not representative of the Windows desktop app. The microphone-only permission grant is covered by `desktop/src/window/__tests__/navigation-policy.test.ts`.

Live transcription and settings 2026-12-09: with `session.voice.live` on (the default), the composer shows a 24-bar input level meter while recording and writes interim text after the draft every few seconds; the final transcription replaces it. Esc restores the draft captured when recording started, and an edit made during recording is kept, with the final text appended after it. `E2E-VOICE-001` now asserts the meter, at least one interim result before stop, the final text and the Esc revert; `session-thread.test.tsx` covers the same rules with a fake recorder. `E2E-VOICE-002` edits the dictation language and the live switch in Settings > General, saves, and reads the persisted `session.voice` back from `GET /api/settings/general`. Language auto-detection was checked by hand against whisper.cpp with an empty `language`: Portuguese and English speech both come back in the spoken language.

Recording controls 2026-12-09: after operator feedback (the red stop square read as "cancel" and the discard X sat where the hand lands), recording moved into one outlined pill: discard X (neutral) on the far left, red recording dot, level meter and timer, pause, and the primary check on the far right. Pause calls `MediaRecorder.pause()`, flushes one interim result and stops interim requests until resume; the timer counts recorded time only. Enter finishes instead of sending, P toggles pause outside text fields, and discard keeps the paused recorder for 8 s behind an Undo toast. Recordings under 1 s are dropped without a request; the recording pauses at 5 minutes (raised to 30 minutes with parts, below); a microphone that disconnects ends the recording and transcribes what was captured. Covered by `session-thread.test.tsx` (pause and resume, Enter and P, Undo, short recording) and `E2E-VOICE-003` (real Chromium pause holds requests, Enter finishes, no prompt request).

Dictation in parts 2026-12-10: after operator feedback (dictating for 10 minutes, as in other assistants, should not mean a long wait at the end), the composer cuts a recording into standalone parts: at the first pause (level quiet for 400 ms) once a part has 15 s, or at 28 s without one, so every request stays inside Whisper's 30 s window. A new MediaRecorder starts before the previous one stops, so the cut loses no audio. Parts are transcribed one at a time in order while recording continues (one retry each); finishing waits only for the last part. Interim requests cover the current part only and wait while a part is in flight, which removes the two minute interim cap. Parts whose level never reached speech are not sent. The limit rose from 5 to 30 minutes. Covered by `voice-part-queue.test.ts` (cut rule, order, retry, reset) and `session-thread.test.tsx` (a 32 s dictation sends two parts and the final request carries only the last). Needs an operator walk with a real microphone: a 10 minute dictation, and the pause thresholds on a real voice.

Synthetic speech walk 2026-12-10: Piper (`pt_BR-faber-medium`) read a 58 s Portuguese prompt of ten sentences into Chromium as a fake microphone (`--use-file-for-fake-audio-capture`), against the lab daemon and a real whisper.cpp `large-v3-turbo` q5_0 server on a GTX 1650 Ti. First run, server without `--language auto`: every part came back as an English translation with repetition loops, because `whisper-server` assumes English when a request names no language and reuses the previous request's text as context. Second run, server with `--language auto --no-context --suppress-nst` (now in the documented example): the draft grew part by part in Portuguese without rewriting finished parts, the final text matched the script except one word the voice mispronounced, no line breaks, 10 requests in 60 s, and finishing waited 10.4 s. Language detection costs about 3 s per request on that GPU (15 s part: 6.6 s with detection, 3.6 s with `language = "pt"`), which the docs now state. In the same lab, a container started without the CUDA driver path saw no GPU under WSL; that is host setup, not CompozyOS.
