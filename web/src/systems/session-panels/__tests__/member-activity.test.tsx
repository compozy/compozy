// Invariant: only the admitted member's recent public activity can be investigated.
// Exercise the real panel projection, query lifetime, filters and keyboard interaction.
// Only the transcript request is replaced at the I/O boundary.
import { UIProvider } from "@compozy/ui";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { ProfilePinContext } from "@/systems/profiles/lib/profile-pin-context";
import { SessionApiError } from "@/systems/session/adapters/session-api-errors";
import { fetchSessionTranscript } from "@/systems/session/adapters/session-transcript-api";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import type {
  NormalizedSessionTranscriptResponse,
  SessionMessage,
  SessionPayload,
} from "@/systems/session/types";

import { MemberActivity } from "../components/overview/member-activity";
import { PanelBlockHostContext, type PanelBlockHost } from "../contexts/panel-block-context";
import { createPanelActionStore } from "../stores/panel-action-store";

vi.mock("@/systems/session/adapters/session-transcript-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-transcript-api")>()),
  fetchSessionTranscript: vi.fn(),
}));

const read = vi.mocked(fetchSessionTranscript);
const member: SessionPayload = {
  ...primarySessionFixture,
  id: "sess-ledger",
  workspace_id: "ws-pix",
  profile_name: "default",
  state: "active",
};

function transcript(...messages: SessionMessage[]): NormalizedSessionTranscriptResponse {
  return {
    entries: messages.map((message, i) => ({ message, sequence: i + 1, start_sequence: i + 1 })),
    max_sequence: messages.length,
    epoch: 1,
    generation: 1,
    has_older: false,
    limit: 24,
  };
}

function reply(text: string): SessionMessage {
  return { id: text, role: "assistant", parts: [{ type: "text", text }] };
}

function renderActivity(initial = member) {
  const client = new QueryClient();
  const host: PanelBlockHost = {
    extensionName: "swarm",
    workspaceId: "ws-pix",
    headerCondensed: false,
    actions: createPanelActionStore(),
    renderBlocks: () => null,
    runAction: async () => true,
  };
  function view(session: SessionPayload, computer = "local", profile = "default") {
    return (
      <QueryClientProvider client={client}>
        <ComputerScopeContext value={computer}>
          <ProfilePinContext value={profile}>
            <UIProvider skipAnimations>
              <PanelBlockHostContext value={host}>
                <MemberActivity session={session} />
              </PanelBlockHostContext>
            </UIProvider>
          </ProfilePinContext>
        </ComputerScopeContext>
      </QueryClientProvider>
    );
  }
  const result = render(view(initial));
  return {
    close: result.unmount,
    select: (session: SessionPayload, computer?: string, profile?: string) =>
      result.rerender(view(session, computer, profile)),
  };
}

beforeEach(() => {
  read.mockReset();
});

describe("member activity", () => {
  it("Should isolate a failed call, restore its surrounding replies by keyboard and keep private fields hidden", async () => {
    const user = userEvent.setup();
    read.mockResolvedValue(
      transcript({
        id: "turn",
        role: "assistant",
        parts: [
          { type: "text", text: "Checking receipts" },
          { type: "reasoning", text: "private reasoning" },
          {
            type: "tool-Read",
            toolCallId: "read",
            state: "output-available",
            input: { path: "private path" },
            output: "private output",
          },
          {
            type: "tool-Bash",
            toolCallId: "verify",
            state: "output-error",
            input: { command: "private command" },
            errorText: "private failure",
          },
          { type: "text", text: "One mismatch" },
        ],
      })
    );
    renderActivity();
    expect(await screen.findByText("Checking receipts")).toBeVisible();
    expect(screen.getByText("Completed")).toBeVisible();
    expect(screen.getByText("Failed")).toBeVisible();
    expect(screen.queryByText(/private/)).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Tools" }));
    expect(screen.queryByText("One mismatch")).not.toBeInTheDocument();
    expect(screen.getByText("Read")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Errors" }));
    expect(screen.queryByText("Read")).not.toBeInTheDocument();
    expect(screen.getByText("Bash")).toBeVisible();
    const group = screen.getByRole("button", { name: /1 tool call/ });
    const calls = screen.getByRole("list", { name: "Tool calls" });
    expect(group).toHaveAttribute("aria-controls", calls.id);
    await user.click(group);
    expect(screen.getByText("Failed")).not.toBeVisible();
    await user.tab();
    expect(screen.getByRole("button", { name: "Show context" })).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(screen.getByRole("button", { name: "All" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByText("One mismatch")).toBeVisible();
    const toggle = screen.getByRole("button", { name: /2 tool calls/ });
    expect(document.activeElement).toContainElement(toggle);
    expect(toggle.closest("li")).toHaveFocus();
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText("Bash")).toBeVisible();
    await user.click(toggle);
    expect(screen.getByText("Failed")).not.toBeVisible();
    await user.keyboard("{Enter}");
    expect(screen.getByText("Failed")).toBeVisible();
  });

  it("Should restore a session error between the original input and reply with its timestamp", async () => {
    const user = userEvent.setup();
    const timestamp = "2026-12-11T21:42:00Z";
    read.mockResolvedValue(
      transcript(
        { id: "input", role: "user", parts: [{ type: "text", text: "Reconcile the journal" }] },
        {
          id: "diagnostic",
          role: "assistant",
          parts: [
            {
              type: "data-compozy-event",
              data: { type: "error", timestamp, error: "private diagnostic" },
            },
          ],
        },
        reply("Retrying reconciliation")
      )
    );
    renderActivity();
    const history = within(await screen.findByRole("list", { name: "Activity history" }));
    await user.click(screen.getByRole("button", { name: "Errors" }));
    expect(history.getAllByRole("listitem")).toHaveLength(1);
    await user.click(history.getByRole("button", { name: "Show context" }));
    const entries = history.getAllByRole("listitem");
    expect(entries).toHaveLength(3);
    expect(entries[0]).toHaveTextContent("Reconcile the journal");
    expect(entries[1]).toHaveFocus();
    expect(entries[1]).toHaveTextContent("Session error");
    expect(within(entries[1]).getByRole("time")).toHaveAttribute("datetime", timestamp);
    expect(entries[2]).toHaveTextContent("Retrying reconciliation");
    expect(history.queryByText(/private/)).not.toBeInTheDocument();
  });

  it("Should separate a stopped turn from a tool failure reported inside a successful response", async () => {
    const user = userEvent.setup();
    read.mockResolvedValue(
      transcript(
        {
          id: "turn-a",
          role: "assistant",
          parts: [
            {
              type: "tool-Read",
              toolCallId: "read",
              state: "input-available",
              input: { path: "private path" },
            },
            {
              type: "tool-Bash",
              toolCallId: "run",
              state: "output-available",
              input: {},
              output: { error: "private provider detail" },
            },
          ],
        },
        {
          id: "receipt",
          role: "assistant",
          parts: [
            { type: "data-compozy-event", data: { type: "session_stopped", turn_id: "turn-a" } },
          ],
        },
        {
          id: "turn-b",
          role: "assistant",
          parts: [
            {
              type: "tool-Grep",
              toolCallId: "search",
              state: "input-available",
              input: { pattern: "private input" },
            },
          ],
        }
      )
    );
    renderActivity();
    await user.click(await screen.findByRole("button", { name: "Tools" }));
    expect(screen.getByText("Interrupted")).toBeVisible();
    expect(screen.getByText("Running")).toBeVisible();
    expect(screen.getByText("Failed")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Errors" }));
    expect(screen.getByText("Bash")).toBeVisible();
    expect(screen.queryByText(/Interrupted|Running|private/)).not.toBeInTheDocument();
  });

  it("Should exclude entries older than the bounded tail and clear the preview when profile access changes", async () => {
    read.mockResolvedValue(
      transcript(...Array.from({ length: 25 }, (_, i) => reply(`Message ${i}`)))
    );
    const view = renderActivity();
    expect(await screen.findByText("Message 24")).toBeVisible();
    expect(screen.queryByText("Message 0")).not.toBeInTheDocument();
    expect(read).toHaveBeenCalledWith(
      "ws-pix",
      "sess-ledger",
      { limit: 24 },
      expect.any(AbortSignal),
      "local"
    );
    view.select(member, "local", "another");
    expect(screen.queryByText("Message 24")).not.toBeInTheDocument();
    expect(screen.getByText("Activity unavailable")).toBeVisible();
    expect(read).toHaveBeenCalledTimes(1);
  });

  it("Should never fall back to another workspace or computer", () => {
    const view = renderActivity({ ...member, workspace_id: " " });
    view.select({ ...member, workspace_id: "ws-other" });
    view.select({ ...member, computerId: "remote-a" });
    expect(screen.getByText("Activity unavailable")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Refresh activity" })).not.toBeInTheDocument();
    expect(read).not.toHaveBeenCalled();
  });

  it("Should abort remote reads on member switch and close, without retaining the local preview", async () => {
    read
      .mockResolvedValueOnce(transcript(reply("Local reply")))
      .mockImplementation(() => new Promise(() => {}));
    const view = renderActivity();
    expect(await screen.findByText("Local reply")).toBeVisible();
    const remote = { ...member, computerId: "remote-a" };
    view.select(remote, "remote-a");
    expect(screen.queryByText("Local reply")).not.toBeInTheDocument();
    await waitFor(() =>
      expect(read).toHaveBeenLastCalledWith(
        "ws-pix",
        member.id,
        { limit: 24 },
        expect.any(AbortSignal),
        "remote-a"
      )
    );
    const first = read.mock.calls.at(-1)?.[3];
    view.select({ ...remote, id: "sess-qa" }, "remote-a");
    await waitFor(() => expect(first?.aborted).toBe(true));
    const second = read.mock.calls.at(-1)?.[3];
    expect(second?.aborted).toBe(false);
    view.close();
    await waitFor(() => expect(second?.aborted).toBe(true));
  });

  it("Should retry a transient read but remove stale text and controls after access is revoked", async () => {
    const user = userEvent.setup();
    read
      .mockRejectedValueOnce(new Error("private network error"))
      .mockResolvedValueOnce(transcript(reply("Retry succeeded")))
      .mockRejectedValueOnce(new SessionApiError("private refusal", 403));
    renderActivity();
    await user.click(await screen.findByRole("button", { name: "Retry" }));
    expect(await screen.findByText("Retry succeeded")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Refresh activity" }));
    expect(await screen.findByText("Activity unavailable")).toBeVisible();
    expect(screen.queryByText(/Retry succeeded|private/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
  });
});
