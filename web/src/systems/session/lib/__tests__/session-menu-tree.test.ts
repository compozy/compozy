// Invariant (UT-010): Always-on main session rows and Kanban cards expose instance-safe verbs
// (`Check now`, `Preview read`, `Pause`/`Resume`, `Labels…`, `Pin`/`Unpin`, `Move` folders+order,
// `New side chat`, `Open agent settings`, `Clear conversation`, `Archive agent…`, and `Restore
// agent` when archived) and NEVER expose raw `Stop`, `Fork`, `Move to Later`, `Archive session`,
// `Delete session`, or lineage/computer moves.
// Owning layer: lib (systems/session/lib).
import type { SessionInstanceSummaryPayload } from "@compozy/client-core/always-on";
import { describe, expect, it, vi } from "vitest";

import type { MenuTreeNode } from "@compozy/ui";

import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionPayload } from "../../types";
import { sessionMenuTree, type SessionMenuInput } from "../session-menu-tree";

function flattenIds(nodes: readonly MenuTreeNode[]): string[] {
  const ids: string[] = [];
  for (const node of nodes) {
    if (node.kind === "separator") continue;
    ids.push(node.id);
    if (node.kind === "sub" || node.kind === "group") {
      ids.push(...flattenIds(node.children));
    }
  }
  return ids;
}

describe("Session attention", () => {
  it("Should offer the session verb on always-on cards and the family verb on an idle parent", () => {
    const input = baseInput(makeAlwaysOnSession({ attention_acknowledgeable: true }));
    input.actions.onMarkSeen = vi.fn();
    input.actions.onMarkFamilySeen = vi.fn();
    expect(flattenIds(sessionMenuTree(input))).toContain("mark-seen");
    const parent = baseInput({
      ...primarySessionFixture,
      attention_dismissible: false,
      children: { total: 1, working: 0, waiting: 0, done: 0, in_review: 0, needs_you: 1 },
    });
    parent.actions = input.actions;
    const ids = flattenIds(sessionMenuTree(parent));
    expect(ids).toContain("mark-family-seen");
    expect(ids).not.toContain("mark-seen");

    // No mark can clear a failure of the provider's own subagent, so `unseen` leaves it out.
    parent.session = {
      ...parent.session,
      children: { total: 1, working: 0, waiting: 0, done: 1, in_review: 0, needs_you: 0 },
      subagent_summary: { total: 2, live: 0, attention: 0, failed: 1, most_urgent: "failed" },
    };
    expect(flattenIds(sessionMenuTree(parent))).not.toContain("mark-family-seen");

    parent.session = {
      ...parent.session,
      subagent_summary: {
        total: 2,
        live: 0,
        attention: 0,
        failed: 1,
        unseen: 1,
        most_urgent: "failed",
      },
    };
    expect(flattenIds(sessionMenuTree(parent))).toContain("mark-family-seen");
  });
});

function makeAlwaysOnSession(
  overrides: Partial<SessionPayload> = {},
  summaryOverrides: Partial<SessionInstanceSummaryPayload> = {}
): SessionPayload {
  return {
    ...primarySessionFixture,
    id: "sess-ao-1",
    agent_name: "triage-lead",
    instance_id: "ainst-1",
    lineage: undefined,
    state: "active",
    instance_summary: {
      active_schedules_count: 1,
      checks_enabled: true,
      daily_budget_exceeded: false,
      instance_id: "ainst-1",
      last_check_at: "2026-12-18T00:00:00Z",
      last_check_status: "ok",
      next_wake_at: "2026-12-18T08:00:00Z",
      pause_reason: "",
      pending_proposals_count: 1,
      pending_skill_reviews_count: 0,
      state: "active",
      unread_failures_count: 0,
      ...summaryOverrides,
    },
    ...overrides,
  };
}

function baseInput(
  session: SessionPayload,
  overrides: Partial<SessionMenuInput> = {}
): SessionMenuInput {
  return {
    session,
    testIdPrefix: "session-row",
    actions: {
      pendingAction: null,
      onRename: vi.fn(),
      onStop: vi.fn(),
      onArchive: vi.fn(),
      onUnarchive: vi.fn(),
      onDelete: vi.fn(),
      onMoveToLater: vi.fn(),
      onBackFromLater: vi.fn(),
      onPin: vi.fn(),
      onUnpin: vi.fn(),
    },
    onCopy: vi.fn(),
    onContinue: vi.fn(),
    onFork: vi.fn(),
    onSameSetup: vi.fn(),
    onLabels: vi.fn(),
    onMoveUnder: vi.fn(),
    onMoveToComputer: vi.fn(),
    onMoveToProfile: vi.fn(),
    profileTargets: [{ id: "work", name: "Work" }],
    clear: { canClear: true, request: vi.fn() },
    layout: {
      folders: [
        {
          id: "folder-1",
          name: "Ops",
          position: 0,
          workspace_id: "ws-compozy",
          profile_id: "default",
          session_count: 1,
          created_at: "2026-12-18T00:00:00Z",
          updated_at: "2026-12-18T00:00:00Z",
        },
      ],
      folderId: null,
      onMove: vi.fn(),
      onMoveUp: vi.fn(),
      onMoveDown: vi.fn(),
    },
    alwaysOn: {
      paused: session.instance_summary?.state === "paused",
      archived: session.archived_at !== null || session.instance_summary?.state === "archived",
      onCheckNow: vi.fn(),
      onPreviewRead: vi.fn(),
      onTogglePause: vi.fn(),
      onNewSideChat: vi.fn(),
      onOpenSettings: vi.fn(),
      onArchiveAgent: vi.fn(),
      onRestoreAgent: vi.fn(),
    },
    ...overrides,
  };
}

const FORBIDDEN_RAW_VERBS = [
  "stop",
  "fork",
  "continue",
  "same-setup",
  "new-from-this",
  "later",
  "back-from-later",
  "archive",
  "unarchive",
  "delete",
  "rename",
  "move-under",
  "move-to-profile",
  "move-to-computer",
];

describe("sessionMenuTree for always-on main sessions (UT-010)", () => {
  it("Should expose instance-safe verbs for an active always-on main and omit forbidden raw session verbs", () => {
    const session = makeAlwaysOnSession();
    const ids = flattenIds(sessionMenuTree(baseInput(session)));

    expect(ids).toEqual([
      "check-now",
      "preview-read",
      "pause-agent",
      "labels",
      "pin",
      "move",
      "folder",
      "folder-folder-1",
      "move-up",
      "move-down",
      "new-side-chat",
      "open-agent-settings",
      "clear",
      "archive-agent",
    ]);
    for (const forbidden of FORBIDDEN_RAW_VERBS) {
      expect(ids).not.toContain(forbidden);
    }
  });

  it("Should swap Pause for Resume when paused and Pin for Unpin when pinned", () => {
    const session = makeAlwaysOnSession(
      { pinned_at: "2026-12-18T00:30:00Z" },
      { state: "paused", pause_reason: "manual" }
    );
    const ids = flattenIds(sessionMenuTree(baseInput(session)));

    expect(ids).toContain("resume-agent");
    expect(ids).not.toContain("pause-agent");
    expect(ids).toContain("unpin");
    expect(ids).not.toContain("pin");
  });

  it("Should offer Restore agent and Open agent settings on archived always-on rows without raw unarchive/delete", () => {
    const archived = makeAlwaysOnSession(
      { archived_at: "2026-12-18T01:00:00Z", state: "stopped" },
      { state: "archived" }
    );
    const ids = flattenIds(sessionMenuTree(baseInput(archived)));

    expect(ids).toEqual(["restore-agent", "open-agent-settings"]);
    for (const forbidden of FORBIDDEN_RAW_VERBS) {
      expect(ids).not.toContain(forbidden);
    }
  });

  it("Should keep regular session menus unchanged when instance_summary is absent", () => {
    const regular: SessionPayload = {
      ...primarySessionFixture,
      id: "sess-reg-1",
      state: "active",
      instance_id: undefined,
      instance_summary: null,
    };
    const ids = flattenIds(sessionMenuTree(baseInput(regular, { alwaysOn: undefined })));

    expect(ids).toContain("stop");
    expect(ids).toContain("later");
    expect(ids).toContain("archive");
    expect(ids).toContain("delete");
    expect(ids).not.toContain("check-now");
    expect(ids).not.toContain("archive-agent");
  });
});
