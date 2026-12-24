/**
 * What the sessions of the list draft say. The rows come from `session-list-filter-kit`; this file
 * adds their messages, the files and commands they used, and four more sessions.
 */
import type { SessionPayload } from "@/systems/session/types";

import { ACTIVE, ARCHIVED } from "../session-list-filter-kit/fixtures";
import type { CorpusMessage, CorpusSession, CorpusTarget } from "./types";

const HOUR = 60;
const DAY = 24 * HOUR;
const NOW = Date.now();

export function ago(minutes: number): string {
  return new Date(NOW - minutes * 60_000).toISOString();
}

const KIT = new Map([...ACTIVE, ...ARCHIVED].map(session => [session.id, session]));

function kit(id: string): SessionPayload {
  const session = KIT.get(id);
  if (!session) throw new Error(`Missing the session ${id} in the list fixtures`);
  return session;
}

function extra(
  id: string,
  from: string,
  patch: Partial<SessionPayload> & { name: string },
  minutes: number
): SessionPayload {
  return { ...kit(from), id, updated_at: ago(minutes), created_at: ago(minutes + 40), ...patch };
}

const WEBSOCKET: readonly CorpusMessage[] = [
  {
    sequence: 12,
    author: "operator",
    minutes: 6 * DAY + 90,
    text: "The live socket in staging closes after 60 seconds, every time. It works on my machine. I think it is the gateway idle timeout, not our code. Can you check before we touch the client?",
  },
  {
    sequence: 31,
    author: "agent",
    minutes: 6 * DAY + 82,
    text: "The client receives close code `1006` at 60.0 s, with no frame before it. The daemon log shows no close, so something between the two ends the connection.",
  },
  {
    sequence: 48,
    author: "agent",
    minutes: 6 * DAY + 74,
    text: "You are right. The gateway has `idle_timeout: 60s` and `/api/live/ws` sends its first ping at 75 s. The connection is always idle at the limit.\n\n- **Fix in the gateway:** raise the timeout to 120 s for `/api/live/*`.\n- **Fix in the daemon:** send a ping each 30 s.",
  },
  {
    sequence: 52,
    author: "operator",
    minutes: 6 * DAY + 60,
    text: "Do both. The ping protects people who run their own proxy.",
  },
  {
    sequence: 77,
    author: "agent",
    minutes: 6 * DAY + 41,
    text: "Both changes are in staging. A socket stayed open for 14 minutes with no traffic. I added the timeout of the gateway to the runbook, next to the ping interval.",
  },
];

const CHILD_LABELS = {
  title: "Fix Agents directory labels and hierarchy panel",
  agent: "code_implementer",
};

const CORPUS_ENTRIES: [SessionPayload, readonly CorpusMessage[], (readonly CorpusTarget[])?][] = [
  [
    kit("r4"),
    WEBSOCKET,
    [
      {
        sequence: 60,
        kind: "file",
        action: "Changed",
        target: "deploy/gateway/Caddyfile",
        uses: 4,
        minutes: 6 * DAY + 55,
      },
    ],
  ],
  [
    extra(
      "s-raise",
      "a3",
      {
        name: "Raise the gateway timeout for live sockets",
        later: {
          parked_at: ago(2 * DAY),
          reason: "Wait for the staging window",
          return_at: new Date(NOW + 2 * DAY * 60_000).toISOString(),
          pending_messages: 0,
        },
        badge: "idle",
      },
      2 * DAY
    ),
    [
      {
        sequence: 5,
        author: "operator",
        minutes: 2 * DAY,
        text: "Prepare the production change. Do not apply it before the staging window on Friday.",
      },
    ],
  ],
  [
    extra(
      "s-runbook",
      "r3",
      { name: "Runbook: gateway timeouts and retries", agent_name: "docs-writer" },
      9 * DAY
    ),
    [
      {
        sequence: 9,
        author: "agent",
        minutes: 9 * DAY,
        text: "The runbook has one table for each gateway timeout: idle, read and write.",
      },
    ],
  ],
  [
    kit("a10"),
    [
      {
        sequence: 204,
        author: "agent",
        minutes: 80,
        text: "Deploy 1482 is on hold. The gateway health check did not answer before the 30 s timeout. I try again in five minutes.",
      },
      {
        sequence: 180,
        author: "agent",
        minutes: 4 * HOUR,
        text: "Deploy 1479 passed on the second attempt. The first one hit the gateway timeout.",
      },
    ],
    [
      {
        sequence: 199,
        kind: "cmd",
        action: "Ran",
        target: "make gate",
        uses: 12,
        minutes: 95,
      },
    ],
  ],
  [
    { ...kit("r2"), name: "Staging bug batch: six fixes" },
    [
      {
        sequence: 66,
        author: "agent",
        minutes: 3 * DAY,
        child: CHILD_LABELS,
        text: "The directory request never returns. After the 60 s timeout the gateway answers 504, so the panel shows raw labels.",
      },
    ],
  ],
  [
    kit("a1"),
    [
      {
        sequence: 340,
        author: { from: "Staging merge gate" },
        minutes: 5 * HOUR,
        text: "The gateway timeout is 120 s in staging now. You can run the E2E shard again.",
      },
      {
        sequence: 12,
        author: "operator",
        minutes: DAY,
        text: "Squash the pending PRs in order. Stop if main is red.",
      },
    ],
    [
      {
        sequence: 300,
        kind: "cmd",
        action: "Ran",
        target: "make gate-full",
        uses: 3,
        minutes: 6 * HOUR,
      },
      {
        sequence: 310,
        kind: "file",
        action: "Read",
        target: "packages/ui/src/tokens.css",
        uses: 1,
        minutes: 6 * HOUR,
      },
    ],
  ],
  [
    kit("a2"),
    [
      {
        sequence: 3,
        author: "operator",
        minutes: 38,
        text: "Quero que uma sessão antiga apareça na busca mesmo quando ela está arquivada.",
      },
      {
        sequence: 8,
        author: "agent",
        minutes: 30,
        text: "The archive drops parents that are not archived, so their children land as roots.",
      },
    ],
    [
      {
        sequence: 20,
        kind: "file",
        action: "Changed",
        target: "web/src/systems/session/lib/session-list-threads.ts",
        uses: 9,
        minutes: 26,
      },
    ],
  ],
  [
    kit("r5"),
    [
      {
        sequence: 4,
        author: "operator",
        minutes: 7 * DAY,
        text: "The brand color looks too loud in the gallery. Use the quiet orange from tokens.css.",
      },
    ],
    [
      {
        sequence: 18,
        kind: "file",
        action: "Changed",
        target: "packages/ui/src/tokens.css",
        uses: 6,
        minutes: 7 * DAY,
      },
    ],
  ],
  [
    kit("a7"),
    [
      {
        sequence: 11,
        author: "operator",
        minutes: 41,
        text: "Comments on a draft must stay on the element, also after a reload.",
      },
    ],
    [
      {
        sequence: 30,
        kind: "file",
        action: "Read",
        target: "packages/ui/src/tokens.css",
        uses: 2,
        minutes: 41,
      },
    ],
  ],
  [
    kit("a5"),
    [
      {
        sequence: 6,
        author: "operator",
        minutes: 26,
        text: "Check if load more keeps the scroll position when a new page arrives.",
      },
    ],
  ],
  [
    kit("a11"),
    [
      {
        sequence: 2,
        author: "operator",
        minutes: 95,
        text: "Write the thread in my voice. Lead with the search feature.",
      },
    ],
  ],
];

/** The last talk of the sessions that no draft query finds, for the list without text. */
const LAST_TALK: Record<string, readonly [asked: string, answered: string]> = {
  maestro: [
    "Take the three open issues of today. One worktree for each.",
    "Two of the three are in review. The last one waits for its CI run.",
  ],
  a3: [
    "The migration reports success but changes no row. Find out why.",
    "The table has `FORCE ROW LEVEL SECURITY` and the migration role has no policy. The update sees zero rows.\n\nI added a policy for the role and a check that fails on zero rows.",
  ],
  a4: [
    "The app crashes on load after the hotkeys change.",
    "Two modules imported each other at load. I moved the key map to its own file, and the crash is gone.",
  ],
  a6: [
    "Write the spec for filters by model, type and agent.",
    "The spec has four stories and five slices. Two questions need your answer before I start.",
  ],
  a8: [
    "The agent does not find a tool when I ask in Portuguese.",
    "The tool index had English words only. It now folds accents and reads the localized names.",
  ],
  a9: [
    "Update the dependencies. Leave major versions out.",
    "31 packages are up to date. I left two major versions out.",
  ],
  auto1: [
    "Triage the new GitHub issues.",
    "Nine issues are new. Seven have a label and an owner. Two need more details.",
  ],
};

for (const [id, [asked, answered]] of Object.entries(LAST_TALK)) {
  const session = kit(id);
  const minutes = Math.round((NOW - Date.parse(session.updated_at)) / 60_000);
  CORPUS_ENTRIES.push([
    session,
    [
      { sequence: 1, author: "operator", minutes: minutes + 9, text: asked },
      { sequence: 2, author: "agent", minutes, text: answered },
    ],
  ]);
}

export const CORPUS: readonly CorpusSession[] = CORPUS_ENTRIES.map(
  ([session, messages, targets]) => ({
    session,
    messages: [...messages].sort((left, right) => left.sequence - right.sequence),
    targets,
  })
);

/** The session the reader opens from "gateway timeout". */
export const HERO_ID = "r4";
export const HERO_SEQUENCE = 12;
export const HERO_QUERY = "gateway timeout";

export function corpusSession(id: string): CorpusSession | undefined {
  return CORPUS.find(entry => entry.session.id === id);
}
