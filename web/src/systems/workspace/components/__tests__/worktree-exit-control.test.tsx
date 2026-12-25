import { LocaleProvider } from "@compozy/i18n/react";
import { TooltipProvider } from "@compozy/ui";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { SessionCreateProvider, createSessionCreateStore } from "@/systems/session";
import { statusKeys } from "@/systems/status/lib/query-keys";
import { prepareWorktreeExitPlan, runWorktreeExitAction } from "../../adapters/worktree-exit-api";
import { useWorktreeDetailContext } from "../../hooks/use-worktree-detail-context";
import { workspaceKeys } from "../../lib/query-keys";
import { buildWorktreeFixture } from "../../mocks/worktree-fixtures";
import {
  exitPlanCommitFixture,
  exitPlanNoRemoteFixture,
  exitPlanOpenPrFixture,
  exitPlanPushFixture,
  exitPlanViewPrFixture,
  forgeCapabilitiesFixture,
} from "../../mocks/worktree-exit-fixtures";
import type { WorktreeExitPlanPayload } from "../../types";
import { WorktreeCommitDialog } from "../worktree-commit-dialog";
import { WorktreeDetailDialog } from "../worktree-detail-dialog";
import { WorktreePrDialog } from "../worktree-pr-dialog";

import { toast } from "@compozy/ui";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { toWorktreeExitLadder } from "../../lib/worktree-exit-ladder";
import { WorktreeExitControl } from "../worktree-exit-control";

describe("WorktreeExitControl", () => {
  it("Should translate the GitHub action and keep the original action and other providers' labels", async () => {
    const user = userEvent.setup();
    const onAction = vi.fn();
    const ladder = toWorktreeExitLadder(exitPlanViewPrFixture);
    const view = render(
      <LocaleProvider locale="pt-BR">
        <WorktreeExitControl ladder={ladder} onAction={onAction} />
      </LocaleProvider>
    );

    await user.click(screen.getByRole("button", { name: "Ver PR" }));
    expect(onAction).toHaveBeenCalledWith(ladder.primary);
    expect(ladder.primary?.label).toBe("View PR");
    view.rerender(
      <LocaleProvider locale="pt-BR">
        <WorktreeExitControl
          ladder={{ ...ladder, forge: { ...forgeCapabilitiesFixture, provider: "other" } }}
          onAction={onAction}
        />
      </LocaleProvider>
    );
    expect(screen.getByRole("button", { name: "View PR" })).toBeEnabled();
  });

  it("Should reveal daemon-computed alternatives without breaking the menu", async () => {
    const user = userEvent.setup();

    render(
      <WorktreeExitControl
        ladder={toWorktreeExitLadder(exitPlanNoRemoteFixture)}
        onAction={vi.fn()}
      />
    );

    await user.click(screen.getByRole("button", { name: "Git actions" }));

    const menu = await screen.findByRole("menu", { name: "Git actions" });

    expect(menu).toBeInTheDocument();
    expect(menu.querySelector("[data-slot='dropdown-menu-group']")).toBeInTheDocument();
  });
});

vi.mock("../../adapters/worktree-exit-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/worktree-exit-api")>()),
  prepareWorktreeExitPlan: vi.fn(),
  runWorktreeExitAction: vi.fn(),
}));

function ColdWorktreeExit({ onPrepareError }: { onPrepareError?: (message: string) => void }) {
  const model = useWorktreeDetailContext({
    workspaceId: "ws_cold",
    worktreeId: "wt_cold",
    enabled: false,
    onPrepareError,
  });
  return (
    <>
      {model.ladder ? (
        <WorktreeExitControl
          ladder={model.ladder}
          isRunning={model.isRunning}
          onAction={model.onAction}
        />
      ) : null}
      {model.commitDialog ? <WorktreeCommitDialog {...model.commitDialog} /> : null}
      {model.prDialog ? <WorktreePrDialog {...model.prDialog} /> : null}
    </>
  );
}

describe("WorktreeDetailDialog", () => {
  it("Should name the empty submodule folders with the command that fills them", () => {
    const detail = (folders?: string[]) => (
      <LocaleProvider locale="pt-BR">
        <TooltipProvider>
          <WorktreeDetailDialog
            open
            onOpenChange={vi.fn()}
            model={{
              worktree: buildWorktreeFixture({ empty_submodules: folders }),
              status: undefined,
              forgeStatus: undefined,
              ladder: undefined,
              state: "ready",
              isRunning: false,
              onAction: vi.fn(),
              progress: undefined,
              onDismissProgress: vi.fn(),
            }}
          />
        </TooltipProvider>
      </LocaleProvider>
    );
    const view = render(detail(["libs/shared", "vendor/sdk"]));

    const notice = screen.getByRole("note");
    expect(notice).toHaveTextContent("libs/shared e vendor/sdk");
    expect(notice).toHaveTextContent("git submodule update --init --recursive");

    view.rerender(detail());
    expect(screen.queryByRole("note")).not.toBeInTheDocument();
  });
});

function renderColdExit(plan: WorktreeExitPlanPayload) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  queryClient.setQueryData(workspaceKeys.list(), []);
  queryClient.setQueryData(statusKeys.current(), {});
  queryClient.setQueryData(workspaceKeys.worktrees("ws_cold"), {
    worktrees: [buildWorktreeFixture({ id: "wt_cold", workspace_id: "ws_cold" })],
    discovered: [],
  });
  queryClient.setQueryData(workspaceKeys.worktreeStatus("ws_cold", "wt_cold"), {
    worktree_id: "wt_cold",
    status: {},
  });
  queryClient.setQueryData(workspaceKeys.worktreeExit("ws_cold", "wt_cold"), {
    ...plan,
    worktree_id: "wt_cold",
  });
  render(
    <QueryClientProvider client={queryClient}>
      <SessionCreateProvider store={createSessionCreateStore()}>
        <ColdWorktreeExit />
      </SessionCreateProvider>
    </QueryClientProvider>
  );
}

// Invariant: a dialog keeps its text until the daemon accepts the action, and a refusal always
// reaches the operator. The stream carries no frame for a refused action.
describe("Refused exit actions", () => {
  it("Should keep the commit message until the daemon accepts it", async () => {
    let refuse!: (error: Error) => void;
    vi.mocked(runWorktreeExitAction)
      .mockReset()
      .mockImplementationOnce(
        () =>
          new Promise((_resolve, reject) => {
            refuse = reject;
          })
      )
      .mockResolvedValueOnce("op-commit");
    const user = userEvent.setup();
    renderColdExit(exitPlanCommitFixture);

    await user.click(screen.getByRole("button", { name: "Commit" }));
    const dialog = await screen.findByRole("dialog");
    await user.type(within(dialog).getByRole("textbox"), "Retry failed payments");
    await user.click(within(dialog).getByRole("button", { name: "Commit" }));
    // The answer is still open, so Escape must not throw the message away.
    await user.keyboard("{Escape}");
    expect(within(dialog).getByRole("textbox")).toHaveValue("Retry failed payments");

    await act(async () => refuse(new Error("The worktree is busy")));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent("The worktree is busy");
    expect(within(dialog).getByRole("textbox")).toHaveValue("Retry failed payments");

    await user.click(within(dialog).getByRole("button", { name: "Commit" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(runWorktreeExitAction).toHaveBeenLastCalledWith("ws_cold", "wt_cold", {
      action: "commit",
      message: "Retry failed payments",
    });
  });

  it("Should keep the pull request text when the daemon refuses it", async () => {
    vi.mocked(prepareWorktreeExitPlan)
      .mockReset()
      .mockResolvedValue({ ...exitPlanOpenPrFixture, worktree_id: "wt_cold" });
    vi.mocked(runWorktreeExitAction)
      .mockReset()
      .mockRejectedValueOnce(new Error("GitHub refused the pull request"));
    const user = userEvent.setup();
    renderColdExit(exitPlanOpenPrFixture);

    await user.click(screen.getByRole("button", { name: "Open PR" }));
    const title = await screen.findByLabelText("Title");
    await user.clear(title);
    await user.type(title, "Retry failed payments");
    const dialog = screen.getByRole("dialog");
    await user.click(within(dialog).getByRole("button", { name: "Open PR" }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "GitHub refused the pull request"
    );
    expect(screen.getByLabelText("Title")).toHaveValue("Retry failed payments");
  });

  it("Should say why the daemon refused an action that has no dialog", async () => {
    vi.mocked(runWorktreeExitAction)
      .mockReset()
      .mockRejectedValueOnce(new Error("The worktree is busy"));
    const failure = vi.spyOn(toast, "error");
    const user = userEvent.setup();
    renderColdExit(exitPlanPushFixture);

    await user.click(screen.getByRole("button", { name: "Push" }));
    await waitFor(() => expect(failure).toHaveBeenCalledWith("The worktree is busy"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Push" })).toBeEnabled());
    failure.mockRestore();
  });
});

describe("PR action preparation", () => {
  it("Should translate GitHub actions in place and submit the unmodified PR draft", async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn();
    const dialog = (
      <WorktreePrDialog
        open
        onOpenChange={vi.fn()}
        onSubmit={onSubmit}
        worktreeName="payments"
        ladder={toWorktreeExitLadder(exitPlanOpenPrFixture)}
        prefill={exitPlanOpenPrFixture.pr_prefill ?? undefined}
      />
    );
    const view = render(<LocaleProvider locale="en">{dialog}</LocaleProvider>);
    expect(screen.getByRole("button", { name: "Open PR" })).toBeEnabled();
    const title = screen.getByLabelText("Title");
    await user.clear(title);
    await user.type(title, "Keep Open PR verbatim");

    view.rerender(<LocaleProvider locale="pt-BR">{dialog}</LocaleProvider>);
    expect(screen.getByLabelText("Título")).toBe(title);
    expect(screen.getByRole("button", { name: "Abrir PR" })).toBeEnabled();
    await user.click(screen.getByRole("button", { name: "Ações do PR" }));
    await user.click(await screen.findByRole("menuitem", { name: "Abrir PR (rascunho)" }));
    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({ key: "draft" }), {
      title: "Keep Open PR verbatim",
      body: exitPlanOpenPrFixture.pr_prefill?.body,
    });
  });

  it("Should keep the PR text after an outside press and close with Escape", async () => {
    const user = userEvent.setup();
    const onOpenChange = vi.fn();
    render(
      <WorktreePrDialog
        open
        onOpenChange={onOpenChange}
        onSubmit={vi.fn()}
        worktreeName="payments"
        ladder={toWorktreeExitLadder(exitPlanOpenPrFixture)}
      />
    );
    const title = screen.getByLabelText("Title");
    await user.type(title, "Retry the failed payments");

    await user.click(document.querySelector<HTMLElement>('[data-slot="dialog-overlay"]')!);
    expect(onOpenChange).not.toHaveBeenCalled();
    expect(title).toHaveValue("Retry the failed payments");

    await user.keyboard("{Escape}");
    expect(onOpenChange).toHaveBeenCalledExactlyOnceWith(false, expect.anything());
  });

  it("Should resolve a cold native capability before opening the PR dialog", async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const prepared = {
      ...exitPlanOpenPrFixture,
      worktree_id: "wt_cold",
      forge: {
        ...exitPlanOpenPrFixture.forge!,
        base_repository: "acme/payments",
        head_owner: "contributor",
      },
    };
    const cold: WorktreeExitPlanPayload = {
      ...prepared,
      forge: undefined,
      pr_prefill: undefined,
      actions: prepared.actions.map(row =>
        row.action === "open_pr"
          ? { ...row, url: "https://github.com/acme/repo/compare/main...feature" }
          : row
      ),
    };
    queryClient.setQueryData(workspaceKeys.list(), []);
    queryClient.setQueryData(statusKeys.current(), {});
    queryClient.setQueryData(workspaceKeys.worktrees("ws_cold"), {
      worktrees: [buildWorktreeFixture({ id: "wt_cold", workspace_id: "ws_cold" })],
      discovered: [],
    });
    queryClient.setQueryData(workspaceKeys.worktreeStatus("ws_cold", "wt_cold"), {
      worktree_id: "wt_cold",
      status: {},
    });
    queryClient.setQueryData(workspaceKeys.worktreeExit("ws_cold", "wt_cold"), cold);
    let resolvePreparation!: (plan: WorktreeExitPlanPayload) => void;
    vi.mocked(prepareWorktreeExitPlan).mockImplementation(
      () =>
        new Promise(resolve => {
          resolvePreparation = resolve;
        })
    );
    vi.mocked(runWorktreeExitAction).mockResolvedValue("op-cold");
    const openBrowser = vi.spyOn(window, "open").mockImplementation(() => null);
    const user = userEvent.setup();
    const view = render(
      <QueryClientProvider client={queryClient}>
        <SessionCreateProvider store={createSessionCreateStore()}>
          <ColdWorktreeExit />
        </SessionCreateProvider>
      </QueryClientProvider>
    );
    expect(prepareWorktreeExitPlan).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Open PR" }));
    await waitFor(() => expect(prepareWorktreeExitPlan).toHaveBeenCalledWith("ws_cold", "wt_cold"));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(openBrowser).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Open PR" })).toBeDisabled();
    await act(async () => resolvePreparation(prepared));
    expect(await screen.findByLabelText("Title")).toHaveValue(prepared.pr_prefill?.title);
    expect(document.querySelector('[data-slot="worktree-pr-base-target"]')).toHaveTextContent(
      `acme/payments:${prepared.base}`
    );
    expect(screen.getByLabelText("Description")).toHaveValue(prepared.pr_prefill?.body);
    await user.click(screen.getByRole("button", { name: "PR actions" }));
    expect(await screen.findByRole("menuitem", { name: "Open PR (draft)" })).toBeEnabled();
    expect(openBrowser).not.toHaveBeenCalled();
    await user.click(screen.getByRole("menuitem", { name: "Open PR (draft)" }));
    await waitFor(() =>
      expect(runWorktreeExitAction).toHaveBeenCalledWith("ws_cold", "wt_cold", {
        action: "open_pr",
        draft: true,
        title: prepared.pr_prefill?.title,
        body: prepared.pr_prefill?.body,
        base: prepared.base,
      })
    );
    view.unmount();
    queryClient.clear();
    openBrowser.mockRestore();
  });

  it("Should report a failed preparation once and keep the action retryable", async () => {
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    queryClient.setQueryData(workspaceKeys.list(), []);
    queryClient.setQueryData(statusKeys.current(), {});
    queryClient.setQueryData(workspaceKeys.worktrees("ws_cold"), {
      worktrees: [buildWorktreeFixture({ id: "wt_cold", workspace_id: "ws_cold" })],
      discovered: [],
    });
    queryClient.setQueryData(workspaceKeys.worktreeStatus("ws_cold", "wt_cold"), {
      worktree_id: "wt_cold",
      status: {},
    });
    queryClient.setQueryData(workspaceKeys.worktreeExit("ws_cold", "wt_cold"), {
      ...exitPlanOpenPrFixture,
      worktree_id: "wt_cold",
    });
    vi.mocked(prepareWorktreeExitPlan).mockReset();
    vi.mocked(prepareWorktreeExitPlan).mockRejectedValue(new Error("forge request timed out"));
    const onPrepareError = vi.fn();
    const user = userEvent.setup();
    const view = render(
      <QueryClientProvider client={queryClient}>
        <SessionCreateProvider store={createSessionCreateStore()}>
          <ColdWorktreeExit onPrepareError={onPrepareError} />
        </SessionCreateProvider>
      </QueryClientProvider>
    );
    await user.click(screen.getByRole("button", { name: "Open PR" }));
    await waitFor(() => expect(onPrepareError).toHaveBeenCalledWith("forge request timed out"));
    expect(onPrepareError).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole("button", { name: "Open PR" })).toBeEnabled());
    view.unmount();
    queryClient.clear();
  });
});
