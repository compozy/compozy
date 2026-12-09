// Suite: Continue on another computer — menu eligibility and move read models.
// Invariant: the menu offers the move exactly where the daemon accepts it; the dialog model, the
// ignored-files notes and the writers review derive their words and wire bodies from the
// session's `computer_move` and the preflight facts, never from a guess.
// The move adapter posts to the controller and both copies reread after the move; a move event on
// the stream seals the cached copy before the reread.
// Boundary IN: `sessionMenuTree`, `session-move-state`, `session-move-dialog-model`,
// `sessionMoveIgnoredNotes`, `startSessionMove` (fetch stubbed), `invalidateSessionMoveQueries`,
// `applySessionMoveEventsToCache` on a real QueryClient.
// Boundary OUT: rendering (components/__tests__/session-move-views.test.tsx).
import { QueryClient } from "@tanstack/react-query";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { MenuTreeNode } from "@compozy/ui";
import { expectFetchRequest, mockJsonResponse } from "@/test/fetch-test-utils";

import {
  computerMoveFixture,
  MOVE_IGNORED_WORKSPACE_ROOT,
  MOVE_IGNORED_WORKTREE,
  MOVE_TARGET_DEVBOX_CLONE,
  MOVE_TARGET_DEVBOX_DEFAULT,
  MOVE_TARGET_DEVBOX_DERIVED,
  MOVE_TARGET_DEVBOX_FALLBACK,
  MOVE_TARGET_DEVBOX_RELEASE,
  MOVE_TARGET_OFFLINE,
  MOVE_TARGET_STUDIO,
  MOVE_WRITERS_PAYLOAD,
} from "../../mocks/session-move-fixtures";
import { primarySessionFixture } from "../../mocks/fixtures";
import { startSessionMove } from "../../adapters/session-move-api";
import type { SessionPayload } from "../../types";
import { sessionKeys } from "../query-keys";
import { applySessionMoveEventsToCache, entriesSessionMoveEvents } from "../session-move-events";
import { invalidateSessionMoveQueries } from "../session-move-query-options";
import { sessionMenuTree, type SessionMenuInput } from "../session-menu-tree";
import { sessionMoveDialogModel, sessionMoveInitialTarget } from "../session-move-dialog-model";
import {
  sessionCanMoveToComputer,
  sessionMovedTargetName,
  sessionMovedWorktreeReason,
  sessionMoveEntry,
  sessionMoveIsSealed,
  sessionMoveReceiptStatus,
  sessionMoveRequestStatus,
  sessionMoveStatusPhase,
  sessionMoveWriters,
  sessionMoveWritersConfirmation,
} from "../session-move-state";
import { sessionMoveIgnoredNotes } from "../session-move-view";

const live: SessionPayload = {
  ...primarySessionFixture,
  id: "sess-9f3a1c",
  type: "user",
  state: "active",
  archived_at: null,
  lineage: undefined,
  instance_id: undefined,
  computer_move: undefined,
};

function menuInput(session: SessionPayload, onMoveToComputer = vi.fn()): SessionMenuInput {
  return {
    session,
    actions: {
      pendingAction: null,
      onRename: vi.fn(),
      onStop: vi.fn(),
      onArchive: vi.fn(),
      onUnarchive: vi.fn(),
      onDelete: vi.fn(),
    },
    testIdPrefix: "session-row",
    onCopy: vi.fn(),
    onFork: vi.fn(),
    onMoveToComputer,
  };
}

function findNode(nodes: readonly MenuTreeNode[], id: string): MenuTreeNode | undefined {
  for (const node of nodes) {
    if ("id" in node && node.id === id) return node;
    if ("children" in node && node.children) {
      const found = findNode(node.children, id);
      if (found) return found;
    }
  }
  return undefined;
}

function moveItem(session: SessionPayload, onMoveToComputer = vi.fn()) {
  return findNode(sessionMenuTree(menuInput(session, onMoveToComputer)), "move-to-computer");
}

describe("UT-060: session menu offers Continue on another computer", () => {
  it("Should offer it for a live top-level user session and open the host's handler", () => {
    const onMoveToComputer = vi.fn();
    const item = moveItem(live, onMoveToComputer);
    expect(item).toMatchObject({ kind: "item", label: "Continue on another computer…" });
    if (item?.kind !== "item") throw new Error("expected an item");
    item.onSelect?.();
    expect(onMoveToComputer).toHaveBeenCalledExactlyOnceWith(live);
  });

  it("Should offer it for a session on a remote computer", () => {
    expect(moveItem({ ...live, computerId: "cmp_dev" })).toBeDefined();
  });

  it("Should offer it again after an aborted move and on an arrived session", () => {
    expect(
      moveItem({ ...live, computer_move: computerMoveFixture({ phase: "aborted" }) })
    ).toBeDefined();
    expect(
      moveItem({ ...live, computer_move: computerMoveFixture({ role: "target", phase: "active" }) })
    ).toBeDefined();
  });

  it.each<[string, SessionPayload]>([
    ["archived", { ...live, archived_at: "2026-12-08T21:30:12Z" }],
    [
      "moved",
      { ...live, archived_at: "2026-12-08T21:30:12Z", computer_move: computerMoveFixture() },
    ],
    ["moving", { ...live, computer_move: computerMoveFixture({ phase: "exporting" }) }],
    ["spawned", { ...live, type: "spawned" }],
    ["always-on main", { ...live, instance_id: "inst_reviewer" }],
    [
      "subagent",
      {
        ...live,
        lineage: { ...primarySessionFixture.lineage!, spawn_role: "subagent", kind: "spawn" },
      },
    ],
    ["nested child", { ...live, lineage: primarySessionFixture.lineage }],
  ])("Should leave it out for a %s session", (_label, session) => {
    expect(sessionCanMoveToComputer(session)).toBe(false);
    expect(moveItem(session)).toBeUndefined();
  });

  it("Should leave it out of the moved copy's menu", () => {
    const nodes = sessionMenuTree({ ...menuInput(live), moved: { targetName: "devbox" } });
    expect(findNode(nodes, "move-to-computer")).toBeUndefined();
    expect(findNode(nodes, "moved-reason")).toMatchObject({
      label: "This session moved to devbox.",
    });
  });

  it("Should route the item to the upgrade or link prompt before the dialog", () => {
    expect(sessionMoveEntry({ pro: false, linked: true })).toBe("upgrade");
    expect(sessionMoveEntry({ pro: false, linked: false })).toBe("upgrade");
    expect(sessionMoveEntry({ pro: true, linked: false })).toBe("link");
    expect(sessionMoveEntry({ pro: true, linked: true })).toBe("dialog");
  });
});

describe("UT-062: move dialog view model", () => {
  it("Should show the empty state when no other computer is linked", () => {
    const model = sessionMoveDialogModel({ targets: [], selectedId: null });
    expect(model).toMatchObject({ empty: true, canSubmit: false, primaryLabel: "Move" });
  });

  it("Should never select an offline row", () => {
    const targets = [MOVE_TARGET_OFFLINE, MOVE_TARGET_DEVBOX_DEFAULT];
    expect(sessionMoveInitialTarget(targets, MOVE_TARGET_OFFLINE.computerId)).toBe(
      MOVE_TARGET_DEVBOX_DEFAULT.computerId
    );
    const model = sessionMoveDialogModel({ targets, selectedId: MOVE_TARGET_OFFLINE.computerId });
    expect(model.canSubmit).toBe(false);
    expect(model.primaryLabel).toBe("Move");
  });

  it("Should preselect the computer the agent named when it can take the session", () => {
    const targets = [MOVE_TARGET_DEVBOX_DEFAULT, MOVE_TARGET_STUDIO];
    expect(sessionMoveInitialTarget(targets, MOVE_TARGET_STUDIO.computerId)).toBe(
      MOVE_TARGET_STUDIO.computerId
    );
    expect(sessionMoveInitialTarget(targets)).toBe(MOVE_TARGET_DEVBOX_DEFAULT.computerId);
  });

  it("Should name the target and show its default profile", () => {
    const model = sessionMoveDialogModel({
      targets: [MOVE_TARGET_DEVBOX_DEFAULT],
      selectedId: MOVE_TARGET_DEVBOX_DEFAULT.computerId,
    });
    expect(model).toMatchObject({
      canSubmit: true,
      primaryLabel: "Move to devbox",
      defaultProfile: "Work",
      releaseHold: null,
    });
  });

  it("Should offer Add project and move with the clone URL when the project is missing", () => {
    const model = sessionMoveDialogModel({
      targets: [MOVE_TARGET_DEVBOX_CLONE],
      selectedId: MOVE_TARGET_DEVBOX_CLONE.computerId,
    });
    expect(model.primaryLabel).toBe("Add project and move");
    expect(model.notes).toContainEqual({
      kind: "clone",
      originUrl: "github.com/pedro/storefront",
      path: "/home/pedro/code/storefront",
    });
  });

  it("Should offer Release and move with the file list for a kept-worktree hold", () => {
    const model = sessionMoveDialogModel({
      targets: [MOVE_TARGET_DEVBOX_RELEASE],
      selectedId: MOVE_TARGET_DEVBOX_RELEASE.computerId,
    });
    expect(model.primaryLabel).toBe("Release and move");
    expect(model.releaseHold?.files.map(file => file.path)).toEqual([
      "src/cart/apply-coupon.ts",
      "src/cart/cart-total.test.ts",
      "e2e/fixtures/coupons.json",
    ]);
  });

  it("Should add the derived branch and runtime fallback notes for the chosen computer", () => {
    const derived = sessionMoveDialogModel({
      targets: [MOVE_TARGET_DEVBOX_DERIVED],
      selectedId: MOVE_TARGET_DEVBOX_DERIVED.computerId,
    });
    expect(derived.notes).toContainEqual({
      kind: "derived-branch",
      branch: "fix/checkout-flake",
      derived: "fix/checkout-flake-moved-3f9a",
    });
    const fallback = sessionMoveDialogModel({
      targets: [MOVE_TARGET_DEVBOX_FALLBACK],
      selectedId: MOVE_TARGET_DEVBOX_FALLBACK.computerId,
    });
    expect(fallback.notes).toContainEqual({
      kind: "runtime-fallback",
      model: "claude-opus-5-5",
      fallback: "claude-sonnet-5-5",
    });
  });

  it("Should put the after-turn note first while a turn runs", () => {
    const model = sessionMoveDialogModel({
      targets: [MOVE_TARGET_DEVBOX_DEFAULT],
      selectedId: MOVE_TARGET_DEVBOX_DEFAULT.computerId,
      turnRunning: true,
      pullRequestLabel: "PR #412",
    });
    expect(model.notes[0]).toEqual({ kind: "after-turn" });
    expect(model.notes.at(-1)).toEqual({ kind: "pull-request", label: "PR #412" });
  });
});

describe("UT-066: ignored-files warning", () => {
  it("Should warn about counted ignored items on a managed worktree", () => {
    expect(sessionMoveIgnoredNotes(MOVE_IGNORED_WORKTREE)).toEqual([
      { kind: "ignored-deleted", count: 4, sizeLabel: "312 MB", partial: false },
      { kind: "ignored-not-copied" },
    ]);
  });

  it("Should keep the partial flag so the size reads as a lower bound", () => {
    const [warning] = sessionMoveIgnoredNotes({ ...MOVE_IGNORED_WORKTREE, partial: true });
    expect(warning).toMatchObject({ kind: "ignored-deleted", partial: true });
  });

  it("Should not warn when only regenerable folders exist", () => {
    expect(
      sessionMoveIgnoredNotes({ ...MOVE_IGNORED_WORKTREE, entries: 0, sizeLabel: "0 B" })
    ).toEqual([{ kind: "ignored-not-copied" }]);
  });

  it("Should not warn for a workspace-root session", () => {
    const notes = sessionMoveIgnoredNotes(MOVE_IGNORED_WORKSPACE_ROOT);
    expect(notes.map(note => note.kind)).toEqual(["checkout-keeps-changes", "ignored-not-copied"]);
  });
});

describe("UT-068: writers review and card receipts", () => {
  it("Should mark writers that started after the confirm as new", () => {
    expect(sessionMoveWriters(MOVE_WRITERS_PAYLOAD)).toEqual([
      { id: "proc_31a", name: "dev server", command: "npm run dev", kind: "process", isNew: false },
      {
        id: "term_2",
        name: "Terminal 2",
        command: "npm test -- --watch",
        kind: "terminal",
        isNew: true,
      },
    ]);
  });

  it("Should confirm the list on screen with its revision", () => {
    expect(sessionMoveWritersConfirmation(MOVE_WRITERS_PAYLOAD)).toEqual({
      writers_revision: 2,
      confirmed_writers: ["proc_31a", "term_2"],
    });
  });

  it.each([
    ["moved", "moved"],
    ["failed", "failed"],
    ["dismissed", "dismissed"],
    ["dismissed_by_input", "dismissed-by-message"],
    ["superseded", "superseded"],
    ["expired", "expired"],
  ])("Should map the %s card status to its receipt row", (wire, receipt) => {
    expect(sessionMoveReceiptStatus(wire)).toBe(receipt);
  });

  it("Should keep live card statuses out of the receipts", () => {
    expect(sessionMoveReceiptStatus("pending")).toBeNull();
    expect(sessionMoveReceiptStatus("confirmed")).toBeNull();
  });

  it("Should follow a confirmed card's move until it settles", () => {
    const request = {
      request_id: "mvr_1",
      reason: "Run the e2e suite on the bigger box.",
      continuation_prompt: "Run the full e2e suite.",
      created_at: "2026-12-08T21:00:00Z",
    };
    expect(sessionMoveRequestStatus({ ...request, status: "pending" }, null)).toBe("proposed");
    const confirmed = { ...request, status: "confirmed", move_id: "mv_01JF8Q2Z7K4T" };
    expect(
      sessionMoveRequestStatus(
        confirmed,
        computerMoveFixture({ phase: "pending", pending_reason: "turn" })
      )
    ).toBe("pending-after-turn");
    expect(
      sessionMoveRequestStatus(
        confirmed,
        computerMoveFixture({ phase: "pending", pending_reason: "writers_changed" })
      )
    ).toBe("writers-changed");
    expect(sessionMoveRequestStatus(confirmed, computerMoveFixture({ phase: "freezing" }))).toBe(
      "moving"
    );
  });
});

describe("Move status of the source copy", () => {
  it.each([
    [{ phase: "pending", pending_reason: "turn" }, "after-turn", false],
    [{ phase: "pending", pending_reason: "writers_changed" }, "review", false],
    [{ phase: "freezing" }, "moving", false],
    [{ phase: "exporting" }, "moving", false],
    [{ phase: "committed" }, "waiting", true],
    [{ phase: "moved" }, null, true],
    [{ phase: "aborted" }, null, false],
    [{ role: "target", phase: "active" }, null, false],
  ] as const)("Should read %o as %s", (overrides, phase, sealed) => {
    const move = computerMoveFixture(overrides);
    expect(sessionMoveStatusPhase(move)).toBe(phase);
    expect(sessionMoveIsSealed(move)).toBe(sealed);
  });

  it("Should name the target and the kept worktree's reason only on a moved copy", () => {
    const moved = computerMoveFixture({
      worktree: { disposition: "retained", reason: "changed_after_release_preview" },
    });
    expect(sessionMovedTargetName(moved)).toBe("devbox");
    expect(sessionMovedWorktreeReason(moved)).toBe("changed_after_release_preview");
    expect(sessionMovedWorktreeReason(computerMoveFixture())).toBeNull();
    expect(sessionMovedTargetName(computerMoveFixture({ phase: "committed" }))).toBeNull();
  });
});

describe("UT-061: move adapter and reread of both copies", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should post the move to the controller with the window's computer as the source", async () => {
    vi.stubGlobal("fetch", vi.fn());
    mockJsonResponse(
      { move_id: "mv_01", phase: "pending", status_url: "/api/session-moves/mv_01" },
      { status: 202 }
    );
    const body = {
      source: { computer: "cmp_devbox", session_id: "sess-41bd07" },
      target: { computer: "cmp_studio", profile: "" },
      confirmed_writers: [],
      idempotency_key: "web-1",
    };

    const started = await startSessionMove(body);

    expect(started.move_id).toBe("mv_01");
    // A move from a remote window still goes to the controller, never through `/c/{computer}`.
    await expectFetchRequest({ method: "POST", path: "/api/session-moves", body });
  });

  it("Should reread the session and the lists of both computers once the move lands", async () => {
    const queryClient = new QueryClient();
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");

    await invalidateSessionMoveQueries(
      queryClient,
      { computerId: "local", sessionId: "sess-9f3a1c", workspaceId: "ws_alpha" },
      { computerId: "cmp_devbox", sessionId: "sess-41bd07" }
    );

    const keys = invalidate.mock.calls.map(([filters]) => filters?.queryKey);
    const local = sessionKeys.forComputer("local");
    const devbox = sessionKeys.forComputer("cmp_devbox");
    expect(keys).toEqual(
      expect.arrayContaining([
        local.byIdRoot("sess-9f3a1c"),
        local.detail("ws_alpha", "sess-9f3a1c"),
        local.lists(),
        devbox.byIdRoot("sess-41bd07"),
        devbox.lists(),
      ])
    );
  });
});

describe("UT-065: a session.moved event seals the open copy", () => {
  it("Should make the cached session read-only from the stream entry alone", () => {
    const queryClient = new QueryClient();
    const keys = sessionKeys.forComputer("local");
    const detailKey = keys.detail("ws_alpha", live.id);
    const lensKey = keys.byId(live.id, "default");
    queryClient.setQueryData<SessionPayload>(detailKey, live);
    queryClient.setQueryData<SessionPayload>(lensKey, live);
    const entries = [
      {
        message: {
          parts: [
            {
              type: "data-compozy-event",
              data: {
                type: "session.moved",
                raw: {
                  move_id: "mv_01",
                  role: "source",
                  source: {
                    computer_id: "cmp_macbook",
                    computer_name: "MacBook",
                    session_id: live.id,
                  },
                  target: {
                    computer_id: "cmp_devbox",
                    computer_name: "devbox",
                    session_id: "sess-41bd07",
                  },
                },
              },
            },
          ],
        },
      },
    ];

    applySessionMoveEventsToCache(
      queryClient,
      "ws_alpha",
      live.id,
      entriesSessionMoveEvents(entries),
      "local"
    );

    for (const key of [detailKey, lensKey]) {
      const sealed = queryClient.getQueryData<SessionPayload>(key);
      expect(sessionMoveIsSealed(sealed?.computer_move)).toBe(true);
      expect(sessionMovedTargetName(sealed?.computer_move)).toBe("devbox");
      expect(sealed?.archived_at).not.toBeNull();
    }
  });

  it("Should ignore events that are not about a move", () => {
    const events = entriesSessionMoveEvents([
      {
        message: {
          parts: [{ type: "data-compozy-event", data: { type: "session.updated", raw: {} } }],
        },
      },
    ]);
    expect(events).toEqual([]);
  });
});
