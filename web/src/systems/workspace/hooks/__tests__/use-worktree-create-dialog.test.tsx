// Suite: worktree create dialog model
// Invariant (UT-134 create half / US-001, US-002): the generated name lives in the placeholder, the
// preview derives branch and path truthfully, field refusals clear when their field is edited, and
// an accepted 202 exposes the pending row so the creation can be cancelled daemon-side by id.
// Owning layer: workspace create-dialog hook. Canonical suite: this hook test.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const createWorktreeMock = vi.fn();
const cancelWorktreeCreateMock = vi.fn();

// Which lens the shell is on is the shell's business; only the acting scope it
// hands down matters here, so that is the single seam this suite drives.
const profileScope = vi.hoisted(() => ({ aggregate: false, destination: "default" }));
vi.mock("@/systems/profiles", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/profiles")>()),
  useAggregateDestination: () => (profileScope.aggregate ? profileScope.destination : null),
  useProfileReadScope: () => profileScope,
}));

vi.mock("../../adapters/worktree-api", async () => {
  const actual = await vi.importActual<object>("../../adapters/worktree-api");
  return {
    ...actual,
    createWorktree: (...args: unknown[]) => createWorktreeMock(...args),
    cancelWorktreeCreate: (...args: unknown[]) => cancelWorktreeCreateMock(...args),
  };
});

import { buildWorktreeFixture, worktreeListingFixture } from "../../mocks/worktree-fixtures";
import { WorktreeApiError } from "../../adapters/worktree-api";
import { workspaceKeys } from "../../lib/query-keys";
import { useWorktreeCreateDialog } from "../use-worktree-create-dialog";

const WORKSPACE = "ws_launch_hq";

const pendingRow = buildWorktreeFixture({
  name: "docs-refresh",
  state: "pending",
  pending_phase: "branch",
});

const createReadyListing = {
  ...worktreeListingFixture,
  worktrees: worktreeListingFixture.worktrees.filter(worktree => worktree.state !== "pending"),
};

function setup(listing = createReadyListing) {
  return renderCreateDialogHook(() => listing);
}

describe("useWorktreeCreateDialog", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    profileScope.aggregate = false;
    profileScope.destination = "default";
  });

  it("Should preview the generated name while the field is untouched", () => {
    const { result } = setup();

    // The suggestion is a placeholder, so an empty field still previews what
    // submitting would actually create.
    expect(result.current.draft.name).toBe("");
    expect(result.current.preview?.branch).toBe("steady-heron");
  });

  it("Should derive branch and path from the typed name", () => {
    const { result } = setup();

    act(() => result.current.setDraft({ name: "Payments Retry!" }));

    // Mirrors the daemon's sanitizer so the preview matches the real record.
    expect(result.current.preview?.branch).toBe("payments-retry");
    expect(result.current.preview?.path).toContain("/payments-retry");

    act(() => result.current.setDraft({ name: "Correção do login" }));

    expect(result.current.preview?.branch).toBe("correcao-do-login");
    expect(result.current.preview?.path).toContain("/correcao-do-login");
  });

  it("Should omit the path when the placement root cannot be derived", () => {
    const { result } = setup({ ...worktreeListingFixture, worktrees: [] });

    act(() => result.current.setDraft({ name: "docs-refresh" }));

    // The root is operator-configurable and no endpoint exposes it, so it is
    // left out rather than guessed from a default.
    expect(result.current.preview?.branch).toBe("docs-refresh");
    expect(result.current.preview?.path).toBeNull();
  });

  it("Should mark held branches with the worktree already holding them", () => {
    const { result } = setup();

    const held = result.current.branchCandidates.find(
      candidate => candidate.branch === "payments-retry"
    );
    expect(held?.heldBy).toBe("payments-retry");
  });

  it("Should resolve the branch holder from the structured refusal path", async () => {
    const holder = worktreeListingFixture.worktrees[0];
    createWorktreeMock.mockRejectedValue(
      new WorktreeApiError("Failed to create worktree", 409, {
        code: "branch_held_by_worktree",
        error: `branch_held_by_worktree: ${holder.path}`,
        details: { worktree_path: holder.path },
      })
    );
    const { result } = setup();

    act(() => result.current.submit());

    await waitFor(() => expect(result.current.heldByWorktree?.id).toBe(holder.id));
    expect(result.current.refusal?.message).toBe(
      "This branch is already checked out in another worktree."
    );
  });

  it("Should surface the pending row after the create is accepted", async () => {
    createWorktreeMock.mockResolvedValue(pendingRow);
    const { result } = setup();

    act(() => result.current.submit());

    // The 202 payload is durable, so the row exists before materialization ends.
    await waitFor(() => expect(result.current.pendingWorktree?.id).toBe(pendingRow.id));
  });

  it("Should offer a destination to state only while the aggregate is on", async () => {
    createWorktreeMock.mockResolvedValue(pendingRow);
    // Scoped: the view already answers where a worktree lands, so the model
    // offers nothing for the dialog to state.
    const { result } = setup();
    expect(result.current.profileDestination).toBeNull();

    profileScope.aggregate = true;
    profileScope.destination = "marketing";
    const aggregate = setup();
    expect(aggregate.result.current.profileDestination).toBe("marketing");

    act(() => aggregate.result.current.submit());
    // The acting profile still rides the create itself either way.
    await waitFor(() => expect(createWorktreeMock).toHaveBeenCalled());
    expect(createWorktreeMock).toHaveBeenLastCalledWith(WORKSPACE, expect.anything(), "marketing");
  });

  it("Should reject a second submit while the accepted worktree is materializing", async () => {
    createWorktreeMock.mockResolvedValue(pendingRow);
    const { result } = setup();

    act(() => result.current.submit());
    await waitFor(() => expect(result.current.pendingWorktree?.id).toBe(pendingRow.id));
    expect(result.current.canSubmit).toBe(false);

    act(() => result.current.submit());
    expect(createWorktreeMock).toHaveBeenCalledOnce();
  });

  it("Should cancel the accepted creation daemon-side by worktree id", async () => {
    createWorktreeMock.mockResolvedValue(pendingRow);
    cancelWorktreeCreateMock.mockResolvedValue(undefined);
    const { result } = setup();

    act(() => result.current.submit());
    await waitFor(() => expect(result.current.pendingWorktree).not.toBeNull());

    act(() => result.current.cancelCreate());

    // Cancelling reaches the daemon with the id; closing the dialog would not.
    await waitFor(() =>
      expect(cancelWorktreeCreateMock).toHaveBeenCalledWith(WORKSPACE, pendingRow.id)
    );
    await waitFor(() => expect(result.current.pendingWorktree).toBeNull());
  });

  it("Should offer no cancel affordance before a worktree id exists", () => {
    const { result } = setup();

    // There is nothing durable to cancel yet, and aborting the in-flight POST
    // would not stop a creation the daemon already accepted.
    expect(result.current.pendingWorktree).toBeNull();
    expect(result.current.canSubmit).toBe(true);
    act(() => result.current.cancelCreate());
    expect(cancelWorktreeCreateMock).not.toHaveBeenCalled();
  });

  it("Should retire the cancel affordance once the row reaches ready", async () => {
    createWorktreeMock.mockResolvedValue(pendingRow);
    const readyRow = buildWorktreeFixture({ ...pendingRow, state: "ready" });
    const { result, rerender } = renderHookWithListing(readyRow);

    act(() => result.current.submit());
    await waitFor(() => expect(createWorktreeMock).toHaveBeenCalled());
    rerender();

    // Past materialization there is nothing left to cancel.
    expect(result.current.pendingWorktree).toBeNull();
    expect(result.current.canSubmit).toBe(true);
  });

  it("Should complete exactly once only after the accepted row reaches ready", async () => {
    createWorktreeMock.mockResolvedValue(pendingRow);
    const onCreated = vi.fn();
    let listing: typeof worktreeListingFixture = { ...worktreeListingFixture, worktrees: [] };
    const { result, rerender, queryClient } = renderHookWithDynamicListing(
      () => listing,
      onCreated
    );

    act(() => result.current.submit());

    await waitFor(() => expect(result.current.pendingWorktree?.id).toBe(pendingRow.id));
    expect(onCreated).not.toHaveBeenCalled();

    const readyRow = buildWorktreeFixture({ ...pendingRow, state: "ready" });
    act(() => {
      listing = { ...listing, worktrees: [readyRow] };
      queryClient.setQueryData(workspaceKeys.worktrees(WORKSPACE), listing);
      rerender();
    });

    await waitFor(() => expect(onCreated).toHaveBeenCalledWith(readyRow));
    expect(onCreated).toHaveBeenCalledOnce();
    expect(result.current.pendingWorktree).toBeNull();

    rerender();
    expect(onCreated).toHaveBeenCalledOnce();
  });

  it("Should treat a ready row with failed setup as completed creation", async () => {
    createWorktreeMock.mockResolvedValue(pendingRow);
    const onCreated = vi.fn();
    let listing: typeof worktreeListingFixture = { ...worktreeListingFixture, worktrees: [] };
    const { result, rerender, queryClient } = renderHookWithDynamicListing(
      () => listing,
      onCreated
    );

    act(() => result.current.submit());
    await waitFor(() => expect(result.current.pendingWorktree).not.toBeNull());

    const readyWithSetupFailure = buildWorktreeFixture({
      ...pendingRow,
      state: "ready",
      setup_state: "failed",
      setup_error: "bootstrap failed",
    });
    act(() => {
      listing = { ...listing, worktrees: [readyWithSetupFailure] };
      queryClient.setQueryData(workspaceKeys.worktrees(WORKSPACE), listing);
      rerender();
    });

    await waitFor(() => expect(onCreated).toHaveBeenCalledWith(readyWithSetupFailure));
    expect(onCreated).toHaveBeenCalledOnce();
  });

  it("Should surface an asynchronous materialization failure without completing", async () => {
    createWorktreeMock.mockResolvedValue(pendingRow);
    const onCreated = vi.fn();
    let listing: typeof worktreeListingFixture = { ...worktreeListingFixture, worktrees: [] };
    const { result, rerender, queryClient } = renderHookWithDynamicListing(
      () => listing,
      onCreated
    );

    act(() => result.current.submit());
    await waitFor(() => expect(result.current.pendingWorktree).not.toBeNull());

    act(() => {
      queryClient.setQueryData(
        workspaceKeys.worktreeMaterializationFailure(WORKSPACE, pendingRow.id),
        "Checkout failed and was rolled back."
      );
      listing = { ...listing, worktrees: [] };
      rerender();
    });

    await waitFor(() =>
      expect(result.current.materializationError).toBe("Checkout failed and was rolled back.")
    );
    expect(result.current.pendingWorktree).toBeNull();
    expect(onCreated).not.toHaveBeenCalled();
    expect(result.current.canSubmit).toBe(true);
  });

  it("Should surface a terminal failed catalog row and allow retry", async () => {
    createWorktreeMock.mockResolvedValue(pendingRow);
    const onCreated = vi.fn();
    let listing: typeof worktreeListingFixture = { ...worktreeListingFixture, worktrees: [] };
    const { result, rerender, queryClient } = renderHookWithDynamicListing(
      () => listing,
      onCreated
    );

    act(() => result.current.submit());
    await waitFor(() => expect(result.current.pendingWorktree?.id).toBe(pendingRow.id));

    const failedRow = buildWorktreeFixture({
      ...pendingRow,
      state: "failed",
      pending_phase: "checkout",
      create_error: "checkout phase failed: worktree: add checkout: fatal: disk full",
    });
    act(() => {
      listing = { ...listing, worktrees: [failedRow] };
      queryClient.setQueryData(workspaceKeys.worktrees(WORKSPACE), listing);
      rerender();
    });

    expect(result.current.materializationError).toBe(
      "checkout phase failed: worktree: add checkout: fatal: disk full"
    );
    expect(result.current.isSubmitting).toBe(false);
    expect(result.current.canSubmit).toBe(true);
    expect(result.current.pendingWorktree).toBeNull();
    expect(onCreated).not.toHaveBeenCalled();
  });

  it("Should surface failure when an observed accepted row disappears", async () => {
    createWorktreeMock.mockResolvedValue(pendingRow);
    const onCreated = vi.fn();
    let listing: typeof worktreeListingFixture = { ...worktreeListingFixture, worktrees: [] };
    const { result, rerender, queryClient } = renderHookWithDynamicListing(
      () => listing,
      onCreated
    );

    act(() => result.current.submit());
    await waitFor(() => expect(result.current.pendingWorktree?.id).toBe(pendingRow.id));
    act(() => {
      listing = { ...listing, worktrees: [pendingRow] };
      queryClient.setQueryData(workspaceKeys.worktrees(WORKSPACE), listing);
      rerender();
    });
    await waitFor(() => expect(result.current.isSubmitting).toBe(true));

    act(() => {
      listing = { ...listing, worktrees: [] };
      queryClient.setQueryData(workspaceKeys.worktrees(WORKSPACE), listing);
      rerender();
    });

    await waitFor(() =>
      expect(result.current.materializationError).toBe(
        "Worktree creation failed and was rolled back."
      )
    );
    expect(result.current.isSubmitting).toBe(false);
    expect(result.current.canSubmit).toBe(true);
    expect(onCreated).not.toHaveBeenCalled();
  });

  it("Should block duplicate creation while a reopened dialog observes catalog pending", async () => {
    const onCreated = vi.fn();
    let listing: typeof worktreeListingFixture = {
      ...worktreeListingFixture,
      worktrees: [pendingRow],
    };
    const { result, rerender, queryClient } = renderHookWithDynamicListing(
      () => listing,
      onCreated
    );

    expect(result.current.pendingWorktree?.id).toBe(pendingRow.id);
    expect(result.current.isSubmitting).toBe(true);
    expect(result.current.canSubmit).toBe(false);
    act(() => result.current.submit());
    expect(createWorktreeMock).not.toHaveBeenCalled();

    const readyRow = buildWorktreeFixture({ ...pendingRow, state: "ready" });
    act(() => {
      listing = { ...listing, worktrees: [readyRow] };
      queryClient.setQueryData(workspaceKeys.worktrees(WORKSPACE), listing);
      rerender();
    });

    await waitFor(() => expect(result.current.isSubmitting).toBe(false));
    expect(result.current.pendingWorktree).toBeNull();
    expect(result.current.canSubmit).toBe(true);
    expect(onCreated).not.toHaveBeenCalled();
  });

  it("Should surface rollback when a recovered pending row disappears", async () => {
    let listing: typeof worktreeListingFixture = {
      ...worktreeListingFixture,
      worktrees: [pendingRow],
    };
    const { result, rerender, queryClient } = renderHookWithDynamicListing(() => listing, vi.fn());

    act(() => {
      listing = { ...listing, worktrees: [] };
      queryClient.setQueryData(workspaceKeys.worktrees(WORKSPACE), listing);
      rerender();
    });

    await waitFor(() =>
      expect(result.current.materializationError).toBe(
        "Worktree creation failed and was rolled back."
      )
    );
    expect(result.current.canSubmit).toBe(true);
  });
});

/** Renders with a listing that already carries the row in its final state. */
function renderHookWithListing(row: ReturnType<typeof buildWorktreeFixture>) {
  const listing = { ...worktreeListingFixture, worktrees: [row] };
  return renderCreateDialogHook(() => listing);
}

function renderHookWithDynamicListing(
  listing: () => typeof worktreeListingFixture,
  onCreated: (worktree: ReturnType<typeof buildWorktreeFixture>) => void
) {
  return renderCreateDialogHook(listing, onCreated);
}

function renderCreateDialogHook(
  listing: () => typeof worktreeListingFixture,
  onCreated?: (worktree: ReturnType<typeof buildWorktreeFixture>) => void
) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
  const hook = renderHook(
    () =>
      useWorktreeCreateDialog(WORKSPACE, listing(), {
        generatedName: "steady-heron",
        onCreated,
      }),
    { wrapper }
  );
  return { ...hook, queryClient };
}
