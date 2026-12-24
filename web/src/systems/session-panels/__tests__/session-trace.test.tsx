// Invariant: the loaded trace keeps the newest state of each call and shows only calls that the
// current computer, profile and session admit.
// Exercise the real query and merge. Only the trace request is replaced at the I/O boundary.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { ProfilePinContext } from "@/systems/profiles/lib/profile-pin-context";
import { SessionApiError } from "@/systems/session/adapters/session-api-errors";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import type { SessionPayload } from "@/systems/session/types";

import { fetchSessionTrace, type SessionTracePage } from "../adapters/session-trace-api";
import { PanelBlockHostContext, type PanelBlockHost } from "../contexts/panel-block-context";
import { useSessionTrace } from "../hooks/use-session-trace";
import { SESSION_TRACE_REFRESH_MS, SESSION_TRACE_RETRY_MS } from "../lib/session-trace-options";
import {
  mergeOlderTracePage,
  mergeTraceChanges,
  sessionTraceFromPage,
  type SessionTrace,
  type SessionTraceCall,
  type SessionTraceTurn,
} from "../lib/session-trace";
import { createPanelActionStore } from "../stores/panel-action-store";

vi.mock("../adapters/session-trace-api", () => ({ fetchSessionTrace: vi.fn() }));

const read = vi.mocked(fetchSessionTrace);
const member: SessionPayload = {
  ...primarySessionFixture,
  id: "sess-ledger",
  workspace_id: "ws-pix",
  profile_name: "default",
  state: "active",
};

function call(
  id: string,
  sequence: number,
  fields: Partial<SessionTraceCall> = {}
): SessionTraceCall {
  return {
    id,
    sequence,
    changed_sequence: sequence,
    tool: "Bash",
    kind: "run",
    status: "running",
    started_at: "2026-12-23T14:02:10Z",
    ...fields,
  };
}

function turn(id: string, sequence: number, calls: SessionTraceCall[]): SessionTraceTurn {
  return {
    turn_id: id,
    sequence,
    changed_sequence: sequence,
    started_at: "2026-12-23T14:02:00Z",
    calls,
  };
}

function page(turns: SessionTraceTurn[], fields: Partial<SessionTracePage> = {}): SessionTracePage {
  return { session_id: member.id, turns, has_more: false, next_after: "after-1", ...fields };
}

function callIds(trace: SessionTrace | undefined) {
  return trace?.turns.flatMap(item => item.calls.map(entry => entry.id));
}

function renderTrace(initial = member) {
  const client = new QueryClient();
  const host: PanelBlockHost = {
    extensionName: "swarm",
    workspaceId: "ws-pix",
    headerCondensed: false,
    actions: createPanelActionStore(),
    renderBlocks: () => null,
    runAction: async () => true,
  };
  let computer = "local";
  let profile = "default";
  function wrapper({ children }: { children: ReactNode }) {
    return (
      <QueryClientProvider client={client}>
        <ComputerScopeContext value={computer}>
          <ProfilePinContext value={profile}>
            <PanelBlockHostContext value={host}>{children}</PanelBlockHostContext>
          </ProfilePinContext>
        </ComputerScopeContext>
      </QueryClientProvider>
    );
  }
  const view = renderHook((session: SessionPayload) => useSessionTrace(session), {
    initialProps: initial,
    wrapper,
  });
  return {
    result: view.result,
    close: view.unmount,
    select: (session: SessionPayload, nextComputer = "local", nextProfile = "default") => {
      computer = nextComputer;
      profile = nextProfile;
      view.rerender(session);
    },
  };
}

beforeEach(() => {
  read.mockReset();
});

afterEach(() => {
  vi.useRealTimers();
});

describe("session trace merge", () => {
  const newest = sessionTraceFromPage(
    page([turn("turn-2", 20, [call("late", 21)])], { next_before: "before-1" })
  );

  it("Should update a call of an earlier page with a later result [UT-055]", () => {
    const older = mergeOlderTracePage(
      newest,
      page([turn("turn-1", 10, [call("early", 11)])], { next_after: undefined }),
      "before-1"
    );
    const merged = mergeTraceChanges(
      older,
      page([turn("turn-1", 10, [call("early", 11, { changed_sequence: 30, status: "failed" })])], {
        next_after: "after-2",
      }),
      "after-1"
    );
    expect(callIds(merged)).toEqual(["early", "late"]);
    expect(merged.turns[0]?.calls[0]).toMatchObject({ changed_sequence: 30, status: "failed" });
    expect(merged).toMatchObject({ nextBefore: undefined, nextAfter: "after-2" });
  });

  it("Should keep the newer state when an older page arrives after the changes [UT-055]", () => {
    const changed = mergeTraceChanges(
      newest,
      page([turn("turn-1", 10, [call("early", 11, { changed_sequence: 30, status: "done" })])], {
        next_after: "after-2",
      }),
      "after-1"
    );
    const merged = mergeOlderTracePage(
      changed,
      page([turn("turn-1", 10, [call("first", 10), call("early", 11)])], {
        next_after: undefined,
        next_before: "before-2",
      }),
      "before-1"
    );
    expect(callIds(merged)).toEqual(["first", "early", "late"]);
    expect(merged.turns[0]?.calls[1]).toMatchObject({ changed_sequence: 30, status: "done" });
    expect(merged).toMatchObject({ nextBefore: "before-2", nextAfter: "after-2" });
  });

  it("Should drop all pages after a reset [UT-055]", () => {
    const reset = page([turn("turn-9", 90, [call("only", 91)])], {
      next_after: "after-9",
      reset: true,
    });
    for (const merged of [
      mergeTraceChanges(newest, reset, "after-1"),
      mergeOlderTracePage(newest, reset, "before-1"),
    ]) {
      expect(callIds(merged)).toEqual(["only"]);
      expect(merged).toMatchObject({ nextBefore: undefined, nextAfter: "after-9" });
    }
  });
});

describe("session trace cache", () => {
  it("Should keep one entry for each computer that has the same workspace and session [UT-056]", async () => {
    read.mockImplementation(async (_workspace, _session, _query, _signal, computer) =>
      page([turn("turn-1", 1, [call(`on ${computer}`, 2)])])
    );
    const { result, select } = renderTrace();
    await waitFor(() => expect(callIds(result.current.trace)).toEqual(["on local"]));
    const local = result.current.key;

    select({ ...member, computerId: "studio" }, "studio");
    expect(result.current.trace).toBeUndefined();
    await waitFor(() => expect(callIds(result.current.trace)).toEqual(["on studio"]));
    expect(result.current.key).not.toBe(local);
    expect(read.mock.calls.map(([workspace, session]) => [workspace, session])).toEqual([
      ["ws-pix", "sess-ledger"],
      ["ws-pix", "sess-ledger"],
    ]);
  });

  it("Should show no old call after a profile change [UT-056]", async () => {
    read.mockResolvedValueOnce(page([turn("turn-1", 1, [call("of default", 2)])]));
    let answer = (_page: SessionTracePage) => {};
    read.mockReturnValueOnce(
      new Promise(resolve => {
        answer = resolve;
      })
    );
    const { result, select } = renderTrace();
    await waitFor(() => expect(callIds(result.current.trace)).toEqual(["of default"]));

    select({ ...member, profile_name: "ops", profile_id: "prof-ops" }, "local", "ops");
    expect(result.current).toMatchObject({ trace: undefined, loading: true });
    await act(async () => answer(page([turn("turn-1", 1, [call("of ops", 2)])])));
    await waitFor(() => expect(callIds(result.current.trace)).toEqual(["of ops"]));
  });

  it("Should not read a session that the scope does not admit [UT-056]", async () => {
    read.mockResolvedValue(page([turn("turn-1", 1, [call("private", 2)])]));
    const { result, select } = renderTrace({ ...member, workspace_id: "ws-other" });
    expect(result.current).toMatchObject({ trace: undefined, unavailable: true, loading: false });
    select(member, "local", "ops");
    expect(result.current).toMatchObject({ trace: undefined, unavailable: true, loading: false });
    act(() => {
      result.current.refresh();
      result.current.loadOlder();
    });
    expect(read).not.toHaveBeenCalled();

    select(member);
    await waitFor(() => expect(callIds(result.current.trace)).toEqual(["private"]));
    read.mockRejectedValueOnce(new SessionApiError("gone", 404));
    act(() => result.current.refresh());
    await waitFor(() => expect(result.current.unavailable).toBe(true));
    expect(result.current.trace).toBeUndefined();
  });

  it("Should keep the trace through a failed read and remove it after a refusal [UT-056]", async () => {
    read
      .mockResolvedValueOnce(page([turn("turn-1", 1, [call("private", 2)])]))
      .mockRejectedValueOnce(new TypeError("Network error"))
      .mockRejectedValueOnce(new SessionApiError("Forbidden", 403));
    const { result } = renderTrace();
    await waitFor(() => expect(callIds(result.current.trace)).toEqual(["private"]));

    act(() => result.current.refresh());
    await waitFor(() => expect(result.current.error).toBe(true));
    expect(result.current.unavailable).toBe(false);
    expect(callIds(result.current.trace)).toEqual(["private"]);

    act(() => result.current.refresh());
    await waitFor(() => expect(result.current.unavailable).toBe(true));
    expect(result.current.trace).toBeUndefined();
  });

  it("Should read again after a temporary failure but not after a refusal [UT-056]", async () => {
    vi.useFakeTimers();
    // The query tells its observers in a timer of its own, a moment after each answer.
    const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms + 50));
    const active = (second: number) => ({
      ...member,
      updated_at: `2026-12-23T15:00:0${second}Z`,
    });
    read
      .mockRejectedValueOnce(new TypeError("Network error"))
      .mockResolvedValueOnce(page([turn("turn-1", 1, [call("first", 2)])]))
      .mockRejectedValueOnce(new SessionApiError("Unavailable", 503))
      .mockResolvedValueOnce(page([turn("turn-1", 1, [call("second", 3)])]))
      .mockRejectedValueOnce(new SessionApiError("Forbidden", 403));
    const { result, select } = renderTrace(active(1));
    await pass(0);
    expect(result.current).toMatchObject({ trace: undefined, error: true, loading: false });
    await pass(SESSION_TRACE_RETRY_MS);
    expect(result.current.error).toBe(false);
    expect(callIds(result.current.trace)).toEqual(["first"]);

    select(active(2));
    await pass(SESSION_TRACE_REFRESH_MS);
    expect(result.current.error).toBe(true);
    expect(callIds(result.current.trace)).toEqual(["first"]);
    await pass(SESSION_TRACE_RETRY_MS);
    expect(result.current.error).toBe(false);
    expect(callIds(result.current.trace)).toEqual(["first", "second"]);

    select(active(3));
    await pass(SESSION_TRACE_REFRESH_MS);
    expect(result.current.unavailable).toBe(true);
    await pass(3 * SESSION_TRACE_RETRY_MS);
    expect(read).toHaveBeenCalledTimes(5);
  });

  it("Should abort the read of a member that is not open anymore [UT-056]", async () => {
    // The request answers an abort as `fetch` does, so it also leaves the read queue.
    read.mockImplementation(
      (_workspace, _session, _query, signal) =>
        new Promise((_resolve, reject) => {
          signal?.addEventListener("abort", () => reject(signal.reason), { once: true });
        })
    );
    const { result, select, close } = renderTrace();
    await waitFor(() => expect(read).toHaveBeenCalledTimes(1));
    const first = read.mock.calls[0]?.[3];

    select({ ...member, id: "sess-qa" });
    await waitFor(() => expect(first?.aborted).toBe(true));
    await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
    const second = read.mock.calls[1]?.[3];
    expect(read.mock.calls[1]?.[1]).toBe("sess-qa");
    expect(second?.aborted).toBe(false);
    expect(result.current.trace).toBeUndefined();

    close();
    await waitFor(() => expect(second?.aborted).toBe(true));
  });

  it("Should abort the earlier page of a reader that closed [UT-056]", async () => {
    read.mockResolvedValueOnce(
      page([turn("turn-2", 20, [call("late", 21)])], { next_before: "before-1" })
    );
    read.mockImplementation(
      (_workspace, _session, _query, signal) =>
        new Promise((_resolve, reject) => {
          signal?.addEventListener("abort", () => reject(signal.reason), { once: true });
        })
    );
    const { result, close } = renderTrace();
    await waitFor(() => expect(result.current.hasOlder).toBe(true));
    act(() => result.current.loadOlder());
    await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
    const [, , query, signal] = read.mock.calls[1] ?? [];
    expect(query).toMatchObject({ before: "before-1" });
    expect(signal?.aborted).toBe(false);

    close();
    await waitFor(() => expect(signal?.aborted).toBe(true));
  });
});
