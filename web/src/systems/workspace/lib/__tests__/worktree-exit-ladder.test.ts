import { describe, expect, it } from "vitest";

import {
  commitScopeTotal,
  isCommitScopeEmpty,
  toWorktreeExitLadder,
  worktreeExitReason,
} from "../worktree-exit-ladder";
import type { WorktreeExitPlanPayload } from "../../types";

/**
 * UT-130 — the daemon owns the exit ladder.
 *
 * Invariant: the web performs no selection, ordering, filtering or label
 * derivation. Owning layer: this projection, which every exit surface reads.
 */
function plan(overrides: Partial<WorktreeExitPlanPayload> = {}): WorktreeExitPlanPayload {
  return {
    worktree_id: "wt_1",
    actions: [],
    commit_scope: {
      changed_files: 0,
      insertions: 0,
      deletions: 0,
      untracked_files: [],
      untracked_total: 0,
    },
    cleanup: { safe: false },
    ...overrides,
  } as WorktreeExitPlanPayload;
}

function action(
  overrides: Partial<WorktreeExitPlanPayload["actions"][number]>
): WorktreeExitPlanPayload["actions"][number] {
  return { action: "commit", label: "Commit", enabled: true, ...overrides } as never;
}

describe("toWorktreeExitLadder", () => {
  it("Should take the primary from the payload at every ladder position", () => {
    const positions = ["commit", "commit_push", "push", "open_pr", "view_pr"] as const;
    for (const primary of positions) {
      const ladder = toWorktreeExitLadder(
        plan({
          primary,
          actions: positions.map(entry =>
            action({ action: entry, label: `label:${entry}`, enabled: entry === primary })
          ),
        })
      );
      expect(ladder.primary?.action).toBe(primary);
      expect(ladder.primary?.label).toBe(`label:${primary}`);
      expect(ladder.menuRows.map(row => row.action)).not.toContain(primary);
    }
  });

  it("Should keep the payload's row order rather than sorting or filtering", () => {
    const ladder = toWorktreeExitLadder(
      plan({
        primary: "push",
        actions: [
          action({ action: "view_pr", label: "View", enabled: false }),
          action({ action: "push", label: "Push" }),
          action({ action: "commit", label: "Commit", enabled: false }),
        ],
      })
    );
    expect(ladder.rows.map(row => row.action)).toEqual(["view_pr", "push", "commit"]);
  });

  it("Should localize branch and base failures without enabling blocked actions", () => {
    const mismatch = "Switch to the registered worktree branch before continuing.";
    const unavailable = "Cannot compare branches. Fetch the pull request base and try again.";
    const paused = plan({ global_pause_cause: mismatch });
    const missing = plan({
      actions: [
        action({
          action: "open_pr",
          label: "Open PR",
          enabled: false,
          blocked_reason: unavailable,
        }),
      ],
    });
    expect(toWorktreeExitLadder(paused, "en").blockedReason).toBe(mismatch);
    expect(toWorktreeExitLadder(paused, "pt-BR").blockedReason).toContain(
      "branch registrada da worktree"
    );
    expect(toWorktreeExitLadder(missing, "en").primary?.blockedReason).toBe(unavailable);
    const row = toWorktreeExitLadder(missing, "pt-BR").primary;
    expect(row?.enabled).toBe(false);
    expect(row?.blockedReason).toContain("fetch da base do PR");
    expect(
      worktreeExitReason("HEAD changed during the push. Check the remote branch.", "pt-BR")
    ).toContain("branch remota");
    const destination = "Set one push URL for origin that points to the planned repository fork.";
    const receipt =
      "Git did not confirm the push destination. Check the branch in the repository fork.";
    expect(worktreeExitReason(destination, "en")).toBe(destination);
    expect(worktreeExitReason(destination, "pt-BR")).toContain("uma única URL de push");
    expect(worktreeExitReason(receipt, "en")).toBe(receipt);
    expect(worktreeExitReason(receipt, "pt-BR")).toContain("não confirmou o destino do push");
    expect(worktreeExitReason("remote: hook declined", "pt-BR")).toBe("remote: hook declined");
  });

  it("Should render each blocked reason verbatim", () => {
    const reason = "Branch has diverged from upstream. Rebase/merge first.";
    const ladder = toWorktreeExitLadder(
      plan({
        primary: "commit",
        actions: [
          action({ action: "commit", label: "Commit" }),
          action({ action: "push", label: "Push", enabled: false, blocked_reason: reason }),
        ],
      })
    );
    expect(ladder.menuRows[0]?.blockedReason).toBe(reason);
  });

  it("Should block the whole control on a global pause and name its cause", () => {
    for (const cause of [
      "Git actions are paused while a bound session is running.",
      "Git status could not be read for this worktree.",
    ]) {
      const ladder = toWorktreeExitLadder(
        plan({
          primary: "commit",
          global_pause_cause: cause,
          actions: [
            action({ action: "commit", label: "Commit", enabled: false, blocked_reason: cause }),
          ],
        })
      );
      expect(ladder.blocked).toBe(true);
      expect(ladder.blockedReason).toBe(cause);
    }
  });

  it("Should report no pause when the plan names none", () => {
    const ladder = toWorktreeExitLadder(
      plan({ primary: "commit", actions: [action({ action: "commit", label: "Commit" })] })
    );
    expect(ladder.blocked).toBe(false);
    expect(ladder.blockedReason).toBeUndefined();
  });

  it("Should treat an absent forge as absent affordances rather than disabled ones", () => {
    const ladder = toWorktreeExitLadder(
      plan({ primary: "commit", actions: [action({ action: "commit", label: "Commit" })] })
    );
    expect(ladder.forge).toBeUndefined();
    expect(ladder.hasForgeStatus).toBe(false);
    expect(ladder.rows.some(row => row.action === "open_pr")).toBe(false);
  });

  it("Should route only the actions that need input through a dialog", () => {
    const ladder = toWorktreeExitLadder(
      plan({
        primary: "commit",
        actions: [
          action({ action: "commit", label: "Commit" }),
          action({ action: "commit_push", label: "Commit & push" }),
          action({ action: "push", label: "Push" }),
          action({ action: "open_pr", label: "Open PR" }),
          action({ action: "view_pr", label: "View PR", url: "https://example.test/pr/1" }),
        ],
      })
    );
    const byAction = Object.fromEntries(ladder.rows.map(row => [row.action, row]));
    expect(byAction.commit.requiresInput).toBe(true);
    expect(byAction.commit_push.requiresInput).toBe(true);
    expect(byAction.open_pr.requiresInput).toBe(true);
    expect(byAction.push.requiresInput).toBe(false);
    expect(byAction.view_pr.opensURL).toBe(true);
  });
});

describe("isCommitScopeEmpty", () => {
  it("Should treat porcelain changed_files as the total, including untracked", () => {
    const scope = {
      changed_files: 6,
      insertions: 142,
      deletions: 18,
      untracked_files: ["docs/notes.md", "internal/worktree/probe_test.go"],
      untracked_total: 2,
    };
    expect(commitScopeTotal(scope)).toBe(6);
    expect(isCommitScopeEmpty(scope)).toBe(false);
  });

  it("Should be empty only when nothing at all would stage", () => {
    const scope = {
      changed_files: 0,
      insertions: 0,
      deletions: 0,
      untracked_files: [],
      untracked_total: 0,
    };
    expect(commitScopeTotal(scope)).toBe(0);
    expect(isCommitScopeEmpty(scope)).toBe(true);
  });
});
