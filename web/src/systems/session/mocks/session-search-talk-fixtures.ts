import { sessionListSearchFixtures } from "./session-list-search-fixtures";
import type {
  SearchableMessage,
  SearchableSession,
  SearchableTarget,
} from "./session-search-fixtures";

const MINUTE_MS = 60_000;
const HOUR = 60;
const DAY = 24 * HOUR;
const NOW = Date.now();

function ago(minutes: number): string {
  return new Date(NOW - minutes * MINUTE_MS).toISOString();
}

function used(
  sequence: number,
  action: SearchableTarget["action"],
  target: string,
  uses: number,
  minutes: number
): SearchableTarget {
  const kind = action === "execute" ? "command" : "file";
  return { sequence, kind, action, target, uses, at: ago(minutes) };
}

/** The files and the commands of the sessions, each at its last use. */
const TARGETS: Readonly<Record<string, readonly SearchableTarget[]>> = {
  "search-websocket": [used(60, "edit", "deploy/gateway/Caddyfile", 4, 6 * DAY + 55)],
  "search-gate": [used(199, "execute", "make gate", 12, 95)],
  "search-merge": [
    used(310, "read", "packages/ui/src/tokens.css", 1, 6 * HOUR),
    used(300, "execute", "make gate-full", 3, 6 * HOUR),
  ],
  "search-archive": [
    used(20, "edit", "web/src/systems/session/lib/session-list-threads.ts", 9, 26),
  ],
  "search-gallery": [used(18, "edit", "packages/ui/src/tokens.css", 6, 7 * DAY)],
  "search-canvas": [used(30, "read", "packages/ui/src/tokens.css", 2, 41)],
};

/** The last talk of the sessions that no story searches, for the preview without a text. */
const LAST_TALK: Readonly<Record<string, readonly [asked: string, answered: string]>> = {
  "search-maestro": [
    "Take the three open issues of today. One worktree for each.",
    "Two of the three are in review. The last one waits for its CI run.",
  ],
  "search-migration": [
    "The migration reports success but changes no row. Find out why.",
    "The table has `FORCE ROW LEVEL SECURITY` and the migration role has no policy. The update sees zero rows.\n\nI added a policy for the role and a check that fails on zero rows.",
  ],
  "search-hotkeys": [
    "The app crashes on load after the hotkeys change.",
    "Two modules imported each other at load. I moved the key map to its own file, and the crash is gone.",
  ],
  "search-filters": [
    "Write the spec for filters by model, type and agent.",
    "The spec has four stories and five slices. Two questions need your answer before I start.",
  ],
  "search-tools": [
    "The agent does not find a tool when I ask in Portuguese.",
    "The tool index had English words only. It now folds accents and reads the localized names.",
  ],
  "search-bump": [
    "Update the dependencies. Leave major versions out.",
    "31 packages are up to date. I left two major versions out.",
  ],
  "search-nightly": [
    "Triage the new GitHub issues.",
    "Nine issues are new. Seven have a label and an owner. Two need more details.",
  ],
};

const CANVAS_COMMENT: SearchableMessage = {
  sequence: 11,
  author: "operator",
  at: ago(41),
  text: "Comments on a draft must stay on the element, also after a reload.",
};

const LAUNCH_THREAD: SearchableMessage = {
  sequence: 2,
  author: "operator",
  at: ago(95),
  text: "Write the thread in my voice. Lead with the search feature.",
};

function messagesOf({ session, messages }: SearchableSession): readonly SearchableMessage[] {
  if (session.id === "search-canvas") return [CANVAS_COMMENT];
  if (session.id === "search-thread") return [LAUNCH_THREAD];
  const talk = LAST_TALK[session.id];
  if (talk === undefined) return messages;
  const [asked, answered] = talk;
  const end = Date.parse(session.updated_at);
  return [
    {
      sequence: 1,
      author: "operator",
      at: new Date(end - 9 * MINUTE_MS).toISOString(),
      text: asked,
    },
    { sequence: 2, author: "agent", at: session.updated_at, text: answered },
  ];
}

/** Every session of the search, with its conversation and with the files and commands it used. */
export const sessionSearchTalkFixtures: readonly SearchableSession[] =
  sessionListSearchFixtures.map(entry => ({
    session: entry.session,
    messages: messagesOf(entry),
    targets: TARGETS[entry.session.id],
  }));
