import { storyWorkspaceIds } from "@/storybook/fintech-scenario";

import type { SessionPayload, SessionSearchMatch, SessionSearchTargetMatch } from "../types";
import { primarySessionFixture } from "./fixtures";

const MINUTE_MS = 60_000;
const HOUR = 60;
const DAY = 24 * HOUR;
const NOW = Date.now();

function ago(minutes: number): string {
  return new Date(NOW - minutes * MINUTE_MS).toISOString();
}

/** One message as the search reads it. */
export interface SearchableMessage {
  readonly sequence: number;
  readonly author: SessionSearchMatch["author"];
  readonly at: string;
  readonly text: string;
  /** The other session that sent it. */
  readonly senderTitle?: string;
  /** The child session that holds it. */
  readonly child?: { readonly id: string; readonly title: string; readonly agentName: string };
}

/** A file or a command that a session used, at its last use. */
export type SearchableTarget = Pick<
  SessionSearchTargetMatch,
  "sequence" | "kind" | "action" | "target" | "uses" | "at"
>;

/** A session with what was said in it. */
export interface SearchableSession {
  readonly session: SessionPayload;
  readonly messages: readonly SearchableMessage[];
  readonly targets?: readonly SearchableTarget[];
}

/** The projects of the search fixtures, by the name that a row shows. */
export const sessionSearchProjects = {
  compozy: storyWorkspaceIds.hq,
  worqio: storyWorkspaceIds.product,
  proto: storyWorkspaceIds.growth,
} as const;

/** The projects of the list, by the name that a group and a row show. */
export const sessionListSearchProjects: readonly { id: string; name: string }[] = [
  { id: sessionSearchProjects.compozy, name: "compozy" },
  { id: sessionSearchProjects.worqio, name: "worqio-platform" },
  { id: sessionSearchProjects.proto, name: "proto" },
];

function searchSession(
  id: string,
  name: string,
  minutes: number,
  patch: Partial<SessionPayload> & { project?: keyof typeof sessionSearchProjects } = {}
): SessionPayload {
  const { project = "compozy", ...facts } = patch;
  return {
    ...primarySessionFixture,
    id,
    name,
    workspace_id: sessionSearchProjects[project],
    agent_name: "general",
    badge: "done",
    state: "stopped",
    lineage: null,
    children: null,
    subagent_summary: null,
    updated_at: ago(minutes),
    created_at: ago(minutes + 40),
    ...facts,
  };
}

function said(
  sequence: number,
  author: SearchableMessage["author"],
  minutes: number,
  text: string,
  origin: Pick<SearchableMessage, "senderTitle" | "child"> = {}
): SearchableMessage {
  return { sequence, author, at: ago(minutes), text, ...origin };
}

/** The conversation that the search for "gateway timeout" opens. */
export const searchedSessionFixture: SearchableSession = {
  session: searchSession(
    "search-websocket",
    "Diagnose /api/live/ws WebSocket failure in staging",
    6 * DAY,
    { project: "worqio", archived_at: ago(6 * DAY - 5) }
  ),
  messages: [
    said(
      12,
      "operator",
      6 * DAY + 90,
      "The live socket in staging closes after 60 seconds, every time. It works on my machine. I think it is the gateway idle timeout, not our code. Can you check before we touch the client?"
    ),
    said(
      31,
      "agent",
      6 * DAY + 82,
      "The client receives close code `1006` at 60.0 s, with no frame before it. The daemon log shows no close, so something between the two ends the connection."
    ),
    said(
      48,
      "agent",
      6 * DAY + 74,
      "You are right. The gateway has `idle_timeout: 60s` and `/api/live/ws` sends its first ping at 75 s. The connection is always idle at the limit.\n\n- **Fix in the gateway:** raise the timeout to 120 s for `/api/live/*`.\n- **Fix in the daemon:** send a ping each 30 s."
    ),
    said(
      52,
      "operator",
      6 * DAY + 60,
      "Do both. The ping protects people who run their own proxy."
    ),
    said(
      77,
      "agent",
      6 * DAY + 41,
      "Both changes are in staging. A socket stayed open for 14 minutes with no traffic. I added the timeout of the gateway to the runbook, next to the ping interval."
    ),
  ],
};

/** A conversation where another session wrote the message that matches. */
export const messagedSessionFixture: SearchableSession = {
  session: searchSession("search-merge", "Merge train and release: squash the pending PRs", 2, {
    agent_name: "orchestrator",
    badge: "running",
    state: "active",
  }),
  messages: [
    said(12, "operator", DAY, "Squash the pending PRs in order. Stop if main is red."),
    said(
      340,
      "session",
      5 * HOUR,
      "The gateway timeout is 120 s in staging now. You can run the E2E shard again.",
      { senderTitle: "Staging merge gate" }
    ),
  ],
};

/** The best result comes first, as the daemon would order them. */
export const sessionSearchFixtures: readonly SearchableSession[] = [
  {
    session: searchSession("search-raise", "Raise the gateway timeout for live sockets", 2 * DAY, {
      project: "worqio",
      agent_name: "code_implementer",
      badge: "idle",
      later: {
        parked_at: ago(2 * DAY),
        reason: "Wait for the staging window",
        return_at: ago(-2 * DAY),
        pending_messages: 0,
      },
    }),
    messages: [
      said(
        5,
        "operator",
        2 * DAY,
        "Prepare the production change. Do not apply it before the staging window on Friday."
      ),
    ],
  },
  {
    session: searchSession("search-runbook", "Runbook: gateway timeouts and retries", 9 * DAY, {
      project: "worqio",
      agent_name: "docs-writer",
      archived_at: ago(9 * DAY - 5),
    }),
    messages: [
      said(
        9,
        "agent",
        9 * DAY,
        "The runbook has one table for each gateway timeout: idle, read and write."
      ),
    ],
  },
  searchedSessionFixture,
  {
    session: searchSession("search-gate", "Staging merge gate", 80, {
      project: "worqio",
      agent_name: "release-captain",
    }),
    messages: [
      said(
        204,
        "agent",
        80,
        "Deploy 1482 is on hold. The gateway health check did not answer before the 30 s timeout. I try again in five minutes."
      ),
      said(
        180,
        "agent",
        4 * HOUR,
        "Deploy 1479 passed on the second attempt. The first one hit the gateway timeout."
      ),
    ],
  },
  {
    session: searchSession("search-batch", "Staging bug batch: six fixes", 3 * DAY, {
      project: "worqio",
      agent_name: "release-captain",
      archived_at: ago(3 * DAY - 5),
    }),
    messages: [
      said(
        66,
        "agent",
        3 * DAY,
        "The directory request never returns. After the 60 s timeout the gateway answers 504, so the panel shows raw labels.",
        {
          child: {
            id: "search-batch-labels",
            title: "Fix Agents directory labels and hierarchy panel",
            agentName: "code_implementer",
          },
        }
      ),
    ],
  },
  messagedSessionFixture,
  {
    session: searchSession(
      "search-archive",
      "Archived list shows children flat instead of nested",
      4,
      { badge: "waiting-for-input", state: "active" }
    ),
    messages: [
      said(
        3,
        "operator",
        38,
        "Quero que uma sessão antiga apareça na busca mesmo quando ela está arquivada."
      ),
      said(
        8,
        "agent",
        30,
        "The archive drops parents that are not archived, so their children land as roots."
      ),
    ],
  },
  {
    session: searchSession("search-gallery", "Proto: gallery comments pagination", 7 * DAY, {
      project: "proto",
      agent_name: "open-design-designer",
      archived_at: ago(7 * DAY - 5),
    }),
    messages: [
      said(
        4,
        "operator",
        7 * DAY,
        "The brand color looks too loud in the gallery. Use the quiet orange from tokens.css."
      ),
    ],
  },
];
