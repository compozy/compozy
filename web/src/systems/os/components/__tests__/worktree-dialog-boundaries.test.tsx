// Suite: worktree dialogs of the desktop shell
// Invariant: a request for worktree details always opens them, also while the report of an earlier
// operation is on screen; an adoption or a removal that fails says so in its own dialog.
// Boundary IN: dialog targets, deferred boundaries, and the domain dialogs.
// Boundary OUT: worktree reads, the event stream, and the daemon.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import {
  WorktreeApiError,
  type WorktreeDetailModel,
  type WorktreeExitProgress,
} from "@/systems/workspace";
import {
  buildWorktreeFixture,
  discoveredWorktreeFixture,
  emptyWorktreeListingFixture,
} from "@/systems/workspace/mocks/worktree-fixtures";

import { OsShellContext, type OsShellHandle } from "../../contexts/os-shell-context";
import type { DesktopShellModel } from "../../hooks/use-desktop-shell-model";
import { useWorktreeDialogTargets } from "../../hooks/use-worktree-dialog-targets";
import { WorktreeCreateDialogBoundary } from "../worktree-dialog-boundaries";
import { DesktopWorktreeDialogs } from "../desktop-worktree-dialogs";

const mocks = vi.hoisted(() => ({
  adopt: vi.fn(),
  detail: vi.fn(),
  remove: vi.fn(),
}));

vi.mock("@/systems/workspace", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/workspace")>()),
  useAdoptWorktree: mocks.adopt,
  useRemoveWorktree: mocks.remove,
  useWorktreeDetailContext: mocks.detail,
  useWorktrees: () => ({ data: undefined }),
}));

vi.mock("@/systems/session", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session")>()),
  useSessions: () => ({ data: [] }),
}));

const PAYMENTS = buildWorktreeFixture({ id: "wt_payments", name: "payments" });
const BILLING = buildWorktreeFixture({ id: "wt_billing", name: "billing" });

const FINISHED: WorktreeExitProgress = {
  operationID: "op-1",
  action: "push",
  phases: [{ phase: "push", state: "completed" }],
  status: "completed",
};

function detailModel(worktree: typeof PAYMENTS): Partial<WorktreeDetailModel> {
  return {
    worktree,
    state: "missing",
    isRunning: false,
    onAction: vi.fn(),
    progress: FINISHED,
    onDismissProgress: vi.fn(),
  };
}

const SHELL = { coordinator: {} } as unknown as OsShellHandle;
const SHELL_MODEL = {
  setWorktreeCreateWorkspaceId: vi.fn(),
  worktreeCreateWorkspaceId: null,
  workspaces: [],
} as unknown as DesktopShellModel;

function Harness() {
  const targets = useWorktreeDialogTargets();
  return (
    <>
      <button onClick={() => targets.requestContextWorktree("ws_a", PAYMENTS)} type="button">
        Details of payments
      </button>
      <button onClick={() => targets.requestContextWorktree("ws_a", BILLING)} type="button">
        Details of billing
      </button>
      <button
        onClick={() =>
          targets.requestAdopt("ws_a", {
            key: "discovered",
            kind: "discovered",
            displayState: "discovered",
            name: discoveredWorktreeFixture.name,
            branch: discoveredWorktreeFixture.branch,
            path: discoveredWorktreeFixture.path,
            activityAt: null,
            selectable: true,
            inertReason: null,
            adoptable: true,
            worktree: null,
            discovered: discoveredWorktreeFixture,
          })
        }
        type="button"
      >
        Adopt
      </button>
      <button
        onClick={() =>
          targets.requestRemove("ws_a", {
            key: PAYMENTS.id,
            kind: "worktree",
            displayState: "ready",
            name: PAYMENTS.name,
            branch: PAYMENTS.branch,
            path: PAYMENTS.path,
            activityAt: null,
            selectable: true,
            inertReason: null,
            adoptable: false,
            worktree: PAYMENTS,
            discovered: null,
          })
        }
        type="button"
      >
        Remove
      </button>
      <DesktopWorktreeDialogs model={SHELL_MODEL} worktreeDialogs={targets} />
    </>
  );
}

function renderHarness() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <OsShellContext value={SHELL}>
        <Harness />
      </OsShellContext>
    </QueryClientProvider>
  );
}

describe("Worktree creation of the desktop shell", () => {
  it("Should keep the random suggestion across renders and avoid local and discovered branches", ({
    onTestFinished,
  }) => {
    const random = vi.spyOn(Math, "random").mockReturnValue(0);
    onTestFinished(() => random.mockRestore());
    const queryClient = new QueryClient();
    const listing = {
      ...emptyWorktreeListingFixture,
      worktrees: [buildWorktreeFixture({ name: "existing", branch: "calm-badger" })],
      discovered: [{ ...discoveredWorktreeFixture, branch: "calm-badger-2" }],
    };
    const view = () => (
      <QueryClientProvider client={queryClient}>
        <WorktreeCreateDialogBoundary
          workspaceId="ws_a"
          workspaceName="Payments"
          listing={listing}
          scopeId="scope-a"
          onOpenChange={vi.fn()}
        />
      </QueryClientProvider>
    );
    const { rerender } = render(view());
    expect(screen.getByTestId("worktree-create-name")).toHaveAttribute(
      "placeholder",
      "calm-badger-3"
    );
    random.mockReturnValue(0.75);
    rerender(view());
    expect(screen.getByTestId("worktree-create-name")).toHaveAttribute(
      "placeholder",
      "calm-badger-3"
    );
  });
});

describe("Worktree details of the desktop shell", () => {
  it("Should open the details again while the report of an operation is on screen", async () => {
    mocks.detail.mockImplementation(({ worktreeId }: { worktreeId: string }) =>
      detailModel(worktreeId === BILLING.id ? BILLING : PAYMENTS)
    );
    const user = userEvent.setup();
    renderHarness();

    // A modal dialog hides the page behind it, so the opener is clicked without a role query.
    fireEvent.click(screen.getByText("Details of payments"));
    expect(await screen.findByRole("dialog", { name: /payments/ })).toBeInTheDocument();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(screen.getByLabelText("Worktree exit progress")).toBeInTheDocument();

    fireEvent.click(screen.getByText("Details of payments"));
    expect(await screen.findByRole("dialog", { name: /payments/ })).toBeInTheDocument();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());

    fireEvent.click(screen.getByText("Details of billing"));
    expect(await screen.findByRole("dialog", { name: /billing/ })).toBeInTheDocument();
  });
});

describe("Failed worktree mutations of the desktop shell", () => {
  it("Should say why an adoption failed when the daemon sent no refusal", async () => {
    const mutate = vi.fn();
    mocks.adopt.mockReturnValue({ error: new Error("Failed to fetch"), isPending: false, mutate });
    renderHarness();

    fireEvent.click(screen.getByText("Adopt"));
    const dialog = await screen.findByTestId("worktree-adopt-confirm");
    expect(within(dialog).getByRole("alert")).toHaveTextContent("Failed to fetch");
    fireEvent.click(within(dialog).getByTestId("worktree-adopt-submit"));
    expect(mutate).toHaveBeenCalledTimes(1);
  });

  it("Should require consent to late writes without authorizing unrestricted force or branch deletion", async () => {
    const mutate = vi.fn();
    mocks.remove.mockReturnValue({
      error: new WorktreeApiError("Confirmation required", 409, {
        code: "worktree_submodules_require_confirmation",
        risk: {},
      }),
      isError: true,
      isPending: false,
      mutate,
      variables: { worktreeID: PAYMENTS.id, force: false },
    });
    renderHarness();
    fireEvent.click(screen.getByText("Remove"));
    const dialog = await screen.findByTestId("worktree-remove-dialog");
    expect(within(dialog).queryByTestId("worktree-remove-delete-branch")).not.toBeInTheDocument();
    expect(mutate).not.toHaveBeenCalled();
    expect(dialog).toHaveTextContent(
      "You can lose files and submodule commits written after the safety check."
    );
    const submit = within(dialog).getByRole("button", { name: "Force remove" });
    const consent = within(dialog).getByRole("checkbox", {
      name: "I stopped all writes and accept this risk.",
    });
    expect(consent).not.toBeChecked();
    expect(submit).toBeDisabled();
    fireEvent.click(submit);
    expect(mutate).not.toHaveBeenCalled();
    fireEvent.click(consent);
    expect(submit).toBeEnabled();
    fireEvent.click(submit);
    expect(submit).toBeDisabled();
    expect(mutate).toHaveBeenCalledWith(
      { worktreeID: PAYMENTS.id, force: false, deleteBranch: false, confirmSubmodules: true },
      expect.anything()
    );
  });

  it("Should say why a removal failed when no step of the dialog explains it", async () => {
    mocks.remove.mockReturnValue({
      error: new Error("Failed to fetch"),
      isError: true,
      isPending: false,
      mutate: vi.fn(),
      variables: { worktreeID: PAYMENTS.id, force: false },
    });
    renderHarness();

    fireEvent.click(screen.getByText("Remove"));
    const dialog = await screen.findByTestId("worktree-remove-dialog");
    expect(within(dialog).getByRole("alert")).toHaveTextContent("Failed to fetch");
  });
});
