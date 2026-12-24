/** The conversation of the browser run. The bodies have the length and the format of agent reports. */
import { isOperator, OPERATOR } from "../../lib/team-run/activity-people";
import type { TeamMessage } from "../../lib/team-run/conversation-types";
import type { TeamImage, TeamRun } from "../../lib/team-run/types";
import { teamImages } from "./images";
import { MINUTE } from "./members";

interface FixtureMessage extends Pick<
  TeamMessage,
  "number" | "from" | "fromPanel" | "to" | "kind" | "open" | "headline" | "replyTo"
> {
  /** Minute of the run. */
  minute: number;
  body: string;
  /** IDs of the images of the run. */
  images?: readonly TeamImage["id"][];
}

const LONG_REVIEW = `Second read of the live view at \`4c1f0e2\`. Three points from the first round are fixed. One new point needs a decision.

## Fixed since the last round

1. **Soft text after a resize.** The page now asks for a new frame at the final size. Measured on a 2x screen: text edges match a normal browser after 380 ms.
2. **Lost clicks while the page moves.** Clicks wait for the new position and then arrive in order.
3. **Two frames at once.** The older frame is dropped before it draws.

## New point

A slow network keeps the last sharp frame for up to 4 seconds. The page looks frozen, although it still loads.

- Option A: show a thin progress line after 1 second.
- Option B: lower the sharpness while the page moves, and restore it at the end.

I prefer **A**. It is honest and does not touch the frame code.

## What I ran

| Check | Result |
|---|---|
| Scroll for 60 seconds | No dropped frame |
| Resize 40 times | Sharp each time |
| Slow network | The new point above |

Files: \`internal/browser/stream.go\`, \`web/src/systems/browser/live-view.tsx\`.`;

const WORKING: readonly FixtureMessage[] = [
  {
    number: 12,
    minute: 36,
    from: "ref-synara-panel",
    to: ["lead"],
    kind: "result",
    headline: "Synara never jumps because the page keeps its size while the panel moves.",
    body: "Synara keeps one page size and moves only the frame around it.\n\n- The page gets a new size **after** the person stops dragging.\n- A soft shadow hides the edge while it moves.\n\nCopy both. Avoid its fixed 480 px minimum.",
  },
  {
    number: 19,
    minute: 57,
    from: "review-fable",
    to: ["lead"],
    kind: "decision",
    headline:
      "The plan is approved with two changes: write the shared messages first, and split the window work.",
    body: "Approved with two changes.\n\n1. **Shared messages first.** Two members would write the same list otherwise.\n2. **Split the window work** from the start page. They touch different files.",
  },
  {
    number: 24,
    minute: 59,
    from: "lead",
    to: ["s1-stream", "s2-native", "s3-contracts", "s4-media-journal"],
    kind: "handoff",
    headline:
      "The build starts. s3-contracts writes the shared messages, and the others begin their first version.",
    body: "Build starts now. Read the plan in `_plan.md`.\n\n- `s3-contracts`: the shared messages, first.\n- `s1-stream`, `s2-native`: first version against the draft list.\n- `s4-media-journal`: no dependency, start now.",
  },
  {
    number: 61,
    minute: 98,
    from: "s4-media-journal",
    to: ["lead"],
    kind: "note",
    headline: "Images from a page are saved. Downloads are next.",
    body: "Images are saved with the page they came from. I take downloads next.",
    images: ["downloads"],
  },
  {
    number: 88,
    minute: 121,
    from: "s3-contracts",
    to: ["s1-stream", "s2-native"],
    kind: "handoff",
    headline: "The shared message list is ready: 14 messages that both sides use.",
    body: "The list is final at `a90be11`.\n\n- 14 messages, each with one owner.\n- `resize` now carries the final size **and** the screen density.\n\nPlease move from the draft list today.",
  },
  {
    number: 102,
    minute: 130,
    from: "review-fable",
    to: ["s1-stream", "lead"],
    kind: "problem",
    headline: "Text stays soft for seconds after a resize. The live view goes back for a fix.",
    body: "I return the live view with three points.\n\n1. Text is **soft after a resize**, until the next scroll.\n2. Clicks are lost while the page moves.\n3. Two frames can draw at once.\n\nPoint 1 is the one a person sees first.",
    images: ["sharp"],
  },
  {
    number: 107,
    minute: 138,
    from: "lead",
    to: ["s1-stream"],
    kind: "decision",
    headline: "Fix the soft text first. The other two points can follow in the same change.",
    body: "Agreed with review-fable. Take point 1 first, then 2 and 3 in the same change.",
    replyTo: 102,
  },
  {
    number: 113,
    minute: 149,
    from: "s5-window",
    to: ["s1-stream"],
    kind: "question",
    headline: "Which size message is final? I wait for it before I continue the window.",
    body: "I need the final `resize` message before I continue. The draft one has no density. Is `a90be11` the version you will keep?",
  },
  {
    number: 118,
    minute: 156,
    from: "s6-home",
    to: ["lead"],
    kind: "note",
    headline: "The start page is ready. Saved tabs start after s5-window.",
    body: "The start page is ready. Saved tabs need the window, so I stop here and wait for `s5-window`.",
    images: ["start"],
  },
  {
    number: 126,
    minute: 176,
    from: "s1-stream",
    to: ["review-fable", "lead"],
    kind: "handoff",
    headline: "The blur after a resize is fixed, and the live view is ready for a second check.",
    body: "All three points are fixed at `4c1f0e2`.\n\n- Text is sharp again **380 ms** after a resize.\n- Clicks wait for the new position.\n- An old frame is dropped before it draws.",
    replyTo: 102,
    images: ["sharp"],
  },
  {
    number: 131,
    minute: 183,
    from: "review-fable",
    to: ["lead", "s1-stream"],
    kind: "decision",
    headline:
      "The three fixes are good. A slow network needs one more choice: show progress, or lower the sharpness.",
    body: LONG_REVIEW,
    replyTo: 126,
  },
  {
    number: 134,
    minute: 186,
    from: "s2-native",
    to: [OPERATOR],
    kind: "question",
    open: true,
    headline: "Should a page stay signed in when you move it to another window?",
    body: "The page keeps its sign-in only when both windows share one browser profile. I continue as soon as you choose. The question is also on the Overview.",
  },
  {
    number: 136,
    minute: 189,
    from: "s4-media-journal",
    to: ["lead"],
    kind: "note",
    headline: "The first download is saved with its page. The list of downloads is next.",
    body: "The first download is saved with its page. I write the list next and then the filter by day.",
  },
];

/** What the operator wrote in the panel. */
const SENT: FixtureMessage = {
  number: 137,
  minute: 192,
  from: OPERATOR,
  fromPanel: true,
  to: ["s1-stream"],
  kind: "note",
  headline: "Show a thin progress line on a slow network. Do not lower the sharpness.",
  body: "Show a thin progress line on a slow network. Do not lower the sharpness.",
  replyTo: 131,
};

const FINISHED: readonly FixtureMessage[] = [
  ...WORKING.filter(message => message.number !== 134 && message.number !== 136),
  {
    number: 391,
    minute: 648,
    from: "qa-lab",
    to: ["lead"],
    kind: "result",
    headline:
      "I used the browser for 1 h 40 min on three sites. Both small problems I found are fixed.",
    body: "Signed in to three test sites, scrolled, downloaded two files and moved the window between spaces.\n\n1. A menu stayed open after a move. **Fixed.**\n2. The download list showed the wrong day after midnight. **Fixed.**",
    images: ["window", "downloads", "start"],
  },
  {
    number: 405,
    minute: 662,
    from: "final-astra",
    to: ["lead"],
    kind: "decision",
    headline: "I approve the full change. Nothing is left for a later round.",
    body: "Read the full change once more after the last fix. **Approved.** No open point.",
  },
  {
    number: 412,
    minute: 684,
    from: "lead",
    to: [OPERATOR],
    kind: "result",
    headline: "Delivered in two pull requests. Two checks are left for you.",
    body: "Both pull requests are merged. Please look at a page on a Retina screen and on two monitors, and sign in to your own accounts once before you publish.",
  },
];

function toMessage(message: FixtureMessage, start: number): TeamMessage {
  const { minute, body, images = [], ...rest } = message;
  const at = start + minute * MINUTE;
  return {
    ...rest,
    type: "message",
    at,
    body: { text: body, truncated: false },
    receipts: message.to.flatMap(member =>
      isOperator(member) ? [] : [{ member, state: "read" as const }]
    ),
    // The image is as old as its message.
    images: teamImages(start).flatMap(image =>
      images.includes(image.id) ? [{ ...image, at }] : []
    ),
  };
}

/** The messages of a run, oldest first. `sent` adds the one that the operator wrote. */
export function teamMessages(run: TeamRun, { sent = false } = {}): readonly TeamMessage[] {
  const messages = run.state === "finished" ? FINISHED : sent ? [...WORKING, SENT] : WORKING;
  return messages.map(message => toMessage(message, run.startedAt ?? 0));
}
