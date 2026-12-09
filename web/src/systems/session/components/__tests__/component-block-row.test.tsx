// Suite: transcript component actions in a session (transcript-components S6, `_uiux.md` S4, S5)
// Invariant: a card's host-run action reaches the daemon action route once per press while it
// runs (UT-040), and a prompt_session action sends nothing until the operator confirms the exact
// text (UT-039).
// Owning layer: ComponentBlockRow with its action scope over MSW at the fetch boundary.
// Canonical suite: this file.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { createMswFetch } from "@/test/msw-fetch";

import type { SessionComponentPart } from "../../lib/component-part";
import { sessionDetailOptions } from "../../lib/query-options";
import { SessionRuntimeRenderProvider } from "../../lib/session-runtime-render-context";
import { primarySessionFixture } from "../../mocks/fixtures";
import { ComponentBlockRow } from "../component-block-row";

const WORKSPACE_ID = primarySessionFixture.workspace_id ?? "";
const SESSION_ID = primarySessionFixture.id;
const MESSAGE = "Investigate and fix ENG-142: Fix login redirect";

const part: SessionComponentPart = {
  blockId: "cb_1",
  origin: "tool",
  componentId: "ext.fixture.issue_card",
  title: "Fixture issue",
  extension: "fixture",
  toolCallId: "tc-1",
  openuiName: "",
  fenceIndex: 0,
  nodePath: "",
  status: "ok",
  errorCode: "",
  live: false,
  block: {
    block: "v1",
    footer: "From Fixture",
    root: {
      type: "card",
      props: { title: "ENG-142 Fix login redirect" },
      children: [
        {
          type: "actions",
          props: {
            items: [
              { id: "assign", title: "Assign to me", kind: "tool", tool: "assign_issue" },
              { id: "fix", title: "Ask agent to fix", kind: "prompt_session", content: MESSAGE },
            ],
          },
        },
      ],
    },
  },
};

interface ActionCall {
  actionId: string;
  body: unknown;
}

let handlers: HttpHandler[] = [];

function actionHandlers(calls: ActionCall[], gate: Promise<void> = Promise.resolve()) {
  return [
    compozyApiMock.get("/api/workspaces", () => HttpResponse.json({ workspaces: [] })),
    compozyApiMock.get("/api/workspaces/{workspace_id}/sessions/{session_id}", () =>
      HttpResponse.json({ session: primarySessionFixture })
    ),
    compozyApiMock.get("/api/sessions/{session_id}/components/{block_id}/actions", () =>
      HttpResponse.json({ available_action_ids: ["assign", "fix"] })
    ),
    compozyApiMock.post(
      "/api/sessions/{session_id}/components/{block_id}/actions/{action_id}",
      async ({ params, request }) => {
        calls.push({ actionId: String(params.action_id), body: await request.json() });
        await gate;
        return HttpResponse.json(
          params.action_id === "fix"
            ? { result: { kind: "prompt_session", input_id: "in_1" } }
            : { result: { kind: "tool", tool_call: { status: "completed" } } }
        );
      }
    ),
  ];
}

function renderRow() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(
    sessionDetailOptions(WORKSPACE_ID, SESSION_ID).queryKey,
    primarySessionFixture
  );
  render(
    <QueryClientProvider client={client}>
      <UIProvider reducedMotion="never" skipAnimations>
        <SessionRuntimeRenderProvider sessionId={SESSION_ID} workspaceId={WORKSPACE_ID}>
          <ComponentBlockRow part={part} />
        </SessionRuntimeRenderProvider>
      </UIProvider>
    </QueryClientProvider>
  );
}

describe("ComponentBlockRow actions", () => {
  beforeEach(() => {
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => handlers)
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  // UT-040
  it("Should post a tool action once for two quick presses and stay pending until it resolves", async () => {
    const calls: ActionCall[] = [];
    let release = () => {};
    const gate = new Promise<void>(resolve => {
      release = resolve;
    });
    handlers = actionHandlers(calls, gate);
    renderRow();

    const assign = await screen.findByRole("button", { name: /Assign to me/ });
    fireEvent.click(assign);
    fireEvent.click(assign);

    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0]).toEqual({ actionId: "assign", body: {} });
    expect(assign).toHaveAttribute("aria-busy", "true");

    release();
    await waitFor(() => expect(assign).not.toHaveAttribute("aria-busy"));
    expect(calls).toHaveLength(1);
  });

  // UT-039
  it("Should show the exact message, send nothing on Cancel, and post once on Send", async () => {
    const user = userEvent.setup();
    const calls: ActionCall[] = [];
    handlers = actionHandlers(calls);
    renderRow();

    await user.click(await screen.findByRole("button", { name: /Ask agent to fix/ }));
    expect(await screen.findByTestId("send-to-session-message")).toHaveTextContent(MESSAGE);
    expect(
      screen.getByText("From the Fixture issue card. CompozyOS sends it as you.")
    ).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByTestId("send-to-session-message")).toBeNull());
    expect(calls).toHaveLength(0);

    await user.click(screen.getByRole("button", { name: /Ask agent to fix/ }));
    await user.click(await screen.findByTestId("send-to-session-confirm"));
    await waitFor(() => expect(screen.queryByTestId("send-to-session-message")).toBeNull());
    expect(calls).toEqual([{ actionId: "fix", body: {} }]);
  });
});
