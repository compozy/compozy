# Assistant response read aloud (#2591)

Read a completed assistant response in the web or desktop app by selecting its speaker button. The controls below the transcript let you pause, resume, stop or read again even after the original message scrolls off-screen.

In Settings → General → Read aloud, set the language, an installed voice and speed. Automatic language uses the application locale; automatic voice chooses a local voice with a matching language. Choose another language or install an appropriate operating-system voice if the control is unavailable. Some Chromium/Electron builds and operating systems do not expose local voices. Device preferences apply to the next playback and are not daemon configuration. No network voice or external endpoint is selected, and no speech audio or response text is saved by this feature.

For bounded renderer work, speech preparation rejects responses above 4,096 parts or 200,000 raw Markdown UTF-16 code units before Markdown parsing. Spoken text remains limited to 100,000 Unicode codepoints, split into segments of at most 600 codepoints; oversized responses are rejected, never silently truncated.

## Focused QA (not yet executed on real devices)

Repeat in the web app and packaged desktop app, in English and Brazilian Portuguese:

1. Open a settled assistant response with headings, lists, emphasis, a link, and a code block. The speaker reads the prose and link label, not the URL, markup, code block, reasoning or tool payload. The original copy action still copies the full Markdown.
2. Check the user, empty, tool-only, code-only, failed and still-running messages. They have no actionable speaker. Authorized read-only settled history offers the same actions.
3. Read a long response; pause, resume, stop, let it finish, then read again. Scroll the message outside the virtual viewport; the pinned controls remain usable.
4. Start another message in a second pane. Playback switches to that message. Close the previous pane; the new playback continues. Close or navigate away from the owning pane, change computers or sign out; playback stops. Collapse inherited history while it is reading; playback stops.
5. Pick a language, installed voice and speed; reload and verify the preferences. Remove the compatible voice or use a device with no local voices. The control is unavailable rather than sending text to a remote service.
6. Use keyboard navigation and a screen reader; verify accessible names, playback state, and language changes. Verify no new prompt or microphone permission request and no TTS network request. Exercise the existing composer dictation separately.

Mocked engine tests can establish the renderer's selection and state contract, but do not establish actual audible output or OS voice availability. Record real-device evidence and current-head CI before merging the PR.

