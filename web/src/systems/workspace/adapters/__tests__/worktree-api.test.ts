// Invariant: createWorktree serializes the optional profile selector without changing its body.
// Owning layer: workspace worktree HTTP adapter. No existing suite owns this adapter.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { expectFetchRequest, mockEmptyResponse, mockJsonResponse } from "@/test/fetch-test-utils";
import { buildWorktreeFixture } from "../../mocks/worktree-fixtures";

import {
  cancelWorktreeCreate,
  createWorktree,
  dismissWorktree,
  fetchWorktrees,
  removeWorktree,
} from "../worktree-api";

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn());
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("createWorktree", () => {
  it.each([
    {
      label: "selected profile",
      profile: "marketing",
      path: "/api/workspaces/ws_alpha/worktrees?profile=marketing",
    },
    {
      label: "omitted profile",
      profile: undefined,
      path: "/api/workspaces/ws_alpha/worktrees",
    },
  ])("Should serialize the $label", async ({ profile, path }) => {
    const worktree = buildWorktreeFixture();
    mockJsonResponse({ worktree }, { status: 202 });

    await expect(createWorktree("ws_alpha", { name: "docs-refresh" }, profile)).resolves.toEqual(
      worktree
    );
    await expectFetchRequest({
      body: { name: "docs-refresh" },
      method: "POST",
      path,
    });
  });
});

describe("fetchWorktrees", () => {
  it("Should omit removed records from the default listing even during refresh", async () => {
    mockJsonResponse({ worktrees: [], discovered: [] });
    await fetchWorktrees("ws_alpha", { refresh: true });
    await expectFetchRequest({
      method: "GET",
      path: "/api/workspaces/ws_alpha/worktrees?refresh=true",
    });
  });

  it.each([false, true])(
    "Should isolate submodule consent from a prior force choice of %s",
    async force => {
      mockEmptyResponse({ status: 204 });
      await removeWorktree("ws_alpha", "wt_a", {
        confirmSubmodules: true,
        force,
        deleteBranch: force,
      });
      await expectFetchRequest({
        method: "DELETE",
        path: "/api/workspaces/ws_alpha/worktrees/wt_a?force=false&confirm_submodules=true",
      });
    }
  );

  it("Should retain removed bindings when explicitly requested", async () => {
    const removed = buildWorktreeFixture({ state: "removed" });
    mockJsonResponse({ worktrees: [removed], discovered: [] });
    await expect(
      fetchWorktrees("ws_alpha", { refresh: true, includeRemoved: true })
    ).resolves.toMatchObject({
      worktrees: [removed],
    });
    await expectFetchRequest({
      method: "GET",
      path: "/api/workspaces/ws_alpha/worktrees?refresh=true&include_removed=true",
    });
  });

  // Regression test for AST-008: worktree mutations targeting a remote computer must route
  // through `/c/{computerId}` rather than the local controller.
  it("AST-008: Should route worktree create, cancel, dismiss, and remove through /c/{computerId}", async () => {
    const worktree = buildWorktreeFixture({ id: "wt_remote_1" });
    mockJsonResponse({ worktree }, { status: 202 });
    await expect(
      createWorktree("ws_alpha", { name: "remote-wt" }, undefined, undefined, "cmp_remote")
    ).resolves.toEqual(worktree);
    await expectFetchRequest({
      body: { name: "remote-wt" },
      method: "POST",
      path: "/c/cmp_remote/api/workspaces/ws_alpha/worktrees",
    });

    mockEmptyResponse({ status: 204 });
    await cancelWorktreeCreate("ws_alpha", "wt_remote_1", undefined, "cmp_remote");
    await expectFetchRequest({
      callIndex: 1,
      method: "POST",
      path: "/c/cmp_remote/api/workspaces/ws_alpha/worktrees/wt_remote_1/cancel",
    });

    await dismissWorktree("ws_alpha", "wt_remote_1", { computerId: "cmp_remote" });
    await expectFetchRequest({
      callIndex: 2,
      method: "POST",
      path: "/c/cmp_remote/api/workspaces/ws_alpha/worktrees/wt_remote_1/dismiss",
    });

    await removeWorktree("ws_alpha", "wt_remote_1", { computerId: "cmp_remote" });
    await expectFetchRequest({
      callIndex: 3,
      method: "DELETE",
      path: "/c/cmp_remote/api/workspaces/ws_alpha/worktrees/wt_remote_1",
    });
  });
});
