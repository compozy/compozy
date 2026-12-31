import { HttpResponse } from "msw";

import { compozyApiMock } from "@/storybook/openapi-msw";
import { sessionNotFoundResponse } from "../../mocks/session-not-found";

import type { SessionPayload } from "../../types";
import { minutesAgo, sidebarSession, withSubagents } from "./session-sidebar-fixtures";

/** Issue #919: one parent per branch shape — children only, subagents only, both, many. */
export const BRANCH_SESSIONS: SessionPayload[] = [
  minutesAgo(sidebarSession("sess-docs", "Rewrite onboarding docs", "writer", "done"), 2),
  minutesAgo(
    sidebarSession("sess-docs-api", "Draft API reference", "writer", "running", "sess-docs"),
    3
  ),
  minutesAgo(
    sidebarSession("sess-docs-faq", "Collect FAQ answers", "research", "failed", "sess-docs"),
    5
  ),
  minutesAgo(
    withSubagents(
      sidebarSession("sess-audit", "Audit payment webhooks", "claude", "running"),
      2,
      5
    ),
    1
  ),
  minutesAgo(
    withSubagents(sidebarSession("sess-ship", "Ship checkout v2", "claude", "running"), 3, 8),
    0
  ),
  minutesAgo(
    sidebarSession("sess-ship-qa", "QA the checkout flow", "qa", "running", "sess-ship"),
    1
  ),
  minutesAgo(
    sidebarSession("sess-ship-copy", "Polish checkout copy", "writer", "done", "sess-ship"),
    6
  ),
  minutesAgo(
    withSubagents(
      sidebarSession("sess-migrate", "Migrate the session store", "codex", "done"),
      6,
      24,
      1
    ),
    9
  ),
];

/**
 * Issue #1732: a parent with ten children in list order, where the 8th is working and the 9th
 * needs you — both past the six-row cap.
 */
export const ACTIVE_CHILD_SESSIONS: SessionPayload[] = [
  minutesAgo(sidebarSession("sess-release", "Cut the v0.8 release", "claude", "running"), 0),
  ...(
    [
      ["Bump the changelog", "done"],
      ["Tag the release candidate", "done"],
      ["Audit open pull requests", "idle"],
      ["Refresh the screenshots", "done"],
      ["Check the migration notes", "done"],
      ["Update the docs site", "idle"],
      ["Verify installer checksums", "done"],
      ["Fix the flaky tab-switch test", "running"],
      ["Confirm the migration window", "waiting-for-input"],
      ["Smoke-test the desktop app", "done"],
    ] as const
  ).map(([name, badge], index) =>
    minutesAgo(
      sidebarSession(`sess-release-${index + 1}`, name, "codex", badge, "sess-release"),
      index + 1
    )
  ),
];

const TITLES = [
  "Map webhook retry paths",
  "Check idempotency keys",
  "Review refund edge cases",
  "Profile the ledger writes",
  "Trace failed captures",
  "Verify currency rounding",
  "Draft the migration plan",
  "Backfill audit rows",
];
// A mixed set: working, waiting, done, failed, idle (delivered, child quiet), queued.
const STATES = [
  { status: "running" },
  { status: "waiting" },
  { status: "running" },
  { status: "completed" },
  { status: "failed" },
  { status: "completed", child_activity: "idle", delivery: "delivered" },
  { status: "queued" },
] as const;

const LOADED_AT = Date.now();

function subagent(parentId: string, index: number) {
  const state = STATES[index % STATES.length]!;
  const { status } = state;
  // Relative to story load, so Working ticks from minutes ago and Done freezes at a real span.
  const startMs = LOADED_AT - (index + 2) * 90_000;
  const at = new Date(startMs).toISOString();
  const settledAt = new Date(startMs + 45_000 + index * 7_000).toISOString();
  return {
    subagent_id: `${parentId}-sub-${index}`,
    workspace_id: "ws-product",
    parent_session_id: parentId,
    parent_turn_id: "turn-1",
    child_session_id: `${parentId}-child-${index}`,
    origin: "delegated",
    provider_tool_call_id: null,
    title: `${TITLES[index % TITLES.length]} ${index + 1}`,
    role: "",
    status,
    work_state: status === "completed" ? "result_available" : "working",
    progress: "",
    result: null,
    result_preview: "",
    result_truncated: false,
    error: null,
    delivery: "delivery" in state ? state.delivery : "none",
    ...("child_activity" in state ? { child_activity: state.child_activity } : {}),
    depth: 1,
    wait_timed_out: false,
    archived_at: null,
    runtime: { agent: "coder", provider: "claude", model: "", reasoning_effort: "", speed: "" },
    started_at: status === "queued" ? null : at,
    settled_at: status === "completed" || status === "failed" ? settledAt : null,
    created_at: at,
    updated_at: at,
  };
}

/**
 * Subagent action parity: one parent whose roster covers each row kind and state. Rows: live,
 * settled and isolated with a branch and pull request, failed and needing you, provider-native,
 * and archived (shown here so its Unarchive verb can be seen; the daemon hides it by default).
 */
export const PARITY_SESSIONS: SessionPayload[] = [
  minutesAgo(
    withSubagents(
      sidebarSession("sess-parity", "Harden the payments rail", "claude", "running"),
      2,
      5,
      1,
      1
    ),
    0
  ),
  minutesAgo(sidebarSession("sess-notes", "Write the release notes", "writer", "done"), 4),
  minutesAgo(sidebarSession("sess-triage", "Triage flaky checkout tests", "qa", "idle"), 7),
];

/** The Archived shelf: an archived parent whose settled subagents were archived with it. */
export const ARCHIVED_PARITY_SESSIONS: SessionPayload[] = [
  {
    ...minutesAgo(
      withSubagents(
        sidebarSession("sess-parity-archived", "Retire the legacy ledger", "claude", "stopped"),
        0,
        3,
        1
      ),
      30
    ),
    archived_at: new Date(LOADED_AT - 600_000).toISOString(),
  },
  {
    ...minutesAgo(
      sidebarSession("sess-old-notes", "Draft the v0.7 notes", "writer", "stopped"),
      90
    ),
    archived_at: new Date(LOADED_AT - 3_600_000).toISOString(),
  },
];

/**
 * The Archived shelf with an archived subagent session of the active parent: the shelf lists it
 * under that parent, read as a context row, because the parent's subagent list hides it.
 */
const archivedSubagentSession = minutesAgo(
  sidebarSession("sess-backfill", "Backfill audit rows", "claude", "done", "sess-parity"),
  2
);
export const ARCHIVED_SHELF_SESSIONS: SessionPayload[] = [
  {
    ...archivedSubagentSession,
    state: "stopped",
    lineage: { ...archivedSubagentSession.lineage!, kind: "spawn", spawn_role: "subagent" },
    archived_at: new Date(LOADED_AT - 120_000).toISOString(),
  },
  ...ARCHIVED_PARITY_SESSIONS,
];

const PARITY_WORKTREE = {
  id: "wt-5d1a7c0e",
  name: "refund-edge-cases-3f9a0c12",
  branch: "run/refund-edge-cases-3f9a0c12",
  base_ref: "origin/main",
  base_sha: "4be1c9d2a7f0e6b13c5d8e9f0a1b2c3d4e5f6a7b",
  path: "/w/refund-edge-cases-3f9a0c12",
  head_sha: "9c41e07",
  commits_ahead: 3,
  dirty_files: 0,
  observed_at: new Date(LOADED_AT - 60_000).toISOString(),
  pull_request_status: "open",
  pull_request: {
    url: "https://github.com/compozy/compozy/pull/731",
    number: 731,
    state: "open",
  },
};

const PARITY_ROWS = [
  { title: "Map webhook retry paths", status: "running" },
  {
    title: "Review refund edge cases",
    status: "completed",
    isolation: "worktree",
    worktree: PARITY_WORKTREE,
  },
  { title: "Trace failed captures", status: "failed", attention_dismissible: true },
  { title: "Explore the ledger schema", status: "running", origin: "provider_native" },
  {
    title: "Backfill audit rows",
    status: "completed",
    archived_at: new Date(LOADED_AT - 120_000).toISOString(),
  },
] as const;

function paritySubagent(index: number) {
  const { title, status, ...patch } = PARITY_ROWS[index]!;
  const base = subagent("sess-parity", index);
  const settled = status === "completed" || status === "failed";
  return {
    ...base,
    subagent_id: `sub-${index + 1}`,
    title,
    status,
    work_state: status === "completed" ? "result_available" : "working",
    settled_at: settled ? new Date(Date.parse(base.created_at) + 95_000).toISOString() : null,
    ...patch,
  };
}

/**
 * The list route, paged by `limit` and an offset cursor, sized by each parent's summary, and the
 * detail read the Archived shelf makes for an off-shelf parent.
 */
export const SUBAGENT_BRANCH_HANDLERS = [
  compozyApiMock.get("/api/workspaces/{workspace_id}/sessions/{session_id}", ({ params }) => {
    const session = PARITY_SESSIONS.find(row => row.id === params.session_id);
    return session
      ? HttpResponse.json({ session } as never)
      : sessionNotFoundResponse(String(params.session_id));
  }),
  compozyApiMock.get(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/subagents",
    ({ params, request }) => {
      if (params.session_id === "sess-parity-archived") {
        const archivedAt = new Date(LOADED_AT - 600_000).toISOString();
        return HttpResponse.json({
          subagents: [1, 2, 4].map(index => ({
            ...paritySubagent(index),
            parent_session_id: "sess-parity-archived",
            archived_at: archivedAt,
          })),
        } as never);
      }
      if (params.session_id === "sess-parity") {
        return HttpResponse.json({
          subagents: PARITY_ROWS.map((_, index) => paritySubagent(index)),
        } as never);
      }
      const parent = BRANCH_SESSIONS.find(session => session.id === params.session_id);
      const total = parent?.subagent_summary?.total ?? 0;
      const search = new URL(request.url).searchParams;
      const limit = Number(search.get("limit") ?? 200);
      const from = Number(search.get("cursor") || 0);
      const to = Math.min(total, from + limit);
      return HttpResponse.json({
        subagents: Array.from({ length: to - from }, (_, offset) =>
          subagent(String(params.session_id), from + offset)
        ),
        ...(to < total ? { next_cursor: String(to) } : {}),
      } as never);
    }
  ),
];
