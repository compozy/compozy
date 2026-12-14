import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import { userEvent } from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { expectFetchRequest, mockJsonResponse } from "@/test/fetch-test-utils";

import { deriveSourceSessionFixture } from "../../mocks/derive-fixtures";
import type { SessionCommandsResponse, SessionPayload } from "../../types";
import { SessionInspector } from "../session-inspector";

// The inspector mounts the surfaces roster beside the command catalog. These
// tests own the command catalog, so keep that background read out of fetch counts.
vi.mock("../../adapters/session-surface-api", () => ({
  fetchSessionSurfaces: vi.fn(async () => []),
  clearSessionSurface: vi.fn(),
}));

const session: SessionPayload = {
  ...deriveSourceSessionFixture,
  workspace_id: "ws_alpha",
  badge: "done",
  available_commands: [{ name: "compact", description: "Compact the conversation" }],
};

function catalog(commands: SessionCommandsResponse["commands"]): SessionCommandsResponse {
  return { commands, revision: "rev-0123456789abcdef" };
}

function renderInspector(commands: SessionCommandsResponse) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={queryClient}>
      <SessionInspector session={session} commands={commands} />
    </QueryClientProvider>
  );
}

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn());
  Object.defineProperty(window, "matchMedia", {
    writable: true,
    configurable: true,
    value: (query: string) => ({
      matches: query.includes("min-width"),
      media: query,
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: () => false,
    }),
  });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("SessionInspector commands", () => {
  it("lists the daemon catalog with lane, availability, reason, and revision", () => {
    renderInspector(
      catalog([
        {
          id: "builtin:worktree",
          canonical_token: "/worktree",
          display_name: "/worktree",
          description: "Create a worktree",
          lane: "builtin",
          source: { kind: "builtin", scope: "session" },
          placements: ["standalone"],
          available: false,
          unavailable_reason: "Wait for the current turn to finish.",
        },
        {
          id: "agent:compact",
          canonical_token: "/compact",
          display_name: "/compact",
          description: "Compact the conversation",
          lane: "agent",
          source: { kind: "acp", scope: "session" },
          placements: ["standalone"],
          available: true,
        },
      ])
    );

    expect(screen.getByTestId("session-inspector-command-/worktree")).toHaveTextContent(
      "Wait for the current turn to finish."
    );
    expect(screen.getByTestId("session-inspector-command-/compact")).toHaveTextContent(
      "Compact the conversation"
    );
    expect(screen.queryByRole("button", { name: "Run" })).toBeInTheDocument();
    expect(screen.getByTestId("session-inspector-commands")).toHaveTextContent(
      "Catalog revision rev-01234567"
    );
    expect(globalThis.fetch).not.toHaveBeenCalled();
  });

  it("runs an agent command and shows the accepted receipt", async () => {
    mockJsonResponse(
      {
        session_id: session.id,
        turn_id: "turn-9",
        kind: "agent_command",
        resolved_command: "compact",
        advertised: true,
        status: "accepted",
      },
      { status: 202 }
    );
    renderInspector(
      catalog([
        {
          id: "agent:compact",
          canonical_token: "/compact",
          display_name: "/compact",
          description: "Compact the conversation",
          lane: "agent",
          source: { kind: "acp", scope: "session" },
          placements: ["standalone"],
          available: true,
        },
      ])
    );

    await userEvent.setup().click(screen.getByRole("button", { name: "Run" }));

    await expectFetchRequest({
      body: { args: "", expected_catalog_revision: "rev-0123456789abcdef" },
      method: "POST",
      path: `/api/workspaces/ws_alpha/sessions/${session.id}/commands/compact/invoke`,
    });
    await waitFor(() =>
      expect(screen.getByTestId("session-command-receipt")).toHaveTextContent(
        "Accepted · turn turn-9"
      )
    );
  });

  it("states a daemon refusal without an optimistic receipt", async () => {
    mockJsonResponse(
      { code: "command_not_advertised", error: "session: command is not advertised" },
      { status: 409 }
    );
    renderInspector(
      catalog([
        {
          id: "agent:deploy",
          canonical_token: "/deploy",
          display_name: "/deploy",
          description: "Deploy",
          lane: "agent",
          source: { kind: "acp", scope: "session" },
          placements: ["standalone"],
          available: true,
        },
      ])
    );

    await userEvent.setup().click(screen.getByRole("button", { name: "Run" }));

    await waitFor(() =>
      expect(screen.getByTestId("session-command-error")).toHaveTextContent(
        "command is not advertised"
      )
    );
    expect(screen.queryByTestId("session-command-receipt")).not.toBeInTheDocument();
  });

  it("clears the previous receipt before a new attempt is refused", async () => {
    mockJsonResponse(
      {
        session_id: session.id,
        turn_id: "turn-9",
        kind: "agent_command",
        resolved_command: "compact",
        advertised: true,
        status: "accepted",
      },
      { status: 202 }
    );
    renderInspector(
      catalog([
        {
          id: "agent:compact",
          canonical_token: "/compact",
          display_name: "/compact",
          description: "Compact the conversation",
          lane: "agent",
          source: { kind: "acp", scope: "session" },
          placements: ["standalone"],
          available: true,
        },
      ])
    );

    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run" }));
    await waitFor(() =>
      expect(screen.getByTestId("session-command-receipt")).toHaveTextContent(
        "Accepted · turn turn-9"
      )
    );

    mockJsonResponse(
      { code: "command_not_advertised", error: "session: command is not advertised" },
      { status: 409 }
    );
    await user.click(screen.getByRole("button", { name: "Run" }));

    await waitFor(() =>
      expect(screen.getByTestId("session-command-error")).toHaveTextContent(
        "command is not advertised"
      )
    );
    expect(screen.queryByTestId("session-command-receipt")).not.toBeInTheDocument();
  });

  it("records each started command's own result", async () => {
    const responses = [
      new Response(
        JSON.stringify({
          session_id: session.id,
          turn_id: "turn-9",
          kind: "agent_command",
          resolved_command: "compact",
          advertised: true,
          status: "accepted",
        }),
        { status: 202, headers: { "Content-Type": "application/json" } }
      ),
      new Response(
        JSON.stringify({
          code: "command_not_advertised",
          error: "session: command is not advertised",
        }),
        { status: 409, headers: { "Content-Type": "application/json" } }
      ),
    ];
    vi.mocked(globalThis.fetch)
      .mockImplementationOnce(() => Promise.resolve(responses[0]!))
      .mockImplementationOnce(() => Promise.resolve(responses[1]!));
    renderInspector(
      catalog([
        {
          id: "agent:compact",
          canonical_token: "/compact",
          display_name: "/compact",
          description: "Compact the conversation",
          lane: "agent",
          source: { kind: "acp", scope: "session" },
          placements: ["standalone"],
          available: true,
        },
        {
          id: "agent:deploy",
          canonical_token: "/deploy",
          display_name: "/deploy",
          description: "Deploy",
          lane: "agent",
          source: { kind: "acp", scope: "session" },
          placements: ["standalone"],
          available: true,
        },
      ])
    );

    const user = userEvent.setup();
    await user.click(screen.getAllByRole("button", { name: "Run" })[0]!);
    await user.click(screen.getAllByRole("button", { name: "Run" })[1]!);

    await waitFor(() =>
      expect(screen.getByTestId("session-command-error")).toHaveTextContent(
        "command is not advertised"
      )
    );
    expect(screen.getByTestId("session-command-receipt")).toHaveTextContent(
      "Accepted · turn turn-9"
    );
  });

  it("offers a confirmed opt-in when the agent did not advertise the command", async () => {
    mockJsonResponse(
      { code: "command_not_advertised", error: "session: command is not advertised" },
      { status: 409 }
    );
    renderInspector(
      catalog([
        {
          id: "agent:deploy",
          canonical_token: "/deploy",
          display_name: "/deploy",
          description: "Deploy",
          lane: "agent",
          source: { kind: "acp", scope: "session" },
          placements: ["standalone"],
          available: true,
        },
      ])
    );

    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run" }));
    await waitFor(() =>
      expect(screen.getByTestId("session-command-send-anyway")).toBeInTheDocument()
    );

    mockJsonResponse(
      {
        session_id: session.id,
        turn_id: "turn-10",
        kind: "agent_command",
        resolved_command: "deploy",
        advertised: false,
        status: "accepted",
      },
      { status: 202 }
    );
    await user.click(screen.getByTestId("session-command-send-anyway"));
    expect(screen.getByTestId("session-command-unadvertised-dialog")).toHaveTextContent(
      "may not support it"
    );

    await user.click(screen.getByTestId("session-command-unadvertised-confirm"));

    await expectFetchRequest({
      body: {
        args: "",
        expected_catalog_revision: "rev-0123456789abcdef",
        allow_unadvertised: true,
      },
      callIndex: 1,
      method: "POST",
      path: `/api/workspaces/ws_alpha/sessions/${session.id}/commands/deploy/invoke`,
    });
    await waitFor(() =>
      expect(screen.getByTestId("session-command-receipt")).toHaveTextContent(
        "Sent (not advertised)"
      )
    );
  });

  it("reaches a command the catalog does not list and offers the confirmed opt-in", async () => {
    mockJsonResponse(
      { code: "command_not_advertised", error: "session: command is not advertised" },
      { status: 409 }
    );
    renderInspector(catalog([]));

    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Unlisted command name"), "deploy");
    await user.type(screen.getByLabelText("Unlisted command arguments"), "keep decisions");
    await user.click(screen.getByTestId("session-inspector-unlisted-run"));

    // A name the catalog does not list carries no revision: the daemon owns
    // the truth about what the agent announced.
    await expectFetchRequest({
      body: { args: "keep decisions" },
      method: "POST",
      path: `/api/workspaces/ws_alpha/sessions/${session.id}/commands/deploy/invoke`,
    });
    await waitFor(() =>
      expect(screen.getByTestId("session-inspector-unlisted-error")).toHaveTextContent(
        "command is not advertised"
      )
    );
    expect(screen.getByTestId("session-inspector-unlisted-send-anyway")).toBeInTheDocument();

    mockJsonResponse(
      {
        session_id: session.id,
        turn_id: "turn-11",
        kind: "agent_command",
        resolved_command: "deploy",
        advertised: false,
        status: "accepted",
      },
      { status: 202 }
    );
    await user.click(screen.getByTestId("session-inspector-unlisted-send-anyway"));
    expect(screen.getByTestId("session-command-unadvertised-dialog")).toHaveTextContent(
      "may not support it"
    );

    await user.click(screen.getByTestId("session-command-unadvertised-confirm"));

    await expectFetchRequest({
      body: { args: "keep decisions", allow_unadvertised: true },
      callIndex: 1,
      method: "POST",
      path: `/api/workspaces/ws_alpha/sessions/${session.id}/commands/deploy/invoke`,
    });
    await waitFor(() =>
      expect(screen.getByTestId("session-inspector-unlisted-receipt")).toHaveTextContent(
        "Sent (not advertised)"
      )
    );
  });

  it("keeps the catalog revision on a command the catalog lists", async () => {
    mockJsonResponse(
      {
        session_id: session.id,
        turn_id: "turn-9",
        kind: "agent_command",
        resolved_command: "compact",
        advertised: true,
        status: "accepted",
      },
      { status: 202 }
    );
    renderInspector(
      catalog([
        {
          id: "agent:compact",
          canonical_token: "/compact",
          display_name: "/compact",
          description: "Compact the conversation",
          lane: "agent",
          source: { kind: "acp", scope: "session" },
          placements: ["standalone"],
          available: true,
        },
      ])
    );

    await userEvent.setup().click(screen.getByRole("button", { name: "Run" }));

    await expectFetchRequest({
      body: { args: "", expected_catalog_revision: "rev-0123456789abcdef" },
      method: "POST",
      path: `/api/workspaces/ws_alpha/sessions/${session.id}/commands/compact/invoke`,
    });
  });
});
