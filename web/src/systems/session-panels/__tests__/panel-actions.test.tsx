// Suite: panel actions (ADR-007, US-030, UT-048)
// Invariant: an action request names the binding by the drawn revision and action id and never
// carries the bound input; a confirmed action runs only after the host dialog; one action runs
// at most once at a time; a denial, a stale binding and a tool error each show at the action; a
// retry after an unknown outcome resends the first request and key, and a new try gets a new key.
// Boundary IN: runPanelAction, action store, PanelActionButton and the localized action error.
// Boundary OUT: transport (panel session suite), the action tool itself (daemon suites).

import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { UIProvider } from "@compozy/ui";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { invokeSessionPanelAction } from "../adapters/session-panels-api";
import { PanelBlockHostContext } from "../contexts/panel-block-context";
import { PanelBlockList } from "../components/blocks/panel-block-view";
import { runPanelAction, type RunPanelActionDeps } from "../hooks/use-panel-actions";
import { SessionPanelApiError } from "../lib/panel-api-error";
import { panelActionStaleMessage } from "../lib/panel-actions";
import { PUBLISH_ACTION, RERUN_ACTION } from "../mocks/panel-fixtures";
import { createPanelActionStore } from "../stores/panel-action-store";
import type { PanelActionResponse, PanelBlock } from "../types";

type Invoke = RunPanelActionDeps["invoke"];

const RESULT: PanelActionResponse = {
  result: { bytes: 2, duration_ms: 5, truncated: false, structured: { ok: true } },
};

function deps(invoke: RunPanelActionDeps["invoke"], onStale = vi.fn()): RunPanelActionDeps {
  return { store: createPanelActionStore(), invoke, revision: () => "r7", onStale };
}

function renderAction(block: PanelBlock, actionDeps: RunPanelActionDeps) {
  return render(
    <UIProvider>
      <PanelBlockHostContext
        value={{
          extensionName: "release-checks",
          actions: actionDeps.store,
          runAction: (action, options) => runPanelAction(actionDeps, action, options),
          renderBlocks: blocks => <PanelBlockList blocks={blocks} />,
          headerCondensed: false,
        }}
      >
        <PanelBlockList blocks={[block]} />
      </PanelBlockHostContext>
    </UIProvider>
  );
}

describe("panel actions [UT-048]", () => {
  it("Should send the drawn revision, the action id and the fields, never the bound input", async () => {
    const invoke = vi.fn<Invoke>(async () => RESULT);
    const actionDeps = deps(invoke);

    await runPanelAction(actionDeps, RERUN_ACTION, { fields: { note: "again" } });

    expect(invoke).toHaveBeenCalledTimes(1);
    const body = invoke.mock.calls[0]?.[0];
    expect(Object.keys(body ?? {}).sort()).toEqual(
      ["action_id", "confirmed", "fields", "idempotency_key", "revision"].sort()
    );
    expect(body).toMatchObject({
      revision: "r7",
      action_id: "rerun",
      fields: { note: "again" },
      confirmed: false,
    });
    expect(body?.idempotency_key).toEqual(expect.any(String));
    expect(JSON.stringify(body)).not.toContain("suite");
  });

  it("Should open the host dialog for a confirmed action and call nothing until confirmed", async () => {
    const invoke = vi.fn<Invoke>(async () => RESULT);
    const actionDeps = deps(invoke);

    await runPanelAction(actionDeps, PUBLISH_ACTION);
    expect(invoke).not.toHaveBeenCalled();
    expect(actionDeps.store.getSnapshot().context.confirming?.action.id).toBe("publish");

    const confirmed = actionDeps.store.getSnapshot().context.confirming;
    actionDeps.revision = () => "r8";
    await runPanelAction(actionDeps, PUBLISH_ACTION, {
      confirmed: true,
      revision: confirmed?.revision,
    });
    expect(invoke).toHaveBeenCalledWith(
      expect.objectContaining({ confirmed: true, revision: "r7" })
    );
  });

  it("Should send no second request while the action is in flight", async () => {
    let finish: (value: PanelActionResponse) => void = () => undefined;
    const invoke = vi.fn<Invoke>(
      () =>
        new Promise<PanelActionResponse>(resolve => {
          finish = resolve;
        })
    );
    const actionDeps = deps(invoke);
    renderAction({ type: "action", action: RERUN_ACTION }, actionDeps);

    const button = screen.getByTestId("panel-action-rerun");
    fireEvent.click(button);
    expect(button).toBeDisabled();
    fireEvent.click(button);
    await act(() => runPanelAction(actionDeps, RERUN_ACTION));
    expect(invoke).toHaveBeenCalledTimes(1);

    await act(async () => finish(RESULT));
    expect(button).not.toBeDisabled();
  });

  it("Should describe an invalid field and clear the error when corrected without invoking the action", () => {
    const invoke = vi.fn<Invoke>(async () => RESULT);
    renderAction(
      {
        type: "form",
        fields: [{ id: "suite", type: "text", label: "Test suite", required: true }],
        submit: { action: RERUN_ACTION },
      },
      deps(invoke)
    );
    const field = screen.getByRole("textbox", { name: /Test suite/ });
    fireEvent.click(screen.getByTestId("panel-action-rerun"));
    expect(field).toHaveAccessibleDescription("Test suite is required.");
    expect(field).toHaveAttribute("aria-invalid", "true");
    fireEvent.change(field, { target: { value: "web" } });
    expect(field).not.toHaveAttribute("aria-describedby");
    expect(field).not.toHaveAttribute("aria-invalid");
    expect(invoke).not.toHaveBeenCalled();
  });

  it("Should translate a nested daemon error at the failed action", async () => {
    const previous = getLocalePreference();
    const scope = { workspaceId: "ws-alpha", sessionId: "sess-work" };
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValue(
          Response.json(
            { error: { code: "panel_failed", message: "session panel request failed" } },
            { status: 500 }
          )
        )
    );
    try {
      setLocalePreference("pt-BR");
      const actionDeps = deps(body => invokeSessionPanelAction(scope, "release-checks", body));
      renderAction({ type: "action", action: RERUN_ACTION }, actionDeps);
      fireEvent.click(screen.getByTestId("panel-action-rerun"));
      expect(await screen.findByTestId("panel-action-rerun-error")).toHaveTextContent(
        "A solicitação do painel da sessão falhou."
      );
    } finally {
      vi.unstubAllGlobals();
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should render a denied action unavailable with the reason", async () => {
    const invoke = vi.fn<Invoke>(async () => {
      throw new SessionPanelApiError("Tool access is off for this profile.", 403, "tool_denied");
    });
    const actionDeps = deps(invoke);
    renderAction({ type: "action", action: RERUN_ACTION }, actionDeps);

    await act(async () => fireEvent.click(screen.getByTestId("panel-action-rerun")));

    expect(screen.getByTestId("panel-action-rerun")).toBeDisabled();
    expect(screen.getByTestId("panel-action-rerun-denied")).toHaveTextContent(
      "Tool access is off for this profile."
    );
  });

  it("Should reload the panel and say so after action_stale", async () => {
    const onStale = vi.fn();
    const invoke = vi.fn<Invoke>(async () => {
      throw new SessionPanelApiError("reload the panel before retrying", 409, "action_stale");
    });
    const actionDeps = deps(invoke, onStale);
    renderAction({ type: "action", action: RERUN_ACTION }, actionDeps);

    await act(async () => fireEvent.click(screen.getByTestId("panel-action-rerun")));

    expect(onStale).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("panel-action-rerun-error")).toHaveTextContent(
      panelActionStaleMessage()
    );
    expect(panelActionStaleMessage()).toBe("This changed. Try again.");
  });

  it("Should resend the first request and key after an unknown outcome", async () => {
    const invoke = vi
      .fn<Invoke>()
      .mockRejectedValueOnce(new TypeError("Failed to fetch"))
      .mockResolvedValue(RESULT);
    const actionDeps = deps(invoke);

    await runPanelAction(actionDeps, RERUN_ACTION, { fields: { note: "again" } });
    actionDeps.revision = () => "r8";
    await runPanelAction(actionDeps, RERUN_ACTION, { fields: { note: "again" } });
    await runPanelAction(actionDeps, RERUN_ACTION, { fields: { note: "again" } });

    const [lost, retry, next] = invoke.mock.calls.map(call => call[0]);
    expect(retry).toEqual(lost);
    expect(lost).toMatchObject({ revision: "r7" });
    expect(next).toMatchObject({ revision: "r8" });
    expect(next?.idempotency_key).not.toBe(lost?.idempotency_key);
  });

  it("Should use a new key for a new try after a daemon error or with other fields", async () => {
    const invoke = vi
      .fn<Invoke>()
      .mockRejectedValueOnce(new SessionPanelApiError("Refused.", 502, "tool_failed"))
      .mockRejectedValueOnce(new TypeError("Failed to fetch"))
      .mockResolvedValue(RESULT);
    const actionDeps = deps(invoke);

    await runPanelAction(actionDeps, RERUN_ACTION, { fields: { note: "one" } });
    await runPanelAction(actionDeps, RERUN_ACTION, { fields: { note: "one" } });
    await runPanelAction(actionDeps, RERUN_ACTION, { fields: { note: "two" } });

    const keys = invoke.mock.calls.map(call => call[0].idempotency_key);
    expect(new Set(keys).size).toBe(3);
    expect(invoke.mock.calls[2]?.[0]).toMatchObject({ fields: { note: "two" } });
  });

  it("Should show a tool error at the action and allow another try", async () => {
    const invoke = vi.fn<Invoke>(async () => {
      throw new SessionPanelApiError("The release service refused the token.", 502, "tool_failed");
    });
    const actionDeps = deps(invoke);
    renderAction({ type: "action", action: RERUN_ACTION }, actionDeps);

    await act(async () => fireEvent.click(screen.getByTestId("panel-action-rerun")));

    expect(screen.getByTestId("panel-action-rerun-error")).toHaveTextContent(
      "The release service refused the token."
    );
    expect(screen.getByTestId("panel-action-rerun")).not.toBeDisabled();
  });
});
