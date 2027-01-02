// Suite: Continue on another computer — menu eligibility and move read models.
// Invariant: the menu offers the move exactly where the daemon accepts it; the dialog model, the
// ignored-files notes and the writers review derive their words and wire bodies from the
// session's `computer_move` and the preflight facts, never from a guess.
// The move adapter posts to the controller and both copies reread after the move; a move event on
// the stream seals the cached copy before the reread.
// Boundary IN: `sessionMenuTree`, `session-move-state`, `session-move-dialog-model`,
// `sessionMoveTargetRows` on a generated preflight body, `sessionMoveIgnoredNotes`, the move and
// release adapters (fetch stubbed), `invalidateSessionMoveQueries`,
// `applySessionMoveEventsToCache` on a real QueryClient.
// Boundary OUT: rendering (components/__tests__/session-move-views.test.tsx).
import { entriesSessionMoveEvents } from "@compozy/client-core";
import { parseSessionMoveArrival } from "@compozy/client-core/transcript";
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryObserver } from "@tanstack/react-query";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { MenuTreeNode } from "@compozy/ui";
import { createDeferred } from "@/test/event-recorder";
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
import {
  confirmSessionMoveWriters,
  fetchSessionMove,
  previewSessionMove,
  resolveSessionMoveChain,
  sessionMoveChangedRevision,
  sessionMoveChangedWriters,
  startSessionMove,
  type SessionMovePreflightResponse,
  type SessionMoveStatusResponse,
} from "../../adapters/session-move-api";
import {
  fetchReleaseCheckoutPreview,
  releaseCheckout,
  releaseCheckoutStalePreview,
  type SessionReleaseCheckoutPreview,
} from "../../adapters/session-release-checkout-api";
import type { SessionPayload } from "../../types";
import { sessionKeys } from "../query-keys";
import { applySessionMoveEventsToCache } from "../session-move-events";
import { invalidateSessionMoveQueries, sessionMoveKeys } from "../session-move-query-options";
import { sessionMenuTree, type SessionMenuInput } from "../session-menu-tree";
import { sessionMoveDialogModel, sessionMoveInitialTarget } from "../session-move-dialog-model";
import {
  preflightTargetProfile,
  sessionMoveProfileChoice,
  sessionMoveSessionRefusal,
  sessionMoveStartTarget,
  sessionMoveTargetRows,
  targetPreflightMatches,
  withTargetPreflight,
} from "../session-move-preflight-view";
import { sessionMoveProgressView } from "../session-move-progress-view";
import {
  sessionCanMoveToComputer,
  sessionMovedDestination,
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
import { sessionMoveCaptureHelp, sessionMoveIgnoredNotes } from "../session-move-view";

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

function releasePreviewFixture(digest: string): SessionReleaseCheckoutPreview {
  return {
    worktree_id: "wt_fix_checkout",
    path: "/home/pedro/code/storefront/.worktrees/fix-checkout",
    bytes: 4_096,
    differing_files: [{ path: "README.md", change: "modified_after_move" }],
    differing_count: 1,
    ignored: { entries: [], count: 2, bytes: 512, regenerable_present: ["node_modules"] },
    preview_digest: digest,
  };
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

  it("Should read clone and release offers from the preflight body, not refusals", () => {
    const preview = releasePreviewFixture("digest-1");
    const response: SessionMovePreflightResponse = {
      eligible: false,
      refusal: null,
      writers: [],
      monitors: [],
      targets: [
        {
          computer_id: "cmp_devbox",
          computer_name: "devbox",
          status: "connected",
          eligible: false,
          refusal: {
            code: "move_project_not_found",
            message: "devbox does not have this project yet.",
            can_add_project: true,
            origin_url: "https://github.com/pedro/storefront.git",
          },
        },
        {
          computer_id: "cmp_studio",
          computer_name: "studio",
          status: "connected",
          eligible: false,
          branch: {
            name: "fix-checkout",
            target_name: "fix-checkout",
            state: "held_by_retained_worktree",
          },
          release_preview: preview,
          refusal: {
            code: "move_branch_held_by_retained_worktree",
            message: "Review the retained worktree to continue.",
          },
        },
      ],
    };

    const rows = sessionMoveTargetRows(response, () => ({
      platform: "linux_x86_64",
      iconKind: "server",
    }));

    const devbox = rows.find(row => row.computerId === "cmp_devbox");
    expect(devbox?.refusal).toBeNull();
    expect(devbox?.clone?.originUrl).toBe("https://github.com/pedro/storefront.git");
    const studio = rows.find(row => row.computerId === "cmp_studio");
    expect(studio?.refusal).toBeNull();
    expect(studio?.releaseHold).toEqual({
      branch: "fix-checkout",
      files: [{ path: "README.md" }],
      ignoredCount: 2,
    });
  });

  it("Should name the agent's default model when the target resolves no model", () => {
    const response: SessionMovePreflightResponse = {
      eligible: true,
      refusal: null,
      writers: [],
      monitors: [],
      targets: [
        {
          computer_id: "cmp_devbox",
          computer_name: "devbox",
          status: "connected",
          eligible: true,
          runtime: { provider: "acpmock", model: "", fallback: true },
        },
      ],
    };
    const [row] = sessionMoveTargetRows(response, () => ({
      platform: "linux_x86_64",
      iconKind: "server",
    }));
    expect(row?.runtimeFallback).toEqual({
      model: "This session's model",
      fallback: "the agent's default model",
    });
  });

  it("Should map unmatched additional-directory warnings onto the target row", () => {
    const response: SessionMovePreflightResponse = {
      eligible: true,
      refusal: null,
      writers: [],
      monitors: [],
      targets: [
        {
          computer_id: "cmp_devbox",
          computer_name: "devbox",
          status: "connected",
          eligible: true,
          warnings: [{ code: "move_additional_dir_unavailable", path: "repo" }],
        },
      ],
    };
    const [row] = sessionMoveTargetRows(response, () => ({
      platform: "linux_x86_64",
      iconKind: "server",
    }));
    expect(row?.permissionWarnings).toEqual([
      { code: "move_additional_dir_unavailable", path: "repo" },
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

  // C3: the operator picks the target's profile, the target is preflighted again for it, and the
  // start request sends the profile id that reviewed preflight resolved.
  it("Should start with the profile id the reviewed preflight resolved for the chosen profile", () => {
    const target = (profile: { id: string; name: string }) => ({
      computer_id: "cmp_devbox",
      computer_name: "devbox",
      status: "connected",
      eligible: true,
      profile,
    });
    const response: SessionMovePreflightResponse = {
      eligible: true,
      refusal: null,
      writers: [],
      monitors: [],
      targets: [target({ id: "prof_work", name: "Work" })],
    };
    const profiles = [
      { id: "prof_work", name: "Work" },
      { id: "prof_personal", name: "Personal" },
    ];
    const onChange = vi.fn();

    const choice = sessionMoveProfileChoice(
      preflightTargetProfile(response, "cmp_devbox"),
      profiles,
      onChange
    );
    expect(choice).toMatchObject({ value: "prof_work", options: profiles });
    expect(sessionMoveStartTarget(response, "cmp_devbox")).toEqual({
      computer: "cmp_devbox",
      profile: "prof_work",
    });

    const reviewed = withTargetPreflight(
      response,
      { ...response, targets: [target({ id: "prof_personal", name: "Personal" })] },
      "cmp_devbox"
    );
    expect(sessionMoveStartTarget(reviewed, "cmp_devbox")).toEqual({
      computer: "cmp_devbox",
      profile: "prof_personal",
    });
    // The reviewed profile stays listed while the target's profile list loads.
    expect(
      sessionMoveProfileChoice(preflightTargetProfile(reviewed, "cmp_devbox"), undefined, onChange)
        ?.options
    ).toEqual([{ id: "prof_personal", name: "Personal" }]);
  });

  it("Should keep a refused destination local to its row while another computer remains available", () => {
    const target = {
      computer_id: "cmp_devbox",
      computer_name: "devbox",
      status: "connected",
      eligible: true,
    };
    const other = { ...target, computer_id: "cmp_studio", computer_name: "studio" };
    const base: SessionMovePreflightResponse = {
      eligible: true,
      refusal: null,
      writers: [],
      monitors: [],
      targets: [target, other],
    };
    const unavailable = { code: "move_profile_unavailable", message: "Choose another profile." };
    const missing = { code: "computer_not_found", message: "No linked computer named devbox." };
    const refused = { ...target, eligible: false, refusal: unavailable };
    for (const answer of [
      { targets: [refused], refusal: null },
      { targets: [], refusal: missing },
    ]) {
      const result = withTargetPreflight(
        base,
        { ...base, eligible: false, ...answer },
        target.computer_id
      );
      expect(result?.refusal).toBeNull();
      expect(result?.targets[0]).toMatchObject({
        eligible: false,
        refusal: answer.refusal ?? unavailable,
      });
      expect(result?.targets[1]).toEqual(other);
    }
  });

  // W10: a source-level refusal answers HTTP 200 with no target. It refuses the chosen profile and
  // never falls back to the first profile's facts; a later read that answers for it recovers.
  it("Should refuse the chosen profile on a targeted refusal and recover on a matching read", () => {
    const target = (profile: { id: string; name: string }) => ({
      computer_id: "cmp_devbox",
      computer_name: "devbox",
      status: "connected",
      eligible: true,
      profile,
      release_preview: releasePreviewFixture("sha256:old"),
    });
    const response: SessionMovePreflightResponse = {
      eligible: true,
      refusal: null,
      writers: [],
      monitors: [],
      targets: [target({ id: "prof_personal", name: "Personal" })],
    };
    const refused = withTargetPreflight(
      response,
      {
        eligible: false,
        refusal: { code: "move_input_queued", message: "Clear or send its queued messages first." },
        writers: [],
        monitors: [],
        targets: [],
      },
      "cmp_devbox"
    );
    expect(refused?.eligible).toBe(false);
    expect(refused?.refusal?.code).toBe("move_input_queued");
    const row = sessionMoveTargetRows(refused!, () => ({
      platform: "linux_x86_64",
      iconKind: "server",
    }))[0];
    expect(row).toMatchObject({
      refusal: "Clear or send its queued messages first.",
      releaseHold: null,
    });
    expect(preflightTargetProfile(refused, "cmp_devbox")).toBeNull();
    expect(sessionMoveStartTarget(refused, "cmp_devbox").profile).toBe("");
    expect(targetPreflightMatches(undefined, "cmp_devbox", "prof_work")).toBe(false);

    const recovered = { ...response, targets: [target({ id: "prof_work", name: "Work" })] };
    expect(targetPreflightMatches(recovered, "cmp_devbox", "prof_work")).toBe(true);
    expect(targetPreflightMatches(recovered, "cmp_studio", "prof_work")).toBe(false);
    expect(targetPreflightMatches(recovered, "cmp_devbox", "prof_personal")).toBe(false);
    expect(
      sessionMoveStartTarget(withTargetPreflight(response, recovered, "cmp_devbox"), "cmp_devbox")
    ).toEqual({ computer: "cmp_devbox", profile: "prof_work" });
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

  // W9, BR-10: the card's help says ignored files stay only for a kept workspace root. A managed
  // worktree names the items deleted with it, in the dialog's own words.
  it("Should keep ignored files on the source in the card help only for a workspace root", () => {
    const worktree = sessionMoveCaptureHelp(
      sessionMoveIgnoredNotes(MOVE_IGNORED_WORKTREE),
      "MacBook",
      "devbox"
    );
    expect(worktree).toContain("Ignored files such as .env are not copied.");
    expect(worktree).toContain(
      "4 ignored items (312 MB) in the worktree on MacBook are deleted when the worktree is removed."
    );
    expect(worktree).not.toMatch(/stay (in your checkout )?on MacBook\./);

    const root = sessionMoveCaptureHelp(
      sessionMoveIgnoredNotes(MOVE_IGNORED_WORKSPACE_ROOT),
      "MacBook",
      "devbox"
    );
    expect(root).toContain("They stay in your checkout on MacBook.");
    expect(root).not.toContain("deleted");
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

  // C2, ADR-003 §6: "Open on" follows the chain through the controller, not the first hop only,
  // and "Last seen" binds to the resolver's own stop flag and location (W13).
  it("Should open the end of the chain and name the last verified location only when it stopped", () => {
    const moved = computerMoveFixture();
    const studio = {
      computer_id: "cmp_studio",
      computer_name: "studio",
      session_id: "sess-c7e210",
    };
    const devbox = {
      computerId: moved.target.computer_id,
      computerName: moved.target.computer_name,
      sessionId: moved.target.session_id,
    };
    // A → B → C resolved: C opens and nothing reads "Last seen".
    expect(sessionMovedDestination(moved, { hops: 2, last_seen: false, location: studio })).toEqual(
      { computerId: "cmp_studio", computerName: "studio", sessionId: "sess-c7e210", lastSeen: null }
    );
    // C is unreachable: B is the last verified location, which is this copy's own target.
    expect(
      sessionMovedDestination(moved, { hops: 1, last_seen: true, location: moved.target })
    ).toEqual({ ...devbox, lastSeen: devbox });
    // B is unreachable: the resolver verified only this copy. "Open on" keeps its own target and
    // "Last seen" names the location the resolver returned, never B.
    expect(
      sessionMovedDestination(moved, { hops: 0, last_seen: true, location: moved.source })
    ).toEqual({
      ...devbox,
      lastSeen: {
        computerId: moved.source.computer_id,
        computerName: moved.source.computer_name || moved.source.computer_id,
        sessionId: moved.source.session_id,
      },
    });
    expect(sessionMovedDestination(moved, undefined)).toEqual({ ...devbox, lastSeen: null });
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

  it("Should resolve a moved copy's chain on the controller", async () => {
    vi.stubGlobal("fetch", vi.fn());
    const location = {
      hops: 2,
      last_seen: false,
      location: { computer_id: "cmp_studio", computer_name: "studio", session_id: "sess-c7e210" },
    };
    mockJsonResponse(location);

    await expect(resolveSessionMoveChain("cmp_devbox", "sess-41bd07")).resolves.toEqual(location);
    await expectFetchRequest({
      method: "GET",
      path: "/api/session-moves/resolve?computer=cmp_devbox&session_id=sess-41bd07",
    });
  });

  it("Should explain the refusals of a successful read in the language of the user", async () => {
    const previous = getLocalePreference();
    const refused = (id: string, refusal: { code: string; message: string }) => ({
      computer_id: id,
      computer_name: id,
      status: "connected",
      eligible: false,
      refusal,
    });
    const busy = {
      code: "move_goal_active",
      message: "Finish or clear this session’s goal, then try again.",
    };
    const answer: SessionMovePreflightResponse = {
      eligible: false,
      refusal: busy,
      writers: [],
      monitors: [],
      targets: [
        refused("cmp_agent", {
          code: "move_agent_missing",
          message: "devbox does not have the reviewer agent.",
        }),
        refused("cmp_nested", { code: "move_nested_repo_dirty", message: "vendor/charts" }),
        refused("cmp_custom", { code: "move_custom", message: "Free some space on devbox." }),
      ],
    };
    const failed: SessionMoveStatusResponse = {
      move_id: "mv_01",
      phase: "aborted",
      attempt: 1,
      bytes: 0,
      controller: "local",
      phase_history: [],
      progress: {
        move_id: "mv_01",
        phase: "aborted",
        attempt: 1,
        prepare_step: "",
        bytes_done: 0,
        bytes_total: 0,
      },
      source: { computer_id: "local", computer_name: "MacBook", session_id: "sess-9f3a1c" },
      target: { computer_id: "cmp_devbox", computer_name: "devbox", session_id: "" },
      stopped: [],
      staged_files: 0,
      unstaged_files: 0,
      unpushed_commits: 0,
      error: { code: "move_timeout", message: "A computer did not answer in time." },
    };
    vi.stubGlobal("fetch", vi.fn());
    try {
      setLocalePreference("pt-BR");
      mockJsonResponse(answer);
      const response = await previewSessionMove({
        source: { computer: "local", session_id: "sess-9f3a1c" },
        target: { computer: "" },
      });
      const rows = sessionMoveTargetRows(
        response,
        () => ({ platform: "linux_x86_64", iconKind: "server" }),
        "",
        "pt-BR"
      );
      expect(sessionMoveSessionRefusal(response)?.message).toBe(
        "Conclua ou limpe a meta desta sessão e tente novamente."
      );
      expect(rows.map(row => row.refusal)).toEqual([
        "O agente desta sessão não existe no outro computador.",
        "Um repositório Git dentro deste projeto tem alterações. Faça commit delas e tente novamente. Detalhes: vendor/charts",
        "Free some space on devbox.",
      ]);

      mockJsonResponse(failed);
      const move = await fetchSessionMove("mv_01");
      expect(sessionMoveProgressView(move, "pt-BR").error).toBe(
        "Um dos computadores não respondeu a tempo."
      );

      setLocalePreference("en");
      expect(sessionMoveSessionRefusal(response)?.message).toBe(busy.message);
    } finally {
      setLocalePreference(previous);
    }
  });

  it("Should confirm the reviewed writers on the controller and read a stale list", async () => {
    vi.stubGlobal("fetch", vi.fn());
    const fresh = [{ id: "term_3", kind: "terminal", name: "Terminal 3" }];
    mockJsonResponse(
      {
        code: "move_writers_changed",
        error: "The running processes changed. Review them again.",
        writers: fresh,
        writers_revision: 3,
      },
      { status: 409 }
    );
    const body = { writers_revision: 2, confirmed_writers: ["term_2"] };

    const failure = await confirmSessionMoveWriters("mv_01", body).catch((error: unknown) => error);

    await expectFetchRequest({ method: "POST", path: "/api/session-moves/mv_01/confirm", body });
    expect(sessionMoveChangedWriters(failure)).toEqual(fresh);
    expect(sessionMoveChangedRevision(failure)).toBe(3);
  });

  it("Should read and release a kept worktree on the computer that keeps it", async () => {
    vi.stubGlobal("fetch", vi.fn());
    mockJsonResponse(releasePreviewFixture("digest-1"));
    const preview = await fetchReleaseCheckoutPreview("sess-9f3a1c", "cmp_devbox");
    await expectFetchRequest({
      method: "GET",
      path: "/c/cmp_devbox/api/sessions/sess-9f3a1c/release-checkout/preview",
    });
    expect(preview.preview_digest).toBe("digest-1");

    mockJsonResponse(
      {
        code: "release_preview_stale",
        error: "The worktree changed after review.",
        preview: releasePreviewFixture("digest-2"),
      },
      { status: 409 }
    );
    const failure = await releaseCheckout("sess-9f3a1c", "digest-1", "cmp_devbox").catch(
      (error: unknown) => error
    );
    await expectFetchRequest({
      callIndex: 1,
      method: "POST",
      path: "/c/cmp_devbox/api/sessions/sess-9f3a1c/release-checkout",
      body: { preview_digest: "digest-1" },
    });
    expect(releaseCheckoutStalePreview(failure)?.preview_digest).toBe("digest-2");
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
    const chainKey = sessionMoveKeys.chain("cmp_studio", "sess-older-copy");
    queryClient.setQueryData(chainKey, { hops: 1, last_seen: false, location: {} });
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
    // W12: a hop can extend any chain an open moved copy resolved, so every chain rereads.
    expect(queryClient.getQueryState(chainKey)?.isInvalidated).toBe(true);
  });

  it("Should put a changed writer list under review and reread on an agent proposal", () => {
    const queryClient = new QueryClient();
    const keys = sessionKeys.forComputer("local");
    const detailKey = keys.detail("ws_alpha", live.id);
    const pending = { ...live, computer_move: computerMoveFixture({ phase: "pending" }) };
    queryClient.setQueryData<SessionPayload>(detailKey, pending);
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    const current = [{ id: "term_3", kind: "terminal", name: "Terminal 3" }];
    const event = (type: string, raw: Record<string, unknown>) => ({
      message: { parts: [{ type: "data-compozy-event", data: { type, raw } }] },
    });

    const events = entriesSessionMoveEvents([
      event("session.move.requested", {
        by: "agent",
        request_id: "mvr_01",
        session_id: live.id,
        computer_id: "",
      }),
      event("session.move.writers_changed", {
        move_id: pending.computer_move?.move_id,
        writers_revision: 3,
        current,
        confirmed: [],
      }),
    ]);
    applySessionMoveEventsToCache(queryClient, "ws_alpha", live.id, events, "local");

    const move = queryClient.getQueryData<SessionPayload>(detailKey)?.computer_move;
    expect(sessionMoveStatusPhase(move)).toBe("review");
    expect(move?.writers).toEqual({ revision: 3, current, confirmed: [] });
    expect(invalidate).toHaveBeenCalledWith(
      { queryKey: keys.detail("ws_alpha", live.id) },
      { cancelRefetch: false }
    );
  });

  // Invariant: the stream reports a move event once, so an older read must not have the last word.
  it("Should read the session again when a read in progress started before the event", async () => {
    const queryClient = new QueryClient();
    const detailKey = sessionKeys.forComputer("local").detail("ws_alpha", live.id);
    const older = createDeferred<SessionPayload>();
    const read = vi
      .fn<() => Promise<SessionPayload>>()
      .mockReturnValueOnce(older.promise)
      .mockResolvedValue({ ...live, computer_move: computerMoveFixture() });
    const observer = new QueryObserver<SessionPayload>(queryClient, {
      queryKey: detailKey,
      queryFn: read,
    });
    const unsubscribe = observer.subscribe(() => undefined);
    const raw = { move_id: "mv_01", role: "source" };
    const events = entriesSessionMoveEvents([
      {
        message: { parts: [{ type: "data-compozy-event", data: { type: "session.moved", raw } }] },
      },
    ]);

    applySessionMoveEventsToCache(queryClient, "ws_alpha", live.id, events, "local");
    older.resolve(live);

    await vi.waitFor(() =>
      expect(
        sessionMoveIsSealed(queryClient.getQueryData<SessionPayload>(detailKey)?.computer_move)
      ).toBe(true)
    );
    expect(read).toHaveBeenCalledTimes(2);
    unsubscribe();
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

describe("parseSessionMoveArrival", () => {
  it("Should keep each watch outcome and both spellings of monitor cancellation", () => {
    const notice = parseSessionMoveArrival(
      [
        "<compozy-environment-change>",
        "This session moved from MacBook to devbox.",
        "Watching PR #11 (org/repo) again.",
        "Watching PR #12 (org/repo) again.",
        "Couldn't watch PR #13 on devbox.",
        "Watching PR #12 (org/repo) again.",
        "Canceled monitor: CI",
        "Cancelled monitor: build",
        "</compozy-environment-change>",
        "Continue here.",
      ].join("\n")
    );
    expect(notice?.rest).toBe("Continue here.");
    expect(notice?.lines).toEqual([
      { kind: "pull-request", label: "PR #11", watched: true },
      { kind: "pull-request", label: "PR #12", watched: true },
      { kind: "pull-request", label: "PR #13", watched: false },
      { kind: "monitors-cancelled", names: ["CI", "build"] },
    ]);
  });
});
