import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { delay, http, HttpResponse } from "msw";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createMswFetch } from "@/test/msw-fetch";
import { resetProfileViews, setProfileView } from "@/systems/profiles";
import { LoopConfigureDialog } from "../configure/loop-configure-dialog";
import { handlers } from "../../mocks";
import { worktreeHandlers } from "@/systems/workspace/mocks/worktree-handlers";
import {
  loopConfigFixture,
  loopDetailByName,
  loopEffectiveConfigFixture,
} from "../../mocks/fixtures";

const WS = "ws_default";
const delivery = loopDetailByName.get("quality-gate-demo")!;
const watch = loopDetailByName.get("review-and-fix")!;

interface CapturedConfig {
  config: Record<string, unknown>;
}

let putBodies: CapturedConfig[] = [];

function captureHandlers() {
  return [
    http.put("/api/workspaces/:workspaceId/loops/:name/config", async ({ request }) => {
      const body = (await request.json()) as CapturedConfig;
      putBodies.push(body);
      return HttpResponse.json({ config: body.config });
    }),
    ...handlers,
    ...worktreeHandlers,
  ];
}

function failingHandlers() {
  return [
    http.put("/api/workspaces/:workspaceId/loops/:name/config", () =>
      HttpResponse.json({ error: "boom" }, { status: 500 })
    ),
    ...handlers,
    ...worktreeHandlers,
  ];
}

function renderSheet(
  options: {
    loop?: typeof delivery;
    config?: typeof loopConfigFixture | null;
  } = {}
) {
  const loop = options.loop ?? delivery;
  const config = options.config === undefined ? loopConfigFixture : options.config;
  const onOpenChange = vi.fn<(open: boolean) => void>();
  const onOpenEditor = vi.fn<() => void>();
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);
  render(
    <LoopConfigureDialog
      open
      workspaceId={WS}
      loop={loop}
      config={config}
      effectiveConfig={loopEffectiveConfigFixture}
      onOpenChange={onOpenChange}
      onOpenEditor={onOpenEditor}
    />,
    { wrapper }
  );
  return { onOpenChange, onOpenEditor };
}

function rowSwitch(testId: string) {
  return within(screen.getByTestId(testId)).getByRole("switch");
}

describe("LoopConfigureDialog", () => {
  beforeEach(() => {
    resetProfileViews();
    putBodies = [];
    vi.stubGlobal("fetch", createMswFetch(captureHandlers));
  });

  afterEach(() => {
    resetProfileViews();
    vi.unstubAllGlobals();
  });

  // The mounted configuration form owns draft isolation across profile switches.
  it("Should discard a foreign profile's unsaved configuration", () => {
    setProfileView({ kind: "profile", profile: "engineering" });
    renderSheet({ config: null });
    const input = screen.getByTestId("loop-configure-limit-input-iteration_cap");
    fireEvent.change(input, { target: { value: "80" } });
    expect(input).toHaveValue(80);
    void act(() => setProfileView({ kind: "profile", profile: "studio" }));
    expect(screen.getByTestId("loop-configure-limit-input-iteration_cap")).toHaveValue(null);
    expect(putBodies).toEqual([]);
  });

  // Invariant: the dialog's chrome opens at once and the settings arriving fills the SAME dialog.
  // A different dialog would close and reopen it (and replay its open animation) at the moment the
  // content lands, which is the flash this placeholder exists to prevent.
  it("Should open over placeholders and fill the same dialog when the settings arrive", () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) =>
      createElement(QueryClientProvider, { client: queryClient }, children);
    const onOpenChange = vi.fn<(open: boolean) => void>();
    const view = render(
      <LoopConfigureDialog
        name={delivery.name}
        onOpenChange={onOpenChange}
        open
        workspaceId={WS}
      />,
      { wrapper }
    );

    const dialog = screen.getByTestId("loop-configure-dialog");
    expect(within(dialog).getByText(`Configure ${delivery.name}`)).toBeInTheDocument();
    const body = within(dialog).getByTestId("loop-configure-loading");
    expect(within(body).getByText("Loading settings")).toBeInTheDocument();
    // Nothing can be saved or reset before the stored settings are known; Cancel still works.
    expect(within(dialog).getByTestId("loop-configure-save")).toBeDisabled();
    expect(within(dialog).getByTestId("loop-configure-reset")).toBeDisabled();
    fireEvent.click(within(dialog).getByTestId("loop-configure-cancel"));
    expect(onOpenChange).toHaveBeenCalledWith(false);

    view.rerender(
      <LoopConfigureDialog
        config={loopConfigFixture}
        effectiveConfig={loopEffectiveConfigFixture}
        loop={delivery}
        name={delivery.name}
        onOpenChange={onOpenChange}
        open
        workspaceId={WS}
      />
    );

    expect(screen.getByTestId("loop-configure-dialog")).toBe(dialog);
    expect(screen.queryByTestId("loop-configure-loading")).not.toBeInTheDocument();
    expect(screen.getByTestId("loop-configure-body")).toBeInTheDocument();
    expect(screen.getByTestId("loop-configure-save")).toBeEnabled();
  });

  it("Should lock structural edits and label the workspace editor action truthfully", () => {
    const { onOpenEditor } = renderSheet({ config: null });
    expect(screen.getByTestId("loop-configure-structural-note")).toHaveTextContent(
      /steps, inputs, and the goal stay fixed/i
    );
    const editAction = screen.getByTestId("loop-configure-edit-link");
    expect(editAction).toHaveTextContent("Edit");
    fireEvent.click(editAction);
    expect(onOpenEditor).toHaveBeenCalledTimes(1);
  });

  it("Should render no cost-cap field anywhere in the dialog", () => {
    renderSheet({ config: null });
    expect(screen.queryByTestId("loop-configure-limit-cost")).not.toBeInTheDocument();
    expect(screen.getByTestId("loop-configure-dialog")).not.toHaveTextContent(/cost cap/i);
  });

  it("Should disable a command check's command field when the check is toggled off", () => {
    renderSheet({ config: null });
    const command = screen.getByTestId("loop-configure-command-verify_build");
    expect(command).not.toBeDisabled();
    fireEvent.click(rowSwitch("loop-configure-check-verify_build"));
    expect(command).toBeDisabled();
    fireEvent.click(rowSwitch("loop-configure-check-verify_build"));
    expect(command).not.toBeDisabled();
  });

  it("Should render a locked, always-on switch and no command field for a structural check", () => {
    renderSheet({ config: null });
    const locked = rowSwitch("loop-configure-check-acceptance_review");
    expect(locked).toHaveAttribute("aria-disabled", "true");
    expect(locked).toHaveAttribute("aria-checked", "true");
    expect(
      screen.queryByTestId("loop-configure-command-acceptance_review")
    ).not.toBeInTheDocument();
  });

  it("Should show an empty state when the loop declares no verification checks", () => {
    renderSheet({ loop: watch, config: null });
    expect(screen.getByTestId("loop-configure-checks-empty")).toBeInTheDocument();
  });

  it("Should select each non-default re-attempt strategy", () => {
    renderSheet({ config: null });
    expect(screen.getByTestId("loop-configure-strategy-failed-only")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    fireEvent.click(screen.getByTestId("loop-configure-strategy-full-body"));
    expect(screen.getByTestId("loop-configure-strategy-full-body")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    expect(screen.getByTestId("loop-configure-strategy-failed-only")).toHaveAttribute(
      "aria-checked",
      "false"
    );
    fireEvent.click(screen.getByTestId("loop-configure-strategy-halt"));
    expect(screen.getByTestId("loop-configure-strategy-halt")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    expect(screen.getByTestId("loop-configure-strategy-full-body")).toHaveAttribute(
      "aria-checked",
      "false"
    );
  });

  it("Should preserve a large iteration cap and clamp the no-progress window", () => {
    renderSheet({ config: null });
    const input = screen.getByTestId("loop-configure-limit-input-iteration_cap");
    fireEvent.change(input, { target: { value: "500" } });
    expect(input).toHaveValue(500);
    const window = screen.getByTestId("loop-configure-limit-input-no_progress_window");
    fireEvent.change(window, { target: { value: "50" } });
    expect(window).toHaveValue(30);
  });

  it("Should reset every edit back to the inherited defaults", () => {
    renderSheet({ config: null });
    const gate = rowSwitch("loop-configure-human-gate");
    fireEvent.click(gate);
    expect(gate).toHaveAttribute("aria-checked", "true");
    fireEvent.change(screen.getByTestId("loop-configure-limit-input-iteration_cap"), {
      target: { value: "80" },
    });
    fireEvent.click(screen.getByTestId("loop-configure-reset"));
    expect(rowSwitch("loop-configure-human-gate")).toHaveAttribute("aria-checked", "false");
    expect(screen.getByTestId("loop-configure-limit-input-iteration_cap")).toHaveValue(null);
  });

  it("Should PUT the edited config to loop_config and close on save", async () => {
    const { onOpenChange } = renderSheet({ config: null });
    fireEvent.click(rowSwitch("loop-configure-human-gate"));
    fireEvent.click(screen.getByTestId("loop-configure-strategy-halt"));
    fireEvent.change(screen.getByTestId("loop-configure-limit-input-iteration_cap"), {
      target: { value: "80" },
    });
    fireEvent.change(screen.getByTestId("loop-configure-command-verify_build"), {
      target: { value: "go test ./..." },
    });
    fireEvent.click(screen.getByTestId("loop-configure-save"));

    await waitFor(() => expect(putBodies).toHaveLength(1));
    expect(putBodies[0].config).toMatchObject({
      iteration_cap: 80,
      human_gate_enabled: true,
      reattempt_strategy: "halt",
      budget_on_exceeded: "escalate",
      enabled_checks_json: { verify_build: { enabled: true, command: "go test ./..." } },
    });
    expect(putBodies[0].config).not.toHaveProperty("budget_usd");
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));
  });

  it("Should seed the sheet from the stored config", () => {
    renderSheet({ config: loopConfigFixture });
    expect(rowSwitch("loop-configure-human-gate")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("loop-configure-limit-input-iteration_cap")).toHaveValue(16);
  });

  it("Should preserve an API-authored directory while editing another setting", async () => {
    renderSheet({
      config: {
        ...loopConfigFixture,
        environment: { mode: "directory", directory: "packages/api" },
      },
    });
    const modes = await screen.findByTestId("loop-configure-environment-mode");
    const readOnlyDirectory = within(modes).getByRole("button", {
      name: "Directory (read-only)",
    });
    expect(readOnlyDirectory).toHaveAttribute("aria-pressed", "true");
    expect(readOnlyDirectory).toBeDisabled();
    expect(within(modes).queryByRole("button", { name: "Per-run" })).not.toBeInTheDocument();
    const directory = screen.getByLabelText("Directory");
    expect(directory).toHaveValue("packages/api");
    expect(directory).toHaveAttribute("readonly");

    fireEvent.click(rowSwitch("loop-configure-human-gate"));
    fireEvent.click(screen.getByTestId("loop-configure-save"));

    await waitFor(() => expect(putBodies).toHaveLength(1));
    expect(putBodies[0].config).toMatchObject({
      environment: { mode: "directory", directory: "packages/api" },
      human_gate_enabled: false,
    });
  });

  it("Should close without saving via the header close and Cancel", () => {
    const { onOpenChange } = renderSheet({ config: null });
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(onOpenChange).toHaveBeenLastCalledWith(false);
    fireEvent.click(screen.getByTestId("loop-configure-cancel"));
    expect(onOpenChange).toHaveBeenLastCalledWith(false);
    expect(putBodies).toHaveLength(0);
  });

  it("Should persist the budget-on-exceeded policy and clear an emptied limit", async () => {
    renderSheet({ config: null });
    fireEvent.change(screen.getByTestId("loop-configure-limit-policy"), {
      target: { value: "escalate" },
    });
    const cap = screen.getByTestId("loop-configure-limit-input-iteration_cap");
    fireEvent.change(cap, { target: { value: "42" } });
    fireEvent.change(cap, { target: { value: "" } });
    fireEvent.click(screen.getByTestId("loop-configure-save"));
    await waitFor(() => expect(putBodies).toHaveLength(1));
    expect(putBodies[0].config).toMatchObject({
      budget_on_exceeded: "escalate",
      iteration_cap: null,
    });
  });

  it("Should disable the strategy cards and Save while a save is in flight", async () => {
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => [
        http.put("/api/workspaces/:workspaceId/loops/:name/config", async () => {
          await delay("infinite");
          return HttpResponse.json({ config: {} });
        }),
        ...handlers,
        ...worktreeHandlers,
      ])
    );
    renderSheet({ config: null });
    fireEvent.click(screen.getByTestId("loop-configure-save"));
    await waitFor(() =>
      expect(screen.getByTestId("loop-configure-strategy-full-body")).toBeDisabled()
    );
    expect(screen.getByTestId("loop-configure-save")).toBeDisabled();
    // The shared shell withdraws the header close while a save is in flight
    // rather than disabling it, so the only exits are Cancel and Escape.
    expect(screen.queryByRole("button", { name: "Close" })).toBeNull();
    expect(screen.getByTestId("loop-configure-edit-link")).toBeDisabled();
  });

  it("Should keep the sheet open when the save fails", async () => {
    const onOpenChange = vi.fn<(open: boolean) => void>();
    const onOpenEditor = vi.fn<() => void>();
    vi.stubGlobal("fetch", createMswFetch(failingHandlers));
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) =>
      createElement(QueryClientProvider, { client: queryClient }, children);
    render(
      <LoopConfigureDialog
        open
        workspaceId={WS}
        loop={delivery}
        config={null}
        effectiveConfig={loopEffectiveConfigFixture}
        onOpenChange={onOpenChange}
        onOpenEditor={onOpenEditor}
      />,
      { wrapper }
    );
    fireEvent.click(screen.getByTestId("loop-configure-save"));
    await waitFor(() => expect(screen.getByTestId("loop-configure-save")).not.toBeDisabled());
    expect(onOpenChange).not.toHaveBeenCalled();
  });
});
