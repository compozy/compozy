import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("../../adapters/subagent-api", () => ({ fetchSessionSubagents: vi.fn() }));

import { SessionApiError } from "../../adapters/session-api-errors";
import { fetchSessionSubagents } from "../../adapters/subagent-api";
import type { SubagentPayload } from "../../adapters/subagent-api";
import { sessionKeys } from "../../lib/query-keys";
import type { SubagentRoster } from "../../lib/subagent-roster";
import { useSubagentRosterControlPoll } from "../use-subagent-roster-control-poll";

// Suite: mid-prompt subagent roster control poll.
// Invariant: while a prompt POST streams (the session SSE is closed) the roster still reads the
// parent's live subagents; outside a prompt it never polls. Owning layer: session hooks (roster
// feed). Boundary OUT: the subagent list adapter. Canonical suite: this file (new hook).
const WORKSPACE = "ws-01";
const SESSION = "sess-parent";

function row(id: string, status: string): SubagentPayload {
  return {
    subagent_id: id,
    workspace_id: WORKSPACE,
    parent_session_id: SESSION,
    parent_turn_id: "turn-1",
    child_session_id: null,
    origin: "provider_native",
    provider_tool_call_id: "toolu",
    title: "Review the diff",
    role: "general",
    status,
    work_state: "working",
    runtime: { agent: "", provider: "claude", model: "", reasoning_effort: "", speed: "" },
    depth: 1,
    progress: "",
    result: null,
    result_preview: "",
    result_truncated: false,
    error: null,
    wait_timed_out: false,
    archived_at: null,
    delivery: "none",
    isolation: "shared",
    started_at: "2026-10-09T12:00:00Z",
    settled_at: null,
    created_at: "2026-10-09T12:00:00Z",
    updated_at: "2026-10-09T12:00:00Z",
  };
}

/** Isolates interval polling from query retries so terminal and transient failures are observable. */
function setup(enabled: boolean, intervalMs: number | false = 1_000) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);
  renderHook(
    () =>
      useSubagentRosterControlPoll({
        workspaceId: WORKSPACE,
        sessionId: SESSION,
        enabled,
        intervalMs,
      }),
    { wrapper }
  );
  return queryClient;
}

afterEach(() => vi.useRealTimers());

beforeEach(() => {
  vi.mocked(fetchSessionSubagents).mockReset();
});

describe("subagent roster control poll", () => {
  // Invariant: stopped history obtains authoritative child states without a live
  // stream or repeated polling. Owner: roster feed; canonical suite: this file.
  it("Should hydrate settled history once without interval polling", async () => {
    vi.useFakeTimers();
    vi.mocked(fetchSessionSubagents).mockResolvedValue({
      subagents: [row("sub-native", "completed")],
      next_cursor: null,
    });
    const queryClient = setup(true, false);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(50);
    });
    expect(
      queryClient
        .getQueryData<SubagentRoster>(sessionKeys.subagentRoster(WORKSPACE, SESSION))
        ?.rows.map(view => [view.id, view.status])
    ).toEqual([["sub-native", "completed"]]);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(30_000);
    });
    expect(fetchSessionSubagents).toHaveBeenCalledTimes(1);
    queryClient.clear();
  });
  it("Should feed the roster from the list route while a prompt streams", async () => {
    vi.mocked(fetchSessionSubagents).mockResolvedValue({
      subagents: [row("sub-native", "running")],
      next_cursor: null,
    });
    const queryClient = setup(true);
    await waitFor(() =>
      expect(
        queryClient
          .getQueryData<SubagentRoster>(sessionKeys.subagentRoster(WORKSPACE, SESSION))
          ?.rows.map(view => [view.id, view.status])
      ).toEqual([["sub-native", "running"]])
    );
    expect(fetchSessionSubagents).toHaveBeenCalledWith(
      WORKSPACE,
      SESSION,
      { limit: 200 },
      expect.anything()
    );
  });

  // Invariant: cached poll data cannot confirm absence before the current activation reads.
  // Owner: control-poll roster publication; canonical suite: this hook's existing suite.
  it("Should wait for a current read on mount and when polling is reactivated", async () => {
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: 30_000 } },
    });
    const rosterKey = sessionKeys.subagentRoster(WORKSPACE, SESSION);
    queryClient.setQueryData(sessionKeys.subagentRosterPoll(WORKSPACE, SESSION), {
      subagents: [],
      next_cursor: null,
    });
    let confirm!: (page: Awaited<ReturnType<typeof fetchSessionSubagents>>) => void;
    vi.mocked(fetchSessionSubagents).mockImplementation(
      () =>
        new Promise(resolve => {
          confirm = resolve;
        })
    );
    let enabled = true;
    const { rerender } = renderHook(
      () =>
        useSubagentRosterControlPoll({
          workspaceId: WORKSPACE,
          sessionId: SESSION,
          enabled,
          intervalMs: false,
        }),
      {
        wrapper: ({ children }: { children: ReactNode }) =>
          createElement(QueryClientProvider, { client: queryClient }, children),
      }
    );
    await act(async () => {
      await Promise.resolve();
    });
    expect(queryClient.getQueryData(rosterKey)).toBeUndefined();
    await act(async () => {
      confirm({ subagents: [row("current", "running")], next_cursor: null });
    });
    await waitFor(() =>
      expect(queryClient.getQueryData<SubagentRoster>(rosterKey)?.rows[0]?.id).toBe("current")
    );
    enabled = false;
    rerender();
    queryClient.setQueryData<SubagentRoster>(rosterKey, {
      rows: [],
      staleIds: new Set(),
      snapshotPending: true,
    });
    enabled = true;
    rerender();
    await act(async () => {
      await Promise.resolve();
    });
    expect(fetchSessionSubagents).toHaveBeenCalledTimes(2);
    expect(queryClient.getQueryData<SubagentRoster>(rosterKey)).toMatchObject({
      rows: [],
      snapshotPending: true,
    });
    // A pending read from the previous activation must also be discarded.
    const superseded = confirm;
    enabled = false;
    rerender();
    expect(vi.mocked(fetchSessionSubagents).mock.calls[1]?.[3]?.aborted).toBe(true);
    enabled = true;
    rerender();
    await act(async () => {
      await Promise.resolve();
    });
    expect(fetchSessionSubagents).toHaveBeenCalledTimes(3);
    await act(async () => {
      superseded({ subagents: [row("superseded", "running")], next_cursor: null });
    });
    expect(queryClient.getQueryData<SubagentRoster>(rosterKey)).toMatchObject({
      rows: [],
      snapshotPending: true,
    });
    await act(async () => {
      confirm({ subagents: [], next_cursor: null });
    });
    await waitFor(() =>
      expect(queryClient.getQueryData<SubagentRoster>(rosterKey)?.snapshotPending).not.toBe(true)
    );
    expect(queryClient.getQueryData<SubagentRoster>(rosterKey)?.rows).toEqual([]);
    queryClient.clear();
  });

  // Invariant: releasing one window cannot strand another stopped-history reader.
  // Owner: shared control-poll query lifetime; canonical suite: this hook's suite.
  it.each(["unmount", "disable"])(
    "Should restart a shared stopped-history read when another window releases it via %s",
    async action => {
      const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const reads: ((page: Awaited<ReturnType<typeof fetchSessionSubagents>>) => void)[] = [];
      vi.mocked(fetchSessionSubagents).mockImplementation(
        () => new Promise(resolve => reads.push(resolve))
      );
      const wrapper = ({ children }: { children: ReactNode }) =>
        createElement(QueryClientProvider, { client: queryClient }, children);
      const first = renderHook(
        ({ enabled }: { enabled: boolean }) =>
          useSubagentRosterControlPoll({
            workspaceId: WORKSPACE,
            sessionId: SESSION,
            enabled,
            intervalMs: false,
          }),
        { wrapper, initialProps: { enabled: true } }
      );
      const second = renderHook(
        () =>
          useSubagentRosterControlPoll({
            workspaceId: WORKSPACE,
            sessionId: SESSION,
            enabled: true,
            intervalMs: false,
          }),
        { wrapper }
      );
      expect(fetchSessionSubagents).toHaveBeenCalledTimes(1);
      if (action === "unmount") first.unmount();
      else first.rerender({ enabled: false });
      await waitFor(() => expect(fetchSessionSubagents).toHaveBeenCalledTimes(2));
      await act(async () => {
        reads[1]!({ subagents: [row("remaining", "completed")], next_cursor: null });
      });
      const rosterKey = sessionKeys.subagentRoster(WORKSPACE, SESSION);
      await waitFor(() =>
        expect(queryClient.getQueryData<SubagentRoster>(rosterKey)?.rows[0]?.id).toBe("remaining")
      );
      await act(async () => {
        reads[0]!({ subagents: [], next_cursor: null });
      });
      expect(queryClient.getQueryData<SubagentRoster>(rosterKey)?.rows[0]?.id).toBe("remaining");
      if (action === "disable") first.unmount();
      second.unmount();
      queryClient.clear();
    }
  );

  it("Should read every page so older cards keep their state", async () => {
    vi.mocked(fetchSessionSubagents)
      .mockResolvedValueOnce({ subagents: [row("sub-new", "running")], next_cursor: "page-2" })
      .mockResolvedValueOnce({ subagents: [row("sub-old", "completed")], next_cursor: null });
    const queryClient = setup(true);
    await waitFor(() =>
      expect(
        queryClient
          .getQueryData<SubagentRoster>(sessionKeys.subagentRoster(WORKSPACE, SESSION))
          ?.rows.map(view => [view.id, view.status])
      ).toEqual([
        ["sub-new", "running"],
        ["sub-old", "completed"],
      ])
    );
    expect(fetchSessionSubagents).toHaveBeenLastCalledWith(
      WORKSPACE,
      SESSION,
      { limit: 200, cursor: "page-2" },
      expect.anything()
    );
  });

  it.each([404, 410])("Should stop automatic polling after a terminal session %s", async status => {
    vi.useFakeTimers();
    vi.mocked(fetchSessionSubagents).mockRejectedValue(
      new SessionApiError("Unavailable", status, SESSION)
    );
    const queryClient = setup(true);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(50);
    });
    expect(
      queryClient.getQueryState(sessionKeys.subagentRosterPoll(WORKSPACE, SESSION))?.status
    ).toBe("error");
    await act(async () => {
      await vi.advanceTimersByTimeAsync(30_000);
    });
    expect(fetchSessionSubagents).toHaveBeenCalledTimes(1);
    queryClient.clear();
  });

  it("Should recover through the next poll after a transient failure", async () => {
    vi.useFakeTimers();
    vi.mocked(fetchSessionSubagents)
      .mockRejectedValueOnce(new SessionApiError("Unavailable", 503, SESSION))
      .mockResolvedValue({ subagents: [], next_cursor: null });
    const queryClient = setup(true);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(50);
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1_000);
    });
    expect(fetchSessionSubagents).toHaveBeenCalledTimes(2);
    expect(
      queryClient.getQueryState(sessionKeys.subagentRosterPoll(WORKSPACE, SESSION))?.status
    ).toBe("success");
    queryClient.clear();
  });

  // Invariant: a transient failure of the stopped-history one-shot read must not
  // hide saved child states until a refocus; it retries until the read loads.
  it("Should retry settled history after a transient failure and stop once it loads", async () => {
    vi.useFakeTimers();
    vi.mocked(fetchSessionSubagents)
      .mockRejectedValueOnce(new SessionApiError("Unavailable", 503, SESSION))
      .mockResolvedValue({ subagents: [row("sub-native", "completed")], next_cursor: null });
    const queryClient = setup(true, false);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(50);
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5_000);
    });
    expect(
      queryClient
        .getQueryData<SubagentRoster>(sessionKeys.subagentRoster(WORKSPACE, SESSION))
        ?.rows.map(view => [view.id, view.status])
    ).toEqual([["sub-native", "completed"]]);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(30_000);
    });
    expect(fetchSessionSubagents).toHaveBeenCalledTimes(2);
    queryClient.clear();
  });

  it("Should not poll outside a prompt", async () => {
    const queryClient = setup(false);
    await new Promise(resolve => setTimeout(resolve, 20));
    expect(fetchSessionSubagents).not.toHaveBeenCalled();
    expect(
      queryClient.getQueryData(sessionKeys.subagentRoster(WORKSPACE, SESSION))
    ).toBeUndefined();
  });
});
