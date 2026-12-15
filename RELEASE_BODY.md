## 0.8.8 - 2026-12-13

### Bug Fixes

- Wait for remote prompts that start an agent and stop calling a live computer offline (#2268)
- Switch the CompozyOS focus indicator from cyan to a quiet grey (#2270)
- Keep agent cards compact and separate activity from descriptions (#2273)
- Show extension panels on CompozyOS remote computer sessions (#2277)
- Align session metadata and keep computer headers on one line (#2274)
- Keep the live transcript steady across grouped tools and incoming messages (#2276)
- Carry extra workspace dirs across computers instead of refusing (#2266)
- Reset message hop budget on operator steer and preserve swarm delivery (#2279)
- Keep dictated speech after edits and stop early when the model cannot load (#2283)
- Keep failed tool row status glyph next to the text (#2282)
- Give the Windows ACL PowerShell script enough time to cold start (#2284)
- Restore automatic session titles under approve-all permissions (#2286)
- Recover blocked session moves between computers (#2287)

### Features

- Add session ACP command invocation (#2241)

### Testing

- Separate remote panel ownership from palette scope in IT-032 (#2281)
- Cover the 390px menubar fit with narrow-layout regression checks (#2269)
- Assert the context rail commands section and Send /compact anyway fallback

### Release Notes

#### Fixes

##### Extension panels on remote computer sessions

- A session on a remote computer now shows its extension panels, such as the Swarm panel. The head toggles, sidebar group icons, panel content, actions and panel images come from the remote computer through the computer bridge.
- Both computers need this release. An older remote daemon refuses a bridged panel open and the panel shows its unavailable state.

##### Voice dictation keeps what you said

- Undo after you discard a dictation and edit the draft now brings back all the dictated text, after your edit. Before, the text already shown was lost.
- After you edit the draft during a recording, finished parts keep showing up after your text. Before, they stayed hidden until you finished.
- When the graphics card cannot load the on-device model, dictation pauses and shows the reason at once. What you said is kept, and recording goes on after a successful retry.
- A dictation stays on the engine it started on. Configuring `session.voice.endpoint` during an on-device dictation no longer sends the rest of its audio to that endpoint.
- The on-device model no longer counts as ready when one of its files is missing or cut short. Downloading again fetches only those files.
