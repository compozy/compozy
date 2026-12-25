import type { SessionSideItem } from "../adapters/session-side-api";
import type { SessionSideHeaderModel } from "../components/side-chat/session-side-header-model";
import type { SessionPayload } from "../types";
import { sessionFixtures } from "./fixtures";

/**
 * Side chat fixtures, shared by the side panel prototype and its Vitest cases (`_tests.md` S3).
 */

/** A root user session that holds side chats; its badge drives the main status chip. */
export const sideChatMainSessionFixture: SessionPayload = {
  ...sessionFixtures[1]!,
  id: "sess-7f2a91c04b1e",
  name: "Refactor the agent session config",
  type: "user",
  lineage: undefined,
  archived_at: null,
  state: "active",
  badge: "running",
};

/** The main session with `badge` (and `state`) as given, for the status chip states. */
export function sideChatMainSession(
  badge: SessionPayload["badge"],
  state: SessionPayload["state"] = "active"
): SessionPayload {
  return { ...sideChatMainSessionFixture, badge, state };
}

export function sideChatItemFixture(
  overrides: Partial<SessionSideItem> & Pick<SessionSideItem, "id" | "name">
): SessionSideItem {
  return {
    agent_name: sideChatMainSessionFixture.agent_name,
    badge: "idle",
    has_failure: false,
    last_reply_revision: 0,
    owned_subagent_count: 0,
    delete_family_revision: `family-${overrides.id}`,
    state: "active",
    prompting: false,
    pending_permission_count: 0,
    pending_clarify_count: 0,
    archived_at: null,
    created_at: "2026-11-19T15:02:11Z",
    updated_at: "2026-11-19T15:04:40Z",
    ...overrides,
  } satisfies SessionSideItem;
}

/** Answering, newest first. */
export const sideChatAnsweringFixture = sideChatItemFixture({
  id: "sess-41d0c2e9aa73",
  name: "Why the refactor touches config file",
  prompting: true,
  badge: "running",
});

export const sideChatIdleFixture = sideChatItemFixture({
  id: "sess-9b3e7c11d020",
  name: "Permission enum validation",
  updated_at: "2026-11-19T14:10:02Z",
});

/** Waits on a permission: the head toggle shows the attention dot (US-004.EC-1). */
export const sideChatPermissionFixture = sideChatItemFixture({
  id: "sess-2c8a4f61be90",
  name: "Can we drop the legacy loader?",
  pending_permission_count: 1,
  badge: "waiting-for-auth",
  updated_at: "2026-11-19T15:05:12Z",
});

/** Waits on a clarifying answer. */
export const sideChatClarifyFixture = sideChatItemFixture({
  id: "sess-5e17b09d33c4",
  name: "Which migration runs first?",
  pending_clarify_count: 1,
  badge: "waiting-for-input",
  updated_at: "2026-11-19T15:05:30Z",
});

/** Released while idle: sending resumes it (US-007.EC-1). */
export const sideChatStoppedFixture = sideChatItemFixture({
  id: "sess-8d61e2a7f415",
  name: "What does compactReplay do?",
  state: "stopped",
  badge: "stopped",
  updated_at: "2026-11-19T13:44:51Z",
});

/** Closed earlier: listed only with `archived=true` (the delete confirmation line). */
export const sideChatArchivedFixture = sideChatItemFixture({
  id: "sess-0a9c3d5b7e21",
  name: "Earlier question",
  state: "stopped",
  badge: "stopped",
  archived_at: "2026-11-19T12:00:00Z",
  updated_at: "2026-11-19T12:00:00Z",
});

export const sideChatListFixture: SessionSideItem[] = [
  sideChatAnsweringFixture,
  sideChatIdleFixture,
  sideChatStoppedFixture,
];

/** Twenty-four side chats: the switcher scrolls and lists every one (US-006.EC-1). */
export const sideChatLongListFixture: SessionSideItem[] = Array.from({ length: 24 }, (_, index) =>
  sideChatItemFixture({
    id: `sess-long-${String(index).padStart(2, "0")}`,
    name: `Side question ${index + 1}`,
    updated_at: new Date(Date.UTC(2026, 10, 19, 15, 0, 0) - index * 60_000).toISOString(),
  })
);

/** The question a side chat opened with, as the `opening` and `failed` states show it. */
export const sideChatQuestionFixture = "why does the refactor touch config_agent_session.go?";

const ignore = () => undefined;

/** A header model on `sideChatListFixture` with inert actions; `overrides` set the state shown. */
export function sideChatHeaderModelFixture(
  overrides: Partial<SessionSideHeaderModel> = {}
): SessionSideHeaderModel {
  return {
    sides: sideChatListFixture,
    drafts: [],
    current: { kind: "side", side: sideChatListFixture[0]! },
    seenReplyRevisionById: {},
    readOnly: false,
    renaming: false,
    closed: [sideChatArchivedFixture],
    closedStatus: "ready",
    onClosedRetry: ignore,
    closedOpen: false,
    onClosedOpenChange: ignore,
    onSelectSide: ignore,
    onSelectDraft: ignore,
    onNew: ignore,
    onHide: ignore,
    onRenameStart: ignore,
    onRenameCommit: () => null,
    onRenameCancel: ignore,
    onStop: ignore,
    onPromote: ignore,
    onClose: ignore,
    onDelete: ignore,
    onReopen: ignore,
    ...overrides,
  };
}
