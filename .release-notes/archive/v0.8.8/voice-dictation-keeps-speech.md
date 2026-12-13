---
title: Voice dictation keeps what you said
type: fix
---

- Undo after you discard a dictation and edit the draft now brings back all the dictated text, after your edit. Before, the text already shown was lost.
- After you edit the draft during a recording, finished parts keep showing up after your text. Before, they stayed hidden until you finished.
- When the graphics card cannot load the on-device model, dictation pauses and shows the reason at once. What you said is kept, and recording goes on after a successful retry.
- A dictation stays on the engine it started on. Configuring `session.voice.endpoint` during an on-device dictation no longer sends the rest of its audio to that endpoint.
- The on-device model no longer counts as ready when one of its files is missing or cut short. Downloading again fetches only those files.
