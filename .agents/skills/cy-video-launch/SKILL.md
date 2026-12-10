---
name: cy-video-launch
description: "Make or revise a short Compozy feature-launch film for X/social in HyperFrames from a screen recording, the always-on agent avatars and the brand manual. Excludes the Remotion release video in packages/launch-video (use cy-release-video)."
metadata:
  author: Pedro Nauck
  repository: https://github.com/compozy/compozy
---

# Compozy Launch Film (HyperFrames)

Deliver a 25–45 s, 16:9 HyperFrames project that shows one shipped feature in the real
CompozyOS UI, in Compozy's own look and motion. The first version of the "session file
changes" film was rejected for three reasons. Each one is now a rule:

1. it used generic type and decoration instead of the brand;
2. it used cliché effects (a spinning or rolling world exit, whips, bouncy overshoots);
3. it hid the product: tilted, cropped or dived into the UI, put speech bubbles over it, and
   never showed where the user clicks.

## Before building

- Read the brand manual source, not the HyperFrames brand kit:
  `packages/brand/src/manual/motion/data.ts` (eases, durations, signatures, kinetic-type,
  sound, video formats), `packages/brand/src/manual/foundations/data.ts` and `type.tsx`
  (colour roles, type scale), and `packages/ui/src/tokens.css` (`--gradient-brand`, brand
  colours). The kit scraped from the website is incomplete and wrong on weights. When the
  manual and a generic motion skill disagree, the manual wins. The values that matter for
  video are summarised in `references/brand-video.md`. Re-check them against the source,
  because the manual is versioned.
- Brand assets: `packages/brand/public/brand/svg/compozy-lockup-dark.svg`, and
  `public/brand/visuals/*.jpg` (horizon, terrain, field, converge, swarm). The visuals are
  Atmosphere grounds and are held still while type moves. Fonts are Instrument Sans, Figtree
  and Geist Mono (latin woff2 files are in
  `~/Dev/courses/pedronauck/packages/slides-aulas/slides/mentoria-always-on/assets/`), loaded
  with `@font-face` from `assets/fonts/`.
- Always-on agent faces (maestro, log-triage, report-writer, pr-watcher, merge-gate,
  stall-watcher, issue-triage) are `blob-*.svg` in that same slides folder. Inline the SVG
  and give the second fill group the class `eyes`, so the eyes can look and blink.
- Map every product moment in the recording to its click. Find the click frames from the
  recorder's click ring (CleanShot draws one) with 10 fps crops around the control. Write
  down the control's coordinates in recording pixels and the click time. The camera and the
  click sounds hang on these numbers.

## Rules

**Type and colour**
- Lines are Instrument Sans 400 (never 600+) at −3% tracking.
- One `<em>` word per line carries `--gradient-brand` (45deg, #1f87fc → #1df0d7 → #b5faf6).
  It lights 120 ms after the line settles. No flat-blue punch words and no underlines.
- UI text is Figtree. Labels are Geist Mono (uppercase with tracking for labels, normal case
  for code or agent output). Signal cyan #3df2e0 is for live state and mono labels only.
- Ground is ink #0a0a0a, raised surfaces #131313, hairlines #262626.
- Keep the video type floor at 28 px or more.

**Motion**
- Ease out `cubic-bezier(.22,1,.36,1)` for entrances. Ease inOut `(.65,0,.35,1)` for A→B
  moves already on screen.
- Headlines enter word by word: 260 ms each, 80 ms stagger, 0.3 em rise.
- Hold each line for at least 0.6 s plus 0.3 s per word.
- No overshoot, spring, bounce, stepped "pop" or elastic. Copying a Moment's overshoot keys
  breaks the brand.
- One move at a time.
- Use brand signatures where they fit: light sweep (640 ms), converge (900 ms, 12 ms
  stagger), mono-label scramble (40 ms per character, 32 characters or fewer), counter roll,
  log line.
- Banned: world roll or spin exits, whip pans as default seams, bursts toward the camera,
  dives into rebuilt numbers that replace the real UI, decorative underlines.

**Showing the product** (the most important rule)
- The window stays flat and readable while the UI acts. 3D is allowed only as an entrance
  that settles flat.
- For every action, the camera pushes in on the exact control (about 2.6× of a 1350 px wide
  window) as the cursor arrives, so the real cursor and click ring are visible. It holds
  through the click, then pulls back to frame the result (about 1.5–1.7×).
- The line sits in a band above the window, with the speaking agent beside it. It never sits
  on the UI. Agents never cover product content.
- Skip dead stretches by trimming recording clips (`data-media-start`) and speeding them up
  (`data-playback-rate` up to 1.3). Never replace real UI with a rebuilt mock.

**Seams and sound**
- Cut between scenes inside one continuous camera move. Product scenes share a camera key
  table: the last key of a scene equals the first key of the next, with negative or
  past-the-end times. See `assets/scene-core.js`.
- Music is sparse electronic at 90–110 bpm with no drop and no riser into the logo. Put each
  scene start on the beat grid (enter the track on a beat via `data-media-start`).
- Sound effects are clicks on the real clicks only. No whooshes and no impact on the logo.
- The end card is the brand's: the headline word by word over the product UI, then the agents
  converge into the symbol, the wordmark wipes in, and `compozy.com` holds for 2 s or more.

## Procedure

1. Write the plan as `compositions/film.json` (beats, lines, clicks, camera keys) before any
   HTML. Story shape: a hook joke with the agents, the reveal, one beat per product action,
   then the end card.
2. Build one composition per beat, using the helpers in `assets/scene-core.js` (brand eases,
   camera, word entrances). Generated markup (agent SVGs) is inlined, not loaded at runtime.
3. Check with `npx hyperframes check --json` and the moment-film gate
   (`film-gate.mjs --project .`), then `--beats <changed>` after each fix. Take stills of every
   click moment and every seam ±0.2 s, and look at them as a viewer: can you read the UI, and
   can you see where the click happened?

Done when the gate and the check pass, each product beat's still shows the clicked control
with its cursor and ring, and no frame shows a line over UI content.

## References

- When choosing type, colour, motion or sound values: `references/brand-video.md`.
- When a pattern seems tempting, check the matching rejected attempt in
  `references/lessons.md` first.
- Worked example (the approved second version): `~/.hyperframes-studio/New video`. See its `compositions/film.json`,
  the per-scene `KEYS` tables, and `compositions/endcard.html` for the converge end card.
