---
id: RT-web-mermaid-diagrams
area: RT
title: Read Mermaid diagrams and their source in session messages
persona: Bruno
journey: J-12
expected: Mermaid fences retain a stable bounded frame while streaming and rendering; completed diagrams fit within half the column and their natural size, with viewport fullscreen, button/keyboard/Ctrl-or-Cmd-wheel/pinch zoom anchored where the user points, drag/Space/middle-button pan, source and copy actions. Invalid syntax and unavailable chunks retain readable source without swallowing subsequent Markdown.
entry_points: Session messages; shared StreamMarkdown stories
qa_status: pass
bug_ids: 818, 981, 1056, 1164
fix_status: in_progress
retest_status: pass
fix_commits:
evidence:
last_report: docs/qa/reports/2026-10-27-issue-981-mermaid.md
overlaps: ET-web-session-thread-full-bleed
---

Send a flowchart fence followed by a heading and paragraph. Confirm the complete diagram renders
in light and dark themes, including when switching themes after rendering. Open View source and
copy the original source. The following heading and paragraph must remain separate prose.

During streaming, keep the fence readable as code, including syntactically valid prefixes. Finish
the message and confirm it becomes a diagram. Invalid syntax and a failed renderer-chunk request
must retain code without a blank area or an error panel. When the message ends, that diagram is one
plain code block with one copy button, and it has no View source or Fullscreen. Navigate away
during rendering and verify there is no orphaned temporary SVG or late update to another message.

Check that ordinary messages and streaming diagrams do not load Mermaid. Exercise two completed
diagrams together and resize the session pane. Raw HTML, SVG, script, and iframe Markdown remain
blocked. Diagram directives must not enable HTML labels or relax strict security; generated SVG
is displayed as an isolated image, without clickable script callbacks or external resources.

A diagram never contacts another host. With the network panel open, send a flowchart node with
`img: "https://remote.invalid/a.png"`, a state diagram with
`classDef x fill:url(https://remote.invalid/a.png)`, and a sequence label with an `<img>` tag. The
panel shows no request to that host. The first two stay as source, the label loses its image, and a
safe diagram after them is drawn.

Before its picture is ready, a completed diagram shows a placeholder and never its source. Scroll a
drawn diagram out of the transcript and back: its picture is there at once, with no placeholder. In a
long session with many diagrams, only the diagrams near the screen are drawn.

Repeat in the desktop shell. Record browser-rendering evidence separately from the complete
session journey and desktop verification; a passing story alone does not establish those journeys.

Stream several tall top-to-bottom flowcharts, sequence diagrams and wide flowcharts in one response.
The source scrolls inside a reserved frame; completing each fence and decoding its image must not
change that frame's height. Inline diagrams use at most half the column and never exceed their natural
size or the frame's height limit. With the pointer over an inline diagram or its fallback source,
the mouse wheel scrolls the transcript; the frame never swallows it. Check both a narrow pane and a wide desktop, in light and dark themes.
Open Fullscreen from a window smaller than the viewport: its dialog must use the viewport, not the
window bounds. Zoom in/out, drag to inspect clipped details, focus the viewer and pan with all four
arrow keys, reset, and dismiss with Escape/Close.
Reopening starts at 100% and centered; the original inline diagram, source and copy action remain usable.
With the pointer over a detail away from the centre, Ctrl+scroll (Cmd+scroll on macOS) and a trackpad
pinch zoom the diagram in proportional steps while that detail stays under the pointer, within
25%–400%; the page, desktop shell and Electron window must not zoom. Plain scroll does not zoom.
With the viewer focused, `+`/`=` zooms in, `-` zooms out and `0` resets; Cmd/Ctrl+0 stays with the
app. Pan by Space+drag and middle-button drag as well as left drag. The toolbar hint reads
"⌘+scroll to zoom · drag to pan" on macOS and "Ctrl+scroll to zoom · drag to pan" elsewhere.

QA impact 2026-12-24: the plain code block of a diagram that cannot be drawn is not walked.

2026-11-03 #1164 Storybook probe in real Chromium: inside a scrollable transcript wrapper, a 300px
wheel over the inline diagram and over the invalid-syntax source left `scrollTop` unchanged before the
fix and moved it by 300px after; fullscreen Ctrl+wheel still zoomed 100%→128% with page scale 1.

2026-10-30 #1056 Storybook probe in real Chromium: Ctrl+wheel and synthesized trackpad pinch zoomed
with at most 1px anchor drift while `visualViewport.scale` stayed 1 (a pinch outside the viewer
zoomed the page to 1.5x as a control); plain wheel, keys, Space+drag and middle drag behaved as
described. Desktop-shell and Electron re-walks are owed to the next QA cycle.

2026-10-20 targeted re-walk: PASS in real Chromium and isolated Electron 44.5.1/macOS against a
live Codex session. The assistant diagram rendered; View source exposed the original fence; following
prose stayed separate. Blocking the renderer request retained readable code. Earlier Storybook probes
covered light/dark, streaming, invalid syntax, directive security, and lazy loading. The Electron
renderer used production security settings and a temporary profile, not the packaged application.
Evidence and teardown are recorded in the issues verification report.
