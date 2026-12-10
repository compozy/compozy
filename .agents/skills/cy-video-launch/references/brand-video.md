# Brand values for video

A digest of the brand manual (v1.2.0, November 2026) for video work. The sources own these values;
check them again when the manual changes:
`packages/brand/src/manual/motion/data.ts`, `packages/brand/src/manual/foundations/{data.ts,type.tsx}`,
`packages/ui/src/tokens.css`.

## Colour

| Role | Value | Use |
| --- | --- | --- |
| Ink (ground) | #0a0a0a | every frame starts here |
| Ink 2 | #131313 | cards, the agent's mono card |
| Line | #262626 | hairlines, window border |
| Fg / Muted | #ececec / #989898 | text / secondary text |
| Signal | #3df2e0 | live state and mono labels only |
| Gradient | `linear-gradient(45deg, #1f87fc 0%, #1df0d7 60%, #b5faf6 100%)` | one word per headline, never body text |
| Sky | #1f87fc | action colour on ink |

## Type

- Instrument Sans: headlines 400, wordmark and small headings 500, never 600 or above; −3% tracking at display sizes.
- Figtree: UI and body (400–600).
- Geist Mono: labels (uppercase, +12% on web; reduce in video if the labels collide), code, agent output. Never headlines.
- Sentence case everywhere; uppercase only in mono metadata.

## Motion

- Durations: press 120 ms, hover 180, enter 260, sweep 640, handoff 900.
- Eases: out `(.22,1,.36,1)` default; inOut `(.65,0,.35,1)` for A→B moves; loop `(.45,0,.2,1)` for long moves.
- Stagger: reveal 80 ms, list 40 ms.
- Principles: motion shows work; things settle and nothing bounces; one move at a time; state before spectacle.
- Kinetic type: word by word (never letter by letter in display type); one kinetic headline per scene;
  hold 0.6 s plus 0.3 s per word; the `<em>` gradient lights last; no kinetic type over a moving visual.
- Signatures: converge, light sweep, lane grows to now, state change, log line, handoff, face state,
  card move, dock answers, counter roll (timelines in `motion/data.ts` → `signatures`).

## Video formats

- Product demo, 30–90 s: hook (the problem in one line) → mechanism (the real app) → proof → end card.
- End card, about 2.4 s or more: headline word by word, desktop UI behind it, URL and lockup, 0.6 s safe hold.
- 30 fps. Captions in Figtree 600 on a 70% ink box, only when there is a voice.

## Sound

- Music: sparse, electronic, 90–110 BPM, no drops, no risers into the logo.
- Cues: only start, done and needs-you. No notification clichés.
- Master at −14 LUFS integrated, true peak −1 dBTP.
