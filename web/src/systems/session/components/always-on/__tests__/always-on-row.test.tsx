import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { UIProvider } from "@compozy/ui";

import type { AgentInstancePayload } from "@/systems/agent";
import { agentInstanceFixture } from "@/systems/agent/mocks";

import { AGENT_MOVE_NAME, AGENT_MOVE_PREPARED } from "../../../mocks/agent-move-fixtures";
import { AlwaysOnRow } from "../always-on-row";

const { mockNavigate, mockApi, mockLineage, mockOwner, mockSessionRead } = vi.hoisted(() => ({
  mockNavigate: vi.fn(),
  mockApi: {
    ensureMain: vi.fn(),
    pause: vi.fn(),
    resume: vi.fn(),
    seen: vi.fn(),
    archive: vi.fn(),
    check: vi.fn(),
  },
  mockLineage: new Map<
    string,
    { kind?: string; parent_session_id?: string; root_session_id?: string }
  >(),
  // The daemon-named thread main per session; a session without an entry models an older daemon.
  mockOwner: new Map<string, string>(),
  mockSessionRead: vi.fn<(id: string) => void>(),
}));

vi.mock("../../../hooks/use-sessions", async importOriginal => ({
  ...(await importOriginal<typeof import("../../../hooks/use-sessions")>()),
  useSessionLineage: (id: string, enabled: boolean) =>
    enabled && mockLineage.has(id)
      ? {
          id,
          lineage: mockLineage.get(id),
          instance_thread_main_session_id: mockOwner.get(id),
        }
      : undefined,
}));

// The thread walk loads each ancestor through the scoped detail read.
vi.mock("../../../adapters/session-owner-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../../adapters/session-owner-api")>()),
  fetchSessionById: async (id: string) => {
    mockSessionRead(id);
    if (!mockLineage.has(id)) throw new Error(`no session ${id}`);
    return { id, lineage: mockLineage.get(id) };
  },
}));

vi.mock("@/systems/agent/adapters/agent-instance-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent/adapters/agent-instance-api")>()),
  markAgentInstanceSeen: mockApi.seen,
  ensureAgentInstanceMain: mockApi.ensureMain,
  pauseAgentInstance: mockApi.pause,
  resumeAgentInstance: mockApi.resume,
  archiveAgentInstance: mockApi.archive,
  runAgentInstanceCheck: mockApi.check,
}));

vi.mock("@/systems/computers", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/computers")>()),
  useComputers: () => ({
    computers: [
      { id: "cmp_remote", status: "connected", scopes: ["settings:write", "sessions:operate"] },
      { id: "cmp_read_only", status: "connected", scopes: [] },
    ],
    localView: { platform: "macos_arm64", iconKind: "apple" },
  }),
}));

vi.mock("@tanstack/react-router", async importOriginal => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useNavigate: () => mockNavigate,
}));

function wrap(children: ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return (
    <QueryClientProvider client={client}>
      <UIProvider reducedMotion="never" skipAnimations>
        {children}
      </UIProvider>
    </QueryClientProvider>
  );
}

function renderRow(
  instances: readonly AgentInstancePayload[],
  props: Partial<Parameters<typeof AlwaysOnRow>[0]> = {}
) {
  const onOpenSession = vi.fn();
  render(wrap(<AlwaysOnRow instances={instances} onOpenSession={onOpenSession} {...props} />));
  return { onOpenSession };
}

/** The dialog of a move loads on demand, and a loaded runner can be slow to give it. */
const CHUNK = { timeout: 10_000 };

const seatNames = () =>
  within(screen.getByRole("toolbar", { name: "Always-on agents" }))
    .getAllByRole("button")
    .map(button => button.getAttribute("aria-label"));

// #2471 US-005: the avatar strip restored from before #2352 (UT-040..UT-043).
describe("AlwaysOnRow", () => {
  beforeEach(() => {
    mockNavigate.mockReset();
    mockLineage.clear();
    mockOwner.clear();
    mockSessionRead.mockReset();
    for (const call of Object.values(mockApi)) call.mockReset();
  });

  it("Should explicitly mark attention seen from the avatar hover card", async () => {
    const user = userEvent.setup();
    const instance = agentInstanceFixture({ needs_attention: true, attention_dismissible: true });
    mockApi.seen.mockResolvedValue(undefined);
    renderRow([instance]);
    await user.hover(screen.getByTestId(`always-on-seat-${instance.id}`));
    await user.click(await screen.findByRole("button", { name: "Mark seen" }));
    await waitFor(() => expect(mockApi.seen).toHaveBeenCalledExactlyOnceWith(instance));
  });

  it("Should keep live requests actionable instead of offering mark as seen", async () => {
    const user = userEvent.setup();
    const instance = agentInstanceFixture({ needs_attention: true, attention_dismissible: false });
    renderRow([instance]);
    await user.pointer({
      keys: "[MouseRight]",
      target: screen.getByTestId(`always-on-seat-${instance.id}`),
    });
    expect(await screen.findByRole("menuitem", { name: "Archive" })).toBeVisible();
    expect(screen.queryByRole("menuitem", { name: "Mark seen" })).toBeNull();
  });

  it("Should offer mark as seen in the avatar context menu", async () => {
    const user = userEvent.setup();
    const instance = agentInstanceFixture({ needs_attention: true, attention_dismissible: true });
    mockApi.seen.mockResolvedValue(undefined);
    renderRow([instance]);
    await user.pointer({
      keys: "[MouseRight]",
      target: screen.getByTestId(`always-on-seat-${instance.id}`),
    });
    await user.click(await screen.findByRole("menuitem", { name: "Mark seen" }));
    await waitFor(() => expect(mockApi.seen).toHaveBeenCalledExactlyOnceWith(instance));
  });

  it("UT-043: Should open the remote conversation and archive the instance on its own computer", async () => {
    const user = userEvent.setup();
    const instance = agentInstanceFixture();
    const { onOpenSession } = renderRow([instance], { computerId: "cmp_remote" });
    const seat = screen.getByTestId(`always-on-seat-${instance.id}`);
    await user.click(seat);
    expect(onOpenSession).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({
        id: instance.main_session_id,
        computerId: "cmp_remote",
      })
    );

    await user.pointer({ keys: "[MouseRight]", target: seat });
    expect(screen.queryByRole("menuitem", { name: "Open agent" })).toBeNull();
    await user.click(await screen.findByRole("menuitem", { name: "Archive" }));
    await waitFor(() =>
      expect(mockApi.archive).toHaveBeenCalledExactlyOnceWith(instance, "cmp_remote")
    );
  });

  it("Should render nothing with no instances", () => {
    renderRow([]);
    expect(screen.queryByTestId("always-on-row")).toBeNull();
  });

  it("Should seat whoever needs you first", () => {
    renderRow([
      agentInstanceFixture({ id: "a", label: "Idle" }),
      agentInstanceFixture({ id: "b", label: "Paused", state: "paused", pause_reason: "manual" }),
      agentInstanceFixture({ id: "c", label: "Busy", activity: "working" }),
      agentInstanceFixture({ id: "d", label: "Waiting", needs_attention: true }),
    ]);

    expect(seatNames()).toEqual([
      "Waiting · compozy · Needs you",
      "Busy · compozy · Working",
      "Idle · compozy · Idle",
      "Paused · compozy · Paused",
    ]);
  });

  it("UT-041: Should move the rest into +N and open the whole crew by state", async () => {
    const user = userEvent.setup();
    const crew = Array.from({ length: 8 }, (_, index) =>
      agentInstanceFixture({ id: `i-${index}`, label: `Agent ${index}` })
    );
    renderRow(crew, { limit: 3, scopeName: "compozy" });

    await user.click(screen.getByRole("button", { name: "Show all 8 agents in compozy" }));

    // The visible title names the dialog.
    expect(await screen.findByRole("dialog", { name: "8 agents in compozy" })).toBeVisible();
    expect(screen.getByText("8 resting")).toBeInTheDocument();
    await user.type(screen.getByRole("searchbox", { name: "Find an agent" }), "Agent 5");
    expect(screen.getByRole("button", { name: /Agent 5/ })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Agent 4/ })).toBeNull();
  });

  it("Should resume every agent the brake paused, once two or more did [UT-080]", async () => {
    const user = userEvent.setup();
    const crew = Array.from({ length: 5 }, (_, index) =>
      agentInstanceFixture({
        id: `i-${index}`,
        label: `Agent ${index}`,
        ...(index < 2 ? { state: "paused", pause_reason: "unattended" } : {}),
        ...(index === 2 ? { state: "paused", pause_reason: "manual" } : {}),
      })
    );
    mockApi.resume.mockResolvedValue(undefined);
    renderRow(crew, { limit: 3, scopeName: "compozy" });

    await user.click(screen.getByRole("button", { name: "Show all 5 agents in compozy" }));
    await user.click(screen.getByRole("button", { name: "Resume all" }));

    await waitFor(() => expect(mockApi.resume).toHaveBeenCalledTimes(2));
    expect(mockApi.resume.mock.calls.map(call => (call[0] as AgentInstancePayload).id)).toEqual([
      "i-0",
      "i-1",
    ]);
  });

  it("Should say which agents didn't resume when the cap refuses some [UT-080]", async () => {
    const user = userEvent.setup();
    const crew = Array.from({ length: 5 }, (_, index) =>
      agentInstanceFixture({
        id: `i-${index}`,
        label: `Agent ${index}`,
        ...(index < 3 ? { state: "paused", pause_reason: "unattended" } : {}),
      })
    );
    const cap =
      "You have 10 active always-on agents. Pause one or raise `agents.always_on.max_active_instances`.";
    mockApi.resume.mockImplementation(async (instance: AgentInstancePayload) => {
      if (instance.id !== "i-0") throw new Error(cap);
    });
    renderRow(crew, { limit: 3, scopeName: "compozy" });

    await user.click(screen.getByRole("button", { name: "Show all 5 agents in compozy" }));
    await user.click(screen.getByRole("button", { name: "Resume all" }));

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(
      `Agent 1 and Agent 2 didn't resume. ${cap.replaceAll("`", "")}`
    );
    // The config key reads as code, never with literal backticks.
    expect(within(alert).getByText("agents.always_on.max_active_instances").tagName).toBe("CODE");
    expect(mockApi.resume).toHaveBeenCalledTimes(3);
  });

  it("Should drop an agent from the Resume all error once it resumes elsewhere [DFE2-4]", async () => {
    const user = userEvent.setup();
    const crew = Array.from({ length: 5 }, (_, index) =>
      agentInstanceFixture({
        id: `i-${index}`,
        label: `Agent ${index}`,
        ...(index < 3 ? { state: "paused", pause_reason: "unattended" } : {}),
      })
    );
    mockApi.resume.mockImplementation(async (instance: AgentInstancePayload) => {
      if (instance.id !== "i-0") throw new Error("At the cap.");
    });
    const view = (instances: readonly AgentInstancePayload[]) =>
      wrap(
        <AlwaysOnRow instances={instances} limit={3} onOpenSession={vi.fn()} scopeName="compozy" />
      );
    const { rerender } = render(view(crew));

    await user.click(screen.getByRole("button", { name: "Show all 5 agents in compozy" }));
    await user.click(screen.getByRole("button", { name: "Resume all" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Agent 1 and Agent 2 didn't resume. At the cap."
    );

    const active = (id: string) => (instance: AgentInstancePayload) =>
      instance.id === id
        ? { ...instance, state: "active" as const, pause_reason: "" as const }
        : instance;
    const afterOne = crew.map(active("i-0")).map(active("i-1"));
    rerender(view(afterOne));
    expect(screen.getByRole("alert")).toHaveTextContent("Agent 2 didn't resume. At the cap.");

    rerender(view(afterOne.map(active("i-2"))));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("Should offer no Resume all for a single brake pause", async () => {
    const user = userEvent.setup();
    const crew = Array.from({ length: 5 }, (_, index) =>
      agentInstanceFixture({
        id: `i-${index}`,
        label: `Agent ${index}`,
        ...(index === 0 ? { state: "paused", pause_reason: "unattended" } : {}),
      })
    );
    renderRow(crew, { limit: 3, scopeName: "compozy" });

    await user.click(screen.getByRole("button", { name: "Show all 5 agents in compozy" }));

    expect(screen.queryByRole("button", { name: "Resume all" })).toBeNull();
  });

  it("Should say what wakes it next, and what waits while it's paused [UT-060]", async () => {
    const user = userEvent.setup();
    const sleeping = agentInstanceFixture({
      id: "a",
      next_wake: { kind: "pull_request", description: "Check CI on #1166" },
    });
    const paused = agentInstanceFixture({
      id: "b",
      label: "Paused",
      state: "paused",
      pause_reason: "unattended",
      unattended_turn_limit: 300,
      held_wakes: 2,
    });
    renderRow([sleeping, paused]);

    await user.hover(screen.getByTestId("always-on-seat-a"));
    expect(await screen.findByText("Wakes up next")).toBeInTheDocument();
    expect(screen.getByText("Check CI on #1166")).toBeInTheDocument();
    await user.unhover(screen.getByTestId("always-on-seat-a"));

    await user.hover(screen.getByTestId("always-on-seat-b"));
    expect(await screen.findByText("Paused after 300 steps without you.")).toBeInTheDocument();
    expect(screen.getByText("2 things are waiting for you to resume")).toBeInTheDocument();
  });

  it("UT-040: Should open the main session on click and mark the open one", async () => {
    const user = userEvent.setup();
    const instance = agentInstanceFixture();
    const { onOpenSession } = renderRow([instance], { currentSessionId: "sess-main-triage" });

    const seat = screen.getByTestId(`always-on-seat-${instance.id}`);
    expect(seat).toHaveAttribute("aria-current", "page");
    await user.click(seat);

    expect(onOpenSession).toHaveBeenCalledWith({
      id: "sess-main-triage",
      agent_name: "triage",
      workspace_id: "ws-compozy",
    });
  });

  // Without the daemon-named main (an older daemon) the strip walks the parent chain.
  it("Should mark the agent's seat and row while its side chat or a child under it is open", async () => {
    const triage = agentInstanceFixture();
    const review = agentInstanceFixture({
      id: "ainst-review",
      label: "Review",
      main_session_id: "sess-main-review",
    });
    mockLineage.set("sess-side", { kind: "side", parent_session_id: "sess-main-triage" });
    // Membership follows the parent chain, not the lineage root (#2471 BUG-2).
    mockLineage.set("sess-grandchild", {
      kind: "spawn",
      parent_session_id: "sess-side",
      root_session_id: "sess-main-review",
    });

    const { unmount } = render(
      wrap(
        <AlwaysOnRow
          currentSessionId="sess-side"
          instances={[triage, review]}
          onOpenSession={vi.fn()}
        />
      )
    );
    await waitFor(() =>
      expect(screen.getByTestId(`always-on-seat-${triage.id}`)).toHaveAttribute(
        "aria-current",
        "page"
      )
    );
    expect(screen.getByTestId(`always-on-seat-${review.id}`)).not.toHaveAttribute("aria-current");
    expect(screen.getByTestId("always-on-row")).toHaveAttribute("data-current", "true");
    unmount();

    renderRow([triage, review], { currentSessionId: "sess-grandchild" });
    await waitFor(() =>
      expect(screen.getByTestId(`always-on-seat-${triage.id}`)).toHaveAttribute(
        "aria-current",
        "page"
      )
    );
    expect(mockSessionRead).toHaveBeenCalledWith("sess-side");
    expect(screen.getByTestId(`always-on-seat-${review.id}`)).not.toHaveAttribute("aria-current");
  });

  it("Should mark the agent the daemon names without reading any ancestor [R14]", async () => {
    const triage = agentInstanceFixture();
    const review = agentInstanceFixture({
      id: "ainst-review",
      label: "Review",
      main_session_id: "sess-main-review",
    });
    // Past a deleted continuation the parent has no detail to read; only the daemon places it.
    mockLineage.set("sess-after-gone", { kind: "continue", parent_session_id: "sess-gone" });
    mockOwner.set("sess-after-gone", "sess-main-review");
    renderRow([triage, review], { currentSessionId: "sess-after-gone" });

    await waitFor(() =>
      expect(screen.getByTestId(`always-on-seat-${review.id}`)).toHaveAttribute(
        "aria-current",
        "page"
      )
    );
    expect(screen.getByTestId(`always-on-seat-${triage.id}`)).not.toHaveAttribute("aria-current");
    expect(mockSessionRead).not.toHaveBeenCalled();
  });

  it("Should leave the row unmarked when the daemon names no thread, without walking [R14]", async () => {
    const instance = agentInstanceFixture();
    // The client walk would read sess-side and claim this child; the daemon's membership wins.
    mockLineage.set("sess-side", { kind: "side", parent_session_id: "sess-main-triage" });
    mockLineage.set("sess-child", { kind: "spawn", parent_session_id: "sess-side" });
    mockOwner.set("sess-child", "");
    renderRow([instance], { currentSessionId: "sess-child" });

    await waitFor(() => expect(screen.getByTestId("always-on-row")).toBeInTheDocument());
    expect(screen.getByTestId(`always-on-seat-${instance.id}`)).not.toHaveAttribute("aria-current");
    expect(screen.getByTestId("always-on-row")).not.toHaveAttribute("data-current");
    expect(mockSessionRead).not.toHaveBeenCalled();
  });

  it("Should leave the row unmarked for a child of an operator fork of the main [BUG-2]", async () => {
    const instance = agentInstanceFixture();
    mockLineage.set("sess-fork", {
      kind: "fork",
      parent_session_id: "sess-main-triage",
      root_session_id: "sess-main-triage",
    });
    mockLineage.set("sess-fork-child", {
      kind: "spawn",
      parent_session_id: "sess-fork",
      root_session_id: "sess-main-triage",
    });
    renderRow([instance], { currentSessionId: "sess-fork-child" });

    // The walk settles once it has read the fork, which ends the thread.
    await waitFor(() => expect(mockSessionRead).toHaveBeenCalledWith("sess-fork"));
    await waitFor(() =>
      expect(screen.getByTestId(`always-on-seat-${instance.id}`)).not.toHaveAttribute(
        "aria-current"
      )
    );
    expect(screen.getByTestId("always-on-row")).not.toHaveAttribute("data-current");
  });

  it("Should leave the row unmarked for a session no agent owns", async () => {
    const instance = agentInstanceFixture();
    mockLineage.set("sess-other", { parent_session_id: "sess-someone" });
    renderRow([instance], { currentSessionId: "sess-other" });

    // The walk settles once its missing ancestor read fails.
    await waitFor(() => expect(mockSessionRead).toHaveBeenCalledWith("sess-someone"));
    await waitFor(() =>
      expect(screen.getByTestId(`always-on-seat-${instance.id}`)).not.toHaveAttribute(
        "aria-current"
      )
    );
    expect(screen.getByTestId("always-on-row")).not.toHaveAttribute("data-current");
  });

  it("UT-041: Should mark +N and the crew item when the open agent sits past the seats", async () => {
    const user = userEvent.setup();
    const crew = Array.from({ length: 5 }, (_, index) =>
      agentInstanceFixture({
        id: `i-${index}`,
        label: `Agent ${index}`,
        main_session_id: `sess-main-${index}`,
      })
    );
    renderRow(crew, { currentSessionId: "sess-main-4", limit: 3, scopeName: "compozy" });

    const trigger = screen.getByRole("button", { name: "Show all 5 agents in compozy" });
    expect(trigger).toHaveAttribute("data-current", "true");
    await user.click(trigger);

    expect(screen.getByRole("button", { name: /Agent 4/ })).toHaveAttribute("aria-current", "page");
    expect(screen.getByRole("button", { name: /Agent 3/ })).not.toHaveAttribute("aria-current");
  });

  it("Should leave +N unmarked when the open agent already has a seat", () => {
    const crew = Array.from({ length: 5 }, (_, index) =>
      agentInstanceFixture({
        id: `i-${index}`,
        label: `Agent ${index}`,
        main_session_id: `sess-main-${index}`,
      })
    );
    renderRow(crew, { currentSessionId: "sess-main-0", limit: 3, scopeName: "compozy" });

    expect(screen.getByTestId("always-on-seat-i-0")).toHaveAttribute("aria-current", "page");
    expect(screen.getByTestId("always-on-crew")).not.toHaveAttribute("data-current");
  });

  it("UT-042: Should create the main session again when it was lost", async () => {
    const user = userEvent.setup();
    const instance = agentInstanceFixture({ main_session_id: "" });
    mockApi.ensureMain.mockResolvedValue({ ...instance, main_session_id: "sess-rebuilt" });
    const { onOpenSession } = renderRow([instance]);

    await user.click(screen.getByTestId(`always-on-seat-${instance.id}`));

    await waitFor(() =>
      expect(onOpenSession).toHaveBeenCalledWith(expect.objectContaining({ id: "sess-rebuilt" }))
    );
  });

  it("UT-043: Should open the move, and not a main session, for a copy that a move holds", async () => {
    const user = userEvent.setup();
    const held = agentInstanceFixture({
      id: AGENT_MOVE_PREPARED.instance_id,
      label: AGENT_MOVE_NAME,
      state: "paused",
      pause_reason: "arriving",
      move_id: AGENT_MOVE_PREPARED.move_id,
      main_session_id: "",
    });
    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const { pathname } = new URL(input instanceof Request ? input.url : String(input));
      return pathname === `/api/agent-instance-moves/${AGENT_MOVE_PREPARED.move_id}`
        ? Response.json(AGENT_MOVE_PREPARED)
        : Response.json({ code: "not_found", error: "Not in this test." }, { status: 404 });
    });
    try {
      const { onOpenSession } = renderRow([held]);
      const seat = screen.getByTestId(`always-on-seat-${held.id}`);
      await user.hover(seat);
      expect(await screen.findByRole("button", { name: "Show the move" })).toBeEnabled();
      await user.click(seat);

      expect(await screen.findByTestId("agent-move-restore", undefined, CHUNK)).toHaveTextContent(
        "Use this only if MacBook will not return."
      );
      expect(mockApi.ensureMain).not.toHaveBeenCalled();
      expect(onOpenSession).not.toHaveBeenCalled();
    } finally {
      fetchMock.mockRestore();
    }
  });

  it.each([
    ["definition_missing", "Paused because this agent's definition is gone. Its memory is kept."],
    ["definition_not_always_on", "Paused because this agent is no longer always-on."],
  ] as const)("Should disable Resume for %s, and say why", async (pauseReason, copy) => {
    const user = userEvent.setup();
    const instance = agentInstanceFixture({
      state: "paused",
      pause_reason: pauseReason,
    });
    renderRow([instance]);

    await user.pointer({
      keys: "[MouseRight]",
      target: screen.getByTestId(`always-on-seat-${instance.id}`),
    });

    expect(await screen.findByText(copy)).toBeInTheDocument();
    expect(screen.getByRole("menuitem", { name: "Resume" })).toHaveAttribute(
      "aria-disabled",
      "true"
    );
  });

  it("UT-043: Should open nothing on a remote computer without sessions:operate", async () => {
    const user = userEvent.setup();
    const instance = agentInstanceFixture({ main_session_id: "" });
    const { onOpenSession } = renderRow([instance], { computerId: "cmp_read_only" });

    await user.click(screen.getByTestId(`always-on-seat-${instance.id}`));

    expect(onOpenSession).not.toHaveBeenCalled();
    expect(mockApi.ensureMain).not.toHaveBeenCalled();
  });

  it("Should offer the Inline row's Check now verb [US-005 AC-6]", async () => {
    const user = userEvent.setup();
    const instance = agentInstanceFixture();
    mockApi.check.mockResolvedValue(undefined);
    renderRow([instance]);

    await user.pointer({
      keys: "[MouseRight]",
      target: screen.getByTestId(`always-on-seat-${instance.id}`),
    });
    await user.click(await screen.findByRole("menuitem", { name: "Check now" }));

    await waitFor(() => expect(mockApi.check.mock.calls[0]?.[0]).toBe(instance));
  });

  it("Should name the strip and its crew in Brazilian Portuguese", async () => {
    const previous = getLocalePreference();
    setLocalePreference("pt-BR");
    try {
      const crew = Array.from({ length: 4 }, (_, index) =>
        agentInstanceFixture({ id: `i-${index}`, label: `Agent ${index}` })
      );
      renderRow(crew, { limit: 2, scopeName: "compozy" });

      expect(screen.getByRole("toolbar", { name: "Agentes sempre ativos" })).toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: "Mostrar todos os 4 agentes em compozy" })
      ).toBeInTheDocument();
    } finally {
      setLocalePreference(previous);
    }
  });

  it("Should pause from the context menu", async () => {
    const user = userEvent.setup();
    const instance = agentInstanceFixture();
    mockApi.pause.mockResolvedValue({ ...instance, state: "paused" });
    renderRow([instance]);

    await user.pointer({
      keys: "[MouseRight]",
      target: screen.getByTestId(`always-on-seat-${instance.id}`),
    });
    await user.click(await screen.findByRole("menuitem", { name: "Pause" }));

    await waitFor(() => expect(mockApi.pause.mock.calls[0]?.[0]).toBe(instance));
  });

  it("Should open the agent and its Heartbeat page in the agent's own profile [#1183]", async () => {
    const user = userEvent.setup();
    const instance = agentInstanceFixture({ profile_id: "prof-ops", profile_name: "ops" });
    renderRow([instance]);
    const seat = screen.getByTestId(`always-on-seat-${instance.id}`);

    await user.pointer({ keys: "[MouseRight]", target: seat });
    await user.click(await screen.findByRole("menuitem", { name: "Open agent" }));
    await user.pointer({ keys: "[MouseRight]", target: seat });
    await user.click(await screen.findByRole("menuitem", { name: "Heartbeat" }));

    const search = { workspace: "ws-compozy", profile: "ops" };
    expect(mockNavigate).toHaveBeenNthCalledWith(1, {
      to: "/agents/$name",
      params: { name: "triage" },
      search,
    });
    expect(mockNavigate).toHaveBeenNthCalledWith(2, {
      to: "/agents/$name/$page",
      params: { name: "triage", page: "check-ins" },
      search,
    });
  });

  it("Should offer no agent page for an agent whose definition was deleted [#1340]", async () => {
    const user = userEvent.setup();
    const instance = agentInstanceFixture({ state: "paused", pause_reason: "definition_missing" });
    renderRow([instance]);

    await user.pointer({
      keys: "[MouseRight]",
      target: screen.getByTestId(`always-on-seat-${instance.id}`),
    });

    expect(await screen.findByRole("menuitem", { name: "Archive" })).toBeVisible();
    expect(screen.queryByRole("menuitem", { name: "Open agent" })).toBeNull();
    expect(screen.queryByRole("menuitem", { name: "Heartbeat" })).toBeNull();
  });
});
