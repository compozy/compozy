# Lessons from the "session file changes" film (2026-11-13)

Each item is something tried, what the person said, and what replaced it.

| Tried | Feedback | Do instead |
| --- | --- | --- |
| Hook with a flat-blue 270 px "merging?" at weight 600 and a gradient underline growing under it (a ported Moment) | "this underline is horrible, and these fonts don't match the brand at all" | Instrument Sans 400 at −3%; the emphasis word lights with `--gradient-brand` after the line settles; no underline |
| Fonts and colours taken from the HyperFrames brand kit (instrumentSans 450/500, accent #1F87FC flat) | same | Read `packages/brand` and `packages/ui/src/tokens.css` first; the kit is a website scrape |
| Reveal ended with the whole world rolling −79° counter-clockwise, then a whip pan, a burst toward the camera and a vertical whip | "this everything-spinning-away effect is exactly the cliché I said not to do" | One continuous camera move over the same window across the seam; 3D only as an entrance that settles flat |
| Recording on a tilted 3D plane, a 7× dive into a rebuilt "+729 −333" odometer, the diff cropped full-bleed, speech bubbles over the UI | "the product part hides it and doesn't show it properly, it doesn't even show where the user clicks, everywhere" | Flat, readable window. For each action, push in on the clicked control (cursor and click ring visible), then pull back to the result. Line in a band above the window, agent beside the line |
| Overshoot and stepped "pop" entrances from Moments (M994 punch glyphs, M1172 stepped rises, bubbles scaling to 1.04) | (brand: "Things settle, nothing bounces") | Ease out 260 ms, 80 ms stagger, 0.3 em rise |
| 130 bpm track with a drop, whooshes on every seam, an impact on the logo | (brand sound rules) | 100 bpm sparse track with no drop; clicks only on the real clicks |

## What worked and stays

- The joke: "Still reading your files before merging?", then the seven agents line up, merge-gate
  confesses in mono ("lgtm. didn't open a single file."), the others side-eye it, and "We respect that."
- Agents as speakers of each product line, perched beside the headline band, with their eyes looking and blinking.
- The end card: the agents climb onto the product window, then converge into the Compozy symbol; the wordmark wipes in; compozy.com.
- Scene starts on the music's beat grid; the click sounds land on the recording's click-ring frames.

## Mechanics that bit

- GSAP `textContent: ' '` (or a no-break space) renders "0": never tween whitespace through `textContent`; leave space spans untouched.
- A scene whose elements all start at opacity 0 fails the gate's "no empty frames" at its first frame: start entering elements at 0.35 opacity (the brand's converge start value) or keep the first word visible.
- The headline band's ground gradient does not stop the gate flagging "words over another picture" when the camera zooms high on the window; bring the line in after that zoom.
- The CleanShot recording is 240 fps, 2704 × 1756 with a macOS menubar: transcode to 30 fps and crop the 60 px menubar before use; it skips 3 blank frames after the Files click (26.8–27.0 s), so cut around them.
- Don't measure the DOM inside timeline callbacks (lint `gsap_callback_dom_measurement`); use fixed composition coordinates.
