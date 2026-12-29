// Invariant: a relayed ask is answered on the session that asked, and only a main session relays.
import { LocaleProvider } from "@compozy/i18n/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";

import type { AgentInstancePayload } from "@/systems/agent";
import { agentInstanceFixture } from "@/systems/agent/mocks";

import type { SessionPendingInteraction } from "../../../../types";
import { RelayedApprovalDock, RelayedWaitingMarker } from "../relayed-approvals";

const reads = vi.hoisted(() => ({
  instances: vi.fn(async () => [] as AgentInstancePayload[]),
  pending: vi.fn(async () => [] as SessionPendingInteraction[]),
  approve: vi.fn(async () => undefined),
  transcript: vi.fn(async (): Promise<unknown> => ({ entries: [] })),
}));

vi.mock("@/systems/agent/adapters/agent-instance-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent/adapters/agent-instance-api")>()),
  fetchAgentInstances: async () => ({ instances: await reads.instances(), capacity: {} }),
}));

vi.mock("../../../../adapters/session-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../../../adapters/session-api")>()),
  fetchSessionPendingWithDescendants: reads.pending,
  approveSession: reads.approve,
  fetchSessionTranscript: reads.transcript,
}));

vi.mock("../../../../hooks/use-sessions", async importOriginal => ({
  ...(await importOriginal<typeof import("../../../../hooks/use-sessions")>()),
  useSession: () => ({ data: { name: "Migrate tokens", agent_name: "code-engineer" } }),
}));

function wrapper({ children }: { children: ReactNode }) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return (
    <QueryClientProvider client={client}>
      <UIProvider reducedMotion="never" skipAnimations>
        {children}
      </UIProvider>
    </QueryClientProvider>
  );
}

function ask(overrides: Partial<SessionPendingInteraction>): SessionPendingInteraction {
  return {
    session_id: "sess-child",
    interaction_id: "int-1",
    kind: "permission",
    provider_request_id: "perm-1",
    title: "make migrate",
    decisions: ["allow-once", "reject-once"],
    action_complete: true,
    status: "pending",
    created_at: "2026-11-01T00:00:00Z",
    ...overrides,
  } as SessionPendingInteraction;
}

describe("Relayed approvals", () => {
  beforeEach(() => {
    reads.approve.mockClear();
    reads.transcript.mockReset().mockResolvedValue({ entries: [] });
    reads.instances.mockResolvedValue([agentInstanceFixture({ main_session_id: "sess-main" })]);
    reads.pending.mockResolvedValue([ask({})]);
  });

  it("Should answer on the original session and record the decision [US-023.AC-2]", async () => {
    render(<RelayedApprovalDock sessionId="sess-main" workspaceId="ws-1" />, { wrapper });

    expect(await screen.findByText(/In Migrate tokens/)).toBeInTheDocument();
    await userEvent.click(screen.getByTestId("permission-allow-once"));

    await waitFor(() => expect(reads.approve).toHaveBeenCalledOnce());
    expect(JSON.stringify(reads.approve.mock.calls[0])).toContain("sess-child");
    expect(JSON.stringify(reads.approve.mock.calls[0])).toContain("perm-1");
    expect(await screen.findByText(/You allowed/)).toBeInTheDocument();
  });

  it("Should show the place and the command of a relayed reach question", async () => {
    reads.pending.mockResolvedValue([
      ask({
        title: "code-engineer wants to work in session sess-9",
        tool_id: "compozy__terminal_exec",
        decisions: ["allow-once", "allow-session", "reject-always"],
        agent: "code-engineer",
        place: {
          label: "session sess-9",
          session_id: "sess-9",
          session_title: "Ship the checkout",
        },
        action: { command: "git", args: ["status"], risk: "ordinary" },
      }),
    ]);
    render(<RelayedApprovalDock sessionId="sess-main" workspaceId="ws-1" />, { wrapper });

    expect(await screen.findByTestId("permission-dock-title")).toHaveTextContent(
      "code-engineer wants to work in session Ship the checkout"
    );
    expect(screen.getByTestId("permission-dock")).toHaveTextContent("git status");
    expect(screen.getByTestId("permission-allow-session")).toBeInTheDocument();
  });

  /** One transcript page with the request `perm-1` of `turnId`. */
  const transcriptOf = (turnId: string, toolInput: Record<string, unknown>) => ({
    entries: [
      {
        message: {
          id: "message-1",
          role: "assistant",
          parts: [
            {
              type: "data-compozy-permission",
              data: {
                request_id: "perm-1",
                turn_id: turnId,
                title: "Bash",
                raw: {
                  tool_input: toolInput,
                  options: [{ decision: "allow-once" }, { decision: "reject-once" }],
                },
              },
            },
          ],
        },
      },
    ],
  });
  const hidden = {
    turn_id: "turn-2",
    action: { command: "make deploy" },
    action_complete: false,
    action_hidden_fields: ["env"],
  };

  it("Should only reject, by pointer and by key, while the ask hides a field", async () => {
    reads.pending.mockResolvedValue([ask(hidden)]);
    // The same request ID in an earlier turn is another request.
    reads.transcript.mockResolvedValue(transcriptOf("turn-1", { command: "ls" }));
    render(<RelayedApprovalDock sessionId="sess-main" workspaceId="ws-1" />, { wrapper });

    expect(await screen.findByTestId("permission-dock-incomplete")).toHaveTextContent("env");
    await waitFor(() => expect(reads.transcript).toHaveBeenCalled());
    expect(screen.queryByTestId("permission-allow-once")).toBeNull();
    await userEvent.keyboard("1");
    expect(reads.approve).not.toHaveBeenCalled();

    await userEvent.click(screen.getByTestId("permission-reject-once"));
    await waitFor(() => expect(reads.approve).toHaveBeenCalledOnce());
    expect(JSON.stringify(reads.approve.mock.calls[0])).toContain("reject-once");
  });

  it("Should allow after the transcript gives the hidden part of the same request", async () => {
    reads.pending.mockResolvedValue([ask(hidden)]);
    reads.transcript.mockResolvedValue(
      transcriptOf("turn-2", {
        command: "make deploy",
        env: { STAGE: "production", TOKEN: "[REDACTED]" },
      })
    );
    render(<RelayedApprovalDock sessionId="sess-main" workspaceId="ws-1" />, { wrapper });

    const parameters = await screen.findByTestId("approval-parameters");
    expect(parameters).toHaveTextContent(/env\.STAGE\s*production/);
    expect(parameters).toHaveTextContent(/env\.TOKEN\s*protected/);
    expect(screen.queryByTestId("permission-dock-incomplete")).toBeNull();
    await userEvent.click(screen.getByTestId("permission-allow-once"));
    await waitFor(() => expect(reads.approve).toHaveBeenCalledOnce());
  });

  it("Should keep the ask docked and show no receipt when the answer fails", async () => {
    reads.approve.mockRejectedValueOnce(new Error("expired"));
    render(<RelayedApprovalDock sessionId="sess-main" workspaceId="ws-1" />, { wrapper });

    await userEvent.click(await screen.findByTestId("permission-allow-once"));

    await waitFor(() => expect(reads.approve).toHaveBeenCalledOnce());
    await waitFor(() => expect(screen.getByTestId("permission-allow-once")).toBeEnabled());
    expect(screen.queryByText(/You allowed/)).toBeNull();
  });

  it.each([
    [
      "en",
      1,
      "One request is waiting for you, from a session Triage Lead started. Nothing moves until you answer.",
    ],
    [
      "en",
      2,
      "Two requests are waiting for you, from sessions Triage Lead started. Nothing moves until you answer.",
    ],
    [
      "pt-BR",
      1,
      "Uma solicitação está aguardando você, de uma sessão que Triage Lead iniciou. Nada avança até você responder.",
    ],
    [
      "pt-BR",
      2,
      "Duas solicitações estão aguardando você, de sessões que Triage Lead iniciou. Nada avança até você responder.",
    ],
  ] as const)("Should say in %s that %d asks wait", async (locale, count, sentence) => {
    reads.pending.mockResolvedValue(
      ["int-1", "int-2"].slice(0, count).map(id => ask({ interaction_id: id }))
    );
    const { container } = render(
      <LocaleProvider locale={locale}>
        <RelayedWaitingMarker sessionId="sess-main" workspaceId="ws-1" />
      </LocaleProvider>,
      { wrapper }
    );

    await waitFor(() => expect(container).toHaveTextContent(sentence));
  });

  it("Should leave this session's own asks to its own dock", async () => {
    reads.pending.mockResolvedValue([ask({ session_id: "sess-main" })]);
    render(<RelayedWaitingMarker sessionId="sess-main" workspaceId="ws-1" />, { wrapper });

    await waitFor(() => expect(reads.pending).toHaveBeenCalled());
    expect(screen.queryByText(/waiting for you/)).toBeNull();
  });

  it("Should not read descendants for a session that isn't a main session", async () => {
    render(<RelayedWaitingMarker sessionId="sess-other" workspaceId="ws-1" />, { wrapper });

    await waitFor(() => expect(reads.instances).toHaveBeenCalled());
    expect(reads.pending).not.toHaveBeenCalled();
  });
});
