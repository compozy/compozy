// Suite: Continue on another computer — container wiring.
// Invariant: the dock and the dialog start a move only with facts the operator has on screen: a
// kept worktree's release digest only after its block shows (W8), the chosen profile's own read
// and never an older profile's facts (W10), and a refreshed release preview after a stale one
// (W11). The moved banner opens where the controller resolves the chain at the click and names
// "Last seen" only from the resolver's stop flag (W12, W13). An open dialog reviews and confirms
// the writer list from the controller's current move status (UT-068).
// Owning layer: the move containers (`SessionMoveRequestDock`, `useSessionMoveDialog`,
// `SessionMoveComposerSlot`) over the move and session adapters, the controller's I/O boundary.
// Canonical suite: this file. Pure views live in session-move-views.test.tsx and read models in
// lib/__tests__/session-move.test.ts.
import { entriesSessionMoveEvents } from "@compozy/client-core";
import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, render, renderHook, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { use, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { UIProvider } from "@compozy/ui";
import { accountKeys } from "@/systems/account";
import { computerRegistryKeys, remoteStatusOptions, useRemoteLink } from "@/systems/computers";
import { DEFAULT_REMOTE_STATUS } from "@/systems/computers/mocks/handlers";
import { profilesListOptions } from "@/systems/profiles";
import { defaultProfileFixture } from "@/systems/profiles/mocks";
import { createDeferred } from "@/test/event-recorder";

import {
  confirmSessionMoveWriters,
  fetchSessionMove,
  previewSessionMove,
  resolveSessionMoveChain,
  SessionMoveApiError,
  startSessionMove,
  type SessionMovePreflightRequest,
  type SessionMovePreflightResponse,
  type SessionMovePreflightTarget,
  type SessionMoveStatusResponse,
} from "../../adapters/session-move-api";
import type { SessionReleaseCheckoutPreview } from "../../adapters/session-release-checkout-api";
import { fetchSessionById } from "../../adapters/session-owner-api";
import { SessionMoveToComputerContext } from "../../contexts/session-move-to-computer-context-value";
import { useSessionMoveDialog } from "../../hooks/use-session-move-dialog";
import { applySessionMoveEventsToCache } from "../../lib/session-move-events";
import { sessionMoveKeys } from "../../lib/session-move-query-options";
import { sideChatStoppedFixture } from "@/systems/session/mocks/side-chat-fixtures";
import { primarySessionFixture } from "../../mocks/fixtures";
import { computerMoveFixture, MOVE_WRITERS_PAYLOAD } from "../../mocks/session-move-fixtures";
import type { SessionPayload } from "../../types";
import { SessionMoveAccessDialog } from "../session-move-access-dialog";
import { SessionMoveComposerSlot } from "../session-move-composer-slot";
import { SessionMoveRequestDock } from "../session-move-request-dock";
import { SessionMoveToComputerHost } from "../session-move-to-computer-host";

const { navigate } = vi.hoisted(() => ({ navigate: vi.fn() }));

vi.mock("@tanstack/react-router", async importOriginal => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useNavigate: () => navigate,
  useRouter: () => ({ state: { location: { href: "/sessions", pathname: "/sessions" } } }),
}));

vi.mock("../../adapters/session-move-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/session-move-api")>()),
  previewSessionMove: vi.fn(),
  startSessionMove: vi.fn(),
  fetchSessionMove: vi.fn(),
  confirmSessionMoveWriters: vi.fn(),
  resolveSessionMoveChain: vi.fn(),
}));

vi.mock("../../adapters/session-owner-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/session-owner-api")>()),
  fetchSessionById: vi.fn(),
}));

const DEVBOX = "cmp_devbox";
const PERSONAL = { id: "prof_personal", name: "Personal" };
const WORK = { id: "prof_work", name: "Work" };

const source: SessionPayload = {
  ...primarySessionFixture,
  id: "sess-9f3a1c",
  type: "user",
  state: "active",
  archived_at: null,
  lineage: undefined,
  computer_move: undefined,
  computer_move_request: undefined,
};

function releasePreview(digest: string, path: string): SessionReleaseCheckoutPreview {
  return {
    worktree_id: "wt_fix_checkout",
    path: "/home/pedro/code/storefront/.worktrees/fix-checkout",
    bytes: 4_096,
    differing_files: [{ path, change: "modified_after_move" }],
    differing_count: 1,
    ignored: { entries: [], count: 2, bytes: 512, regenerable_present: [] },
    preview_digest: digest,
  };
}

function devbox(
  profile: { id: string; name: string },
  release: SessionReleaseCheckoutPreview | null = null
): SessionMovePreflightTarget {
  return {
    computer_id: DEVBOX,
    computer_name: "devbox",
    status: "connected",
    eligible: release === null,
    profile,
    project: { path: "/home/pedro/code/storefront", workspace_id: "ws_remote" },
    ...(release
      ? {
          refusal: {
            code: "move_branch_held_by_retained_worktree",
            message: "This session's kept worktree on devbox holds the branch.",
          },
          release_preview: release,
        }
      : {}),
  };
}

function preflight(targets: SessionMovePreflightTarget[]): SessionMovePreflightResponse {
  return { eligible: true, refusal: null, writers: [], monitors: [], targets };
}

/** Answers the all-computers read and a profile's targeted read from separate handlers. */
function answerPreflight(
  base: () => SessionMovePreflightResponse,
  targeted: (profile: string) => SessionMovePreflightResponse = () => preflight([])
) {
  vi.mocked(previewSessionMove).mockImplementation(async (body: SessionMovePreflightRequest) =>
    body.target.computer === "" ? base() : targeted(body.target.profile ?? "")
  );
}

function newQueryClient(): QueryClient {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  client.setQueryData(profilesListOptions(true, DEVBOX).queryKey, [
    { ...defaultProfileFixture, ...PERSONAL },
    { ...defaultProfileFixture, ...WORK },
  ]);
  return client;
}

function providers(client: QueryClient) {
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>
      <UIProvider reducedMotion="never" skipAnimations>
        {children}
      </UIProvider>
    </QueryClientProvider>
  );
}

function startBody() {
  return vi.mocked(startSessionMove).mock.calls[0]?.[0];
}

beforeEach(() => {
  // A failed assertion can leave queued responses for the next case or retry.
  vi.resetAllMocks();
  // Registry, account and remote-status reads are not under test: they fail fast.
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => {
      throw new Error("offline in this suite");
    })
  );
  vi.mocked(startSessionMove).mockResolvedValue({
    move_id: "mv_01",
    phase: "pending",
  } as Awaited<ReturnType<typeof startSessionMove>>);
  vi.mocked(fetchSessionMove).mockImplementation(() => new Promise(() => undefined));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

function MoveHostLauncher() {
  const request = use(SessionMoveToComputerContext);
  return (
    <button type="button" onClick={() => request?.(source)}>
      Open move
    </button>
  );
}

function stubRemoteLink(link: () => Response) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (request: Request) => {
      const path = new URL(request.url).pathname;
      if (path === "/api/remote/link" && request.method === "POST") return link();
      if (path === "/api/remote") return Response.json(DEFAULT_REMOTE_STATUS);
      throw new Error("offline in this suite");
    })
  );
}

const unlinked = {
  ...preflight([]),
  eligible: false,
  refusal: { code: "move_requires_linked_computer", message: "Fixture requires a link" },
};

function signInEvents() {
  const stream = new EventTarget();
  const close = vi.fn();
  vi.stubGlobal(
    "EventSource",
    class {
      addEventListener = stream.addEventListener.bind(stream);
      removeEventListener = stream.removeEventListener.bind(stream);
      close = close;
    }
  );
  return {
    close,
    open: () => stream.dispatchEvent(new Event("open")),
    progress: (state: string, attemptId = "att_fixture") =>
      stream.dispatchEvent(
        new MessageEvent("sign_in.progress", {
          data: JSON.stringify({ attempt_id: attemptId, state }),
        })
      ),
  };
}

function linkActivationResponse() {
  return Response.json({
    attempt_id: "att_fixture",
    verification_uri: "https://example.test/activate",
    user_code: "TEST-CODE",
    expires_at: new Date(Date.now() + 60_000).toISOString(),
  });
}

describe("Recovering from move refusals", () => {
  it("Should stop checking queued input on close and read fresh facts on reopen", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    onTestFinished(() => {
      vi.useRealTimers();
    });
    const user = userEvent.setup({ advanceTimers: delay => vi.advanceTimersByTime(delay) });
    vi.mocked(previewSessionMove).mockResolvedValue({
      ...preflight([]),
      eligible: false,
      refusal: { code: "move_queued_input", message: "Clear or send its queued messages first." },
    });
    render(
      <SessionMoveToComputerHost>
        <MoveHostLauncher />
      </SessionMoveToComputerHost>,
      { wrapper: providers(newQueryClient()) }
    );
    await user.click(screen.getByRole("button", { name: "Open move" }));
    expect(await screen.findByRole("button", { name: "Try again" })).toBeEnabled();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3_100);
    });
    expect(previewSessionMove).toHaveBeenCalledTimes(2);

    await user.click(screen.getByRole("button", { name: "Cancel" }));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(6_100);
    });
    expect(previewSessionMove).toHaveBeenCalledTimes(2);

    vi.mocked(previewSessionMove).mockResolvedValue(preflight([devbox(PERSONAL)]));
    await user.click(screen.getByRole("button", { name: "Open move" }));
    expect(await screen.findByRole("button", { name: "Move to devbox" })).toBeEnabled();
    expect(startSessionMove).not.toHaveBeenCalled();
  });

  it("Should retry a refused preflight without starting the move", async () => {
    const user = userEvent.setup();
    vi.mocked(previewSessionMove)
      .mockResolvedValueOnce({
        ...preflight([]),
        eligible: false,
        refusal: {
          code: "move_policy_unsupported",
          message: "Review permissions on the destination.",
        },
      })
      .mockResolvedValue(preflight([devbox(PERSONAL)]));
    render(
      <SessionMoveToComputerHost>
        <MoveHostLauncher />
      </SessionMoveToComputerHost>,
      {
        wrapper: providers(newQueryClient()),
      }
    );
    await user.click(screen.getByRole("button", { name: "Open move" }));
    await user.click(await screen.findByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("button", { name: "Move to devbox" })).toBeEnabled();
    expect(previewSessionMove).toHaveBeenCalledTimes(2);
    expect(startSessionMove).not.toHaveBeenCalled();
  });

  it("Should close only confirmed children on the source and recheck after each action", async () => {
    const user = userEvent.setup();
    const actions: URL[] = [];
    const side = sideChatStoppedFixture;
    const agent = {
      subagent_id: "sub-review",
      parent_session_id: source.id,
      child_session_id: "sess-review",
      origin: "delegated",
      status: "completed",
      child_activity: "idle",
      title: "Review changes",
    };
    vi.stubGlobal(
      "fetch",
      vi.fn(async (request: Request) => {
        const url = new URL(request.url);
        if (url.pathname.endsWith("/descendants"))
          return Response.json({
            sessions:
              actions.length === 2
                ? []
                : [{ ...source, id: agent.child_session_id, type: "spawned" }],
          });
        if (url.pathname.endsWith("/sides"))
          return Response.json({ sides: actions.length ? [] : [side] });
        if (url.pathname.endsWith("/subagents"))
          return Response.json({
            subagents:
              actions.length === 2
                ? []
                : [agent, { ...agent, subagent_id: "native", origin: "provider_native" }],
          });
        if (request.method === "POST" && url.pathname.endsWith("/archive")) {
          actions.push(url);
          return Response.json({ session: { ...source, id: side.id } });
        }
        if (request.method === "POST" && url.pathname.endsWith("/cancel")) {
          actions.push(url);
          return Response.json(
            { subagent_id: agent.subagent_id, status: "completed" },
            { status: 202 }
          );
        }
        throw new Error("offline in this suite");
      })
    );
    answerPreflight(() =>
      actions.length === 2
        ? preflight([devbox(PERSONAL)])
        : {
            ...preflight([]),
            eligible: false,
            refusal: {
              code: "move_live_descendants",
              message: "Close side chats and stop subagents.",
            },
          }
    );
    render(
      <SessionMoveToComputerHost>
        <MoveHostLauncher />
      </SessionMoveToComputerHost>,
      {
        wrapper: providers(newQueryClient()),
      }
    );
    await user.click(screen.getByRole("button", { name: "Open move" }));
    expect(await screen.findByText(side.name)).toBeVisible();
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Close side chat" })).toBeEnabled()
    );
    await user.click(screen.getByRole("button", { name: "Close side chat" }));
    expect(actions).toHaveLength(0);
    await user.click(screen.getByRole("button", { name: "Stop and close" }));
    await waitFor(() => expect(screen.queryByText(side.name)).not.toBeInTheDocument());
    expect(actions[0]?.pathname).toBe(
      `/api/workspaces/${source.workspace_id}/sessions/${side.id}/archive`
    );
    expect(actions[0]?.searchParams.get("stop")).toBe("true");
    expect(actions[0]?.searchParams.get("profile")).toBe(source.profile_name);
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Stop subagent" })).toBeEnabled()
    );
    expect(screen.queryByRole("button", { name: "Stop session" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Stop subagent" }));
    expect(actions).toHaveLength(1);
    await user.click(screen.getByRole("button", { name: "Confirm stop" }));
    expect(await screen.findByRole("button", { name: "Move to devbox" })).toBeEnabled();
    expect(actions[1]?.pathname).toBe(
      `/api/workspaces/${source.workspace_id}/subagents/sub-review/cancel`
    );
    expect(actions[1]?.searchParams.get("profile")).toBe(source.profile_name);
    expect(previewSessionMove).toHaveBeenCalledTimes(3);
    expect(startSessionMove).not.toHaveBeenCalled();
  });
  it("Should stop a spawned child and remove an unverified orphan without moving automatically", async () => {
    const user = userEvent.setup();
    const stops: URL[] = [];
    const deletions: URL[] = [];
    let deleted = false;
    let treeReads = 0;
    const child = {
      ...source,
      id: "sess-spawn",
      name: "Build",
      type: "spawned",
      state: "active",
    };
    const grandchild = {
      ...child,
      id: "sess-nested",
      name: "Worker",
      lineage: { kind: "spawn", parent_session_id: child.id },
      state: "orphaned",
      attention: "stop_verification_failed",
    };
    vi.stubGlobal(
      "fetch",
      vi.fn(async (request: Request) => {
        const url = new URL(request.url);
        if (url.pathname.endsWith("/descendants")) {
          if (++treeReads === 1) return Response.json({ error: "offline" }, { status: 503 });
          return Response.json({
            sessions: [
              { ...child, state: stops.length ? "stopped" : child.state },
              ...(deleted ? [] : [grandchild]),
              {
                ...child,
                id: "sess-archived",
                name: "Archived",
                archived_at: "2026-01-01T00:00:00Z",
              },
            ],
          });
        }
        if (url.pathname.endsWith("/sides")) return Response.json({ sides: [] });
        if (url.pathname.endsWith("/subagents")) return Response.json({ subagents: [] });
        if (request.method === "POST" && url.pathname.endsWith("/stop")) {
          expect(await request.json()).toEqual({ wait: true });
          stops.push(url);
          return Response.json({ verified: true, state: "stopped" });
        }
        if (request.method === "DELETE" && url.pathname.endsWith(`/${grandchild.id}`)) {
          deletions.push(url);
          deleted = true;
          return new Response(null, { status: 204 });
        }
        throw new Error("offline in this suite");
      })
    );
    answerPreflight(() =>
      stops.length === 1 && deleted
        ? preflight([devbox(PERSONAL)])
        : {
            ...preflight([]),
            eligible: false,
            refusal: {
              code: "move_live_descendants",
              message: "Stop child sessions.",
            },
          }
    );
    render(
      <SessionMoveToComputerHost>
        <MoveHostLauncher />
      </SessionMoveToComputerHost>,
      { wrapper: providers(newQueryClient()) }
    );
    await user.click(screen.getByRole("button", { name: "Open move" }));
    expect(await screen.findByText("Couldn’t load all child sessions. Try again.")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Stop session" })).toBeEnabled());
    expect(screen.queryByText("Archived")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Stop session" }));
    expect(stops).toHaveLength(0);
    await user.click(screen.getByRole("button", { name: "Confirm stop" }));
    await waitFor(() => expect(screen.queryByText(child.name)).not.toBeInTheDocument());
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Remove orphaned session" })).toBeEnabled()
    );
    expect(screen.getByText("Couldn’t verify that this session stopped.")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Remove orphaned session" }));
    await user.click(screen.getByRole("button", { name: "Confirm remove" }));
    expect(await screen.findByRole("button", { name: "Move to devbox" })).toBeEnabled();
    expect(stops.map(url => url.pathname)).toEqual([
      `/api/workspaces/${source.workspace_id}/sessions/${child.id}/stop`,
    ]);
    expect(deletions.map(url => url.pathname)).toEqual([
      `/api/workspaces/${source.workspace_id}/sessions/${grandchild.id}`,
    ]);
    expect(stops.map(url => url.searchParams.get("profile"))).toEqual([source.profile_name]);
    expect(deletions[0]?.searchParams.get("profile")).toBe(source.profile_name);
    expect(startSessionMove).not.toHaveBeenCalled();
  });

  it("Should retry verification instead of removing an unverified non-orphan child", async () => {
    const user = userEvent.setup();
    const stops: URL[] = [];
    const deletions: URL[] = [];
    const child = {
      ...source,
      id: "sess-spawn",
      name: "Build",
      type: "spawned",
      state: "stopping",
      attention: "stop_verification_failed",
    };
    vi.stubGlobal(
      "fetch",
      vi.fn(async (request: Request) => {
        const url = new URL(request.url);
        if (url.pathname.endsWith("/descendants")) {
          return Response.json({
            sessions: [{ ...child, state: stops.length ? "stopped" : child.state }],
          });
        }
        if (url.pathname.endsWith("/sides")) return Response.json({ sides: [] });
        if (url.pathname.endsWith("/subagents")) return Response.json({ subagents: [] });
        if (request.method === "POST" && url.pathname.endsWith("/stop")) {
          stops.push(url);
          return Response.json({ verified: true, state: "stopped" });
        }
        if (request.method === "DELETE") {
          deletions.push(url);
          return new Response(null, { status: 204 });
        }
        throw new Error("offline in this suite");
      })
    );
    answerPreflight(() =>
      stops.length
        ? preflight([devbox(PERSONAL)])
        : {
            ...preflight([]),
            eligible: false,
            refusal: { code: "move_live_descendants", message: "Stop child sessions." },
          }
    );
    render(
      <SessionMoveToComputerHost>
        <MoveHostLauncher />
      </SessionMoveToComputerHost>,
      { wrapper: providers(newQueryClient()) }
    );
    await user.click(screen.getByRole("button", { name: "Open move" }));
    await user.click(await screen.findByRole("button", { name: "Stop session" }));
    await user.click(screen.getByRole("button", { name: "Confirm stop" }));
    expect(await screen.findByRole("button", { name: "Move to devbox" })).toBeEnabled();
    expect(stops.map(url => url.pathname)).toEqual([
      `/api/workspaces/${source.workspace_id}/sessions/${child.id}/stop`,
    ]);
    expect(deletions).toHaveLength(0);
    expect(startSessionMove).not.toHaveBeenCalled();
  });
});

describe("Link this computer from the move dialog", () => {
  it.each([true, false])(
    "continues the same move after linking (cached gate: %s)",
    async cachedGate => {
      const client = newQueryClient();
      if (cachedGate) {
        client.setQueryData(accountKeys.status(), { signed_in: true, plan: "pro" });
        client.setQueryData(computerRegistryKeys.remoteStatus(), { enabled: false });
      }

      let linked = false;
      stubRemoteLink(() => {
        linked = true;
        return Response.json({ computer_id: "cmp_controller", enabled: true });
      });
      answerPreflight(() => (linked ? preflight([devbox(PERSONAL)]) : unlinked));

      const user = userEvent.setup();
      render(
        <SessionMoveToComputerHost>
          <MoveHostLauncher />
        </SessionMoveToComputerHost>,
        {
          wrapper: providers(client),
        }
      );
      await user.click(screen.getByRole("button", { name: "Open move" }));
      const confirm = await screen.findByTestId("session-move-access-confirm");
      if (cachedGate) expect(previewSessionMove).not.toHaveBeenCalled();
      await user.click(confirm);

      expect(await screen.findByTestId("session-move-dialog")).toBeVisible();
      await waitFor(() => {
        const reads = vi
          .mocked(previewSessionMove)
          .mock.calls.filter(([body]) => body.target.computer === "");
        expect(reads).toHaveLength(cachedGate ? 1 : 2);
        expect(reads.at(-1)?.[0].source).toEqual({ computer: "local", session_id: source.id });
      });
      expect(startSessionMove).not.toHaveBeenCalled();
      expect(navigate).not.toHaveBeenCalled();
    }
  );

  it("releases a completed link while the remote status refresh is still pending", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    onTestFinished(() => {
      vi.useRealTimers();
    });
    const refresh = createDeferred<Response>();
    const nextLink = createDeferred<Response>();
    const postLink = vi
      .fn<() => Response | Promise<Response>>()
      .mockReturnValueOnce(Response.json(DEFAULT_REMOTE_STATUS))
      .mockReturnValueOnce(nextLink.promise);
    const readStatus = vi
      .fn<(request: Request) => Response | Promise<Response>>()
      .mockImplementationOnce(() => refresh.promise)
      .mockImplementation(() => Response.json(DEFAULT_REMOTE_STATUS));
    vi.stubGlobal(
      "fetch",
      vi.fn(async (request: Request) => {
        const path = new URL(request.url).pathname;
        if (path === "/api/remote/link") return postLink();
        if (path === "/api/remote") return readStatus(request);
        throw new Error("offline in this suite");
      })
    );

    const client = newQueryClient();
    const status = remoteStatusOptions();
    client.setQueryData(status.queryKey, { ...DEFAULT_REMOTE_STATUS, enabled: false });
    const onLinked = vi.fn();
    const { result } = renderHook(
      () => {
        useQuery(status);
        return useRemoteLink({ onLinked });
      },
      { wrapper: providers(client) }
    );
    act(() => result.current.start());
    await waitFor(() => expect(readStatus).toHaveBeenCalledOnce());
    expect(onLinked).not.toHaveBeenCalled();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(2_000);
    });
    await waitFor(() => expect(result.current.pending).toBe(false));
    expect(onLinked).toHaveBeenCalledOnce();
    expect(client.getQueryState(status.queryKey)?.fetchStatus).toBe("fetching");
    expect(readStatus.mock.calls[0]?.[0].signal.aborted).toBe(false);

    act(() => result.current.start());
    await waitFor(() => expect(postLink).toHaveBeenCalledTimes(2));
    await act(async () => {
      refresh.resolve(Response.json(DEFAULT_REMOTE_STATUS));
      nextLink.resolve(Response.json(DEFAULT_REMOTE_STATUS));
    });
    await waitFor(() => expect(onLinked).toHaveBeenCalledTimes(2));
  });

  it("retries a failed follow-up preflight without linking again", async () => {
    const postLink = vi.fn(() => Response.json({ computer_id: "cmp_controller", enabled: true }));
    stubRemoteLink(postLink);
    answerPreflight(() => unlinked);
    vi.mocked(previewSessionMove)
      .mockResolvedValueOnce(unlinked)
      .mockRejectedValueOnce(new SessionMoveApiError("Fixture could not read preflight", 503, null))
      .mockResolvedValueOnce(preflight([devbox(PERSONAL)]));

    const user = userEvent.setup();
    render(
      <SessionMoveToComputerHost>
        <MoveHostLauncher />
      </SessionMoveToComputerHost>,
      {
        wrapper: providers(newQueryClient()),
      }
    );
    await user.click(screen.getByRole("button", { name: "Open move" }));
    await user.click(await screen.findByTestId("session-move-access-confirm"));

    expect(await screen.findByText("Fixture could not read preflight")).toBeVisible();
    expect(screen.queryByTestId("session-move-access-confirm")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() =>
      expect(screen.queryByTestId("session-move-refusal")).not.toBeInTheDocument()
    );
    expect(previewSessionMove).toHaveBeenCalledTimes(3);
    expect(postLink).toHaveBeenCalledOnce();
    expect(startSessionMove).not.toHaveBeenCalled();
  });

  it.each([
    { event: "open", linkReady: true },
    { event: "expired", linkReady: true },
    { event: "open", linkReady: false },
  ])(
    "recovers a link after a missed sign-in event ($event, initially ready: $linkReady)",
    async ({ event, linkReady }) => {
      const stream = signInEvents();
      let signedIn = false;
      let linked = false;
      const readWhileLinking = vi.fn();
      const postLink = vi
        .fn(() => {
          linked = true;
          return Response.json(DEFAULT_REMOTE_STATUS);
        })
        .mockImplementationOnce(linkActivationResponse);
      vi.stubGlobal(
        "fetch",
        vi.fn(async (request: Request) => {
          switch (new URL(request.url).pathname) {
            case "/api/account":
              return Response.json({ signed_in: signedIn, plan: "pro" });
            case "/api/remote":
              if (signedIn && !linked) readWhileLinking();
              return Response.json(linked ? DEFAULT_REMOTE_STATUS : { enabled: false });
            case "/api/remote/link":
              return postLink();
            default:
              throw new Error("offline in this suite");
          }
        })
      );
      answerPreflight(() => (linked ? preflight([devbox(PERSONAL)]) : unlinked));
      const user = userEvent.setup();
      render(
        <SessionMoveToComputerHost>
          <MoveHostLauncher />
        </SessionMoveToComputerHost>,
        { wrapper: providers(newQueryClient()) }
      );
      await user.click(screen.getByRole("button", { name: "Open move" }));
      await user.click(await screen.findByTestId("session-move-access-confirm"));
      expect(await screen.findByTestId("remote-link-activation")).toBeVisible();

      await act(async () => {
        signedIn = true;
        linked = linkReady;
        if (event === "open") {
          stream.open();
          if (linkReady) stream.progress("signed_in");
        } else {
          stream.progress("expired");
        }
      });
      if (!linkReady) {
        await waitFor(() => expect(readWhileLinking).toHaveBeenCalled());
        await act(async () => {
          stream.progress("signed_in", "att_other");
        });
        expect(screen.getByTestId("remote-link-activation")).toBeVisible();
        expect(postLink).toHaveBeenCalledOnce();
        await act(async () => {
          stream.progress("signed_in");
        });
      }
      expect(await screen.findByTestId("session-move-dialog")).toBeVisible();
      expect(screen.queryByTestId("remote-link-activation")).not.toBeInTheDocument();
      expect(postLink).toHaveBeenCalledTimes(linkReady ? 1 : 2);
    }
  );

  it("settles expiry and cancels the attempt when status reads stall", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    onTestFinished(() => {
      vi.useRealTimers();
    });
    const stream = signInEvents();
    const earlyRead = createDeferred<Response>();
    const finalRead = createDeferred<Response>();
    const reads: AbortSignal[] = [];
    const cancel = vi.fn((request: Request) => {
      expect(request.signal.aborted).toBe(false);
      return new Response(null, { status: 204 });
    });
    vi.stubGlobal(
      "fetch",
      vi.fn(async (request: Request) => {
        switch (new URL(request.url).pathname) {
          case "/api/account":
            return Response.json({ signed_in: true });
          case "/api/account/login":
            return cancel(request);
          case "/api/remote/link":
            return linkActivationResponse();
          case "/api/remote":
            reads.push(request.signal);
            return reads.length === 1 ? earlyRead.promise : finalRead.promise;
          default:
            throw new Error("offline in this suite");
        }
      })
    );
    const user = userEvent.setup({ advanceTimers: delay => vi.advanceTimersByTime(delay) });
    const onLinked = vi.fn();
    render(
      <SessionMoveAccessDialog open onLinked={onLinked} onOpenChange={vi.fn()} reason="link" />,
      {
        wrapper: providers(newQueryClient()),
      }
    );
    await user.click(screen.getByTestId("session-move-access-confirm"));
    expect(await screen.findByTestId("remote-link-activation")).toBeVisible();

    await act(async () => {
      stream.open();
    });
    await waitFor(() => expect(reads).toHaveLength(1));
    await act(async () => {
      stream.progress("expired");
    });
    await waitFor(() => expect(reads).toHaveLength(2));
    expect(reads[0]?.aborted).toBe(true);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(2_000);
    });
    expect(await screen.findByRole("alert")).toBeVisible();
    expect(screen.getByTestId("session-move-access-confirm")).toBeEnabled();
    expect(stream.close).toHaveBeenCalledOnce();
    expect(reads[1]?.aborted).toBe(true);
    expect(cancel).toHaveBeenCalledWith(
      expect.objectContaining({ url: expect.stringContaining("attempt_id=att_fixture") })
    );
    await act(async () => {
      earlyRead.resolve(Response.json(DEFAULT_REMOTE_STATUS));
      finalRead.resolve(Response.json(DEFAULT_REMOTE_STATUS));
    });
    expect(onLinked).not.toHaveBeenCalled();
  });

  it("dismisses a pending link request and cancels its late sign-in attempt", async () => {
    const post = createDeferred<Response>();
    const requested = vi.fn(() => post.promise);
    const cancel = vi.fn((_url: string) => new Response(null, { status: 204 }));
    vi.stubGlobal(
      "fetch",
      vi.fn(async (request: Request) => {
        const path = new URL(request.url).pathname;
        if (path === "/api/remote/link") return requested();
        if (path === "/api/account/login" && request.method === "DELETE")
          return cancel(request.url);
        throw new Error("offline in this suite");
      })
    );
    const onLinked = vi.fn();
    const onOpenChange = vi.fn();
    const user = userEvent.setup();
    render(
      <SessionMoveAccessDialog
        open
        onLinked={onLinked}
        onOpenChange={onOpenChange}
        reason="link"
      />,
      {
        wrapper: providers(newQueryClient()),
      }
    );
    await user.click(screen.getByTestId("session-move-access-confirm"));
    await waitFor(() => expect(requested).toHaveBeenCalledOnce());
    await user.click(screen.getByRole("button", { name: "Not now" }));
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));

    await act(async () => {
      post.resolve(linkActivationResponse());
    });
    await waitFor(() =>
      expect(cancel).toHaveBeenCalledWith(expect.stringContaining("attempt_id=att_fixture"))
    );
    expect(onLinked).not.toHaveBeenCalled();
    expect(screen.queryByTestId("remote-link-activation")).not.toBeInTheDocument();
  });

  it.each(["refusal", "timeout"])(
    "keeps the verification attempt visible after a cancellation %s",
    async failure => {
      const cancellationDeadline = new AbortController();
      if (failure === "timeout") {
        const timeout = vi
          .spyOn(AbortSignal, "timeout")
          .mockReturnValueOnce(cancellationDeadline.signal);
        onTestFinished(() => timeout.mockRestore());
      }
      const cancel = vi
        .fn<(request: Request) => Response | Promise<Response>>()
        .mockImplementationOnce(request => {
          if (failure === "refusal") {
            return Response.json({ error: "Fixture cancel failed" }, { status: 503 });
          }
          return new Promise((_resolve, reject) => {
            request.signal.addEventListener("abort", () => reject(request.signal.reason), {
              once: true,
            });
          });
        })
        .mockImplementationOnce(() => new Response(null, { status: 204 }));
      vi.stubGlobal(
        "fetch",
        vi.fn(async (request: Request) => {
          const path = new URL(request.url).pathname;
          if (path === "/api/account/login" && request.method === "DELETE") return cancel(request);
          if (path === "/api/remote/link") return linkActivationResponse();
          throw new Error("offline in this suite");
        })
      );
      answerPreflight(() => unlinked);
      const user = userEvent.setup();
      render(
        <SessionMoveToComputerHost>
          <MoveHostLauncher />
        </SessionMoveToComputerHost>,
        {
          wrapper: providers(newQueryClient()),
        }
      );
      await user.click(screen.getByRole("button", { name: "Open move" }));
      await user.click(await screen.findByTestId("session-move-access-confirm"));
      expect(await screen.findByTestId("remote-link-activation")).toBeVisible();

      await user.click(screen.getByRole("button", { name: "Not now" }));
      if (failure === "timeout") {
        await waitFor(() => expect(cancel).toHaveBeenCalledOnce());
        await act(async () => {
          cancellationDeadline.abort(new DOMException("Fixture deadline", "TimeoutError"));
        });
      }
      expect(await screen.findByRole("alert")).toBeVisible();
      expect(screen.getByTestId("remote-link-activation")).toBeVisible();
      await user.click(screen.getByRole("button", { name: "Not now" }));
      await waitFor(() =>
        expect(screen.queryByTestId("session-move-access-dialog")).not.toBeInTheDocument()
      );
      expect(cancel).toHaveBeenCalledTimes(2);
      expect(
        cancel.mock.calls.every(
          ([request]) => new URL(request.url).searchParams.get("attempt_id") === "att_fixture"
        )
      ).toBe(true);
    }
  );

  it("shows the link error and offers Computers settings", async () => {
    stubRemoteLink(() =>
      Response.json(
        { code: "plan_limit_reached", error: "Fixture refused to link" },
        { status: 402 }
      )
    );
    answerPreflight(() => unlinked);

    const user = userEvent.setup();
    render(
      <SessionMoveToComputerHost>
        <MoveHostLauncher />
      </SessionMoveToComputerHost>,
      {
        wrapper: providers(newQueryClient()),
      }
    );
    await user.click(screen.getByRole("button", { name: "Open move" }));
    await user.click(await screen.findByTestId("session-move-access-confirm"));

    expect(await screen.findByText("Fixture refused to link")).toBeVisible();
    expect(navigate).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Open Computers" }));
    expect(navigate).toHaveBeenCalledWith({ to: "/settings/computers" });
  });
});

it("keeps the agent proposal refused until a failed background preflight is retried", async () => {
  const client = newQueryClient();
  const user = userEvent.setup();
  vi.mocked(previewSessionMove)
    .mockResolvedValueOnce(unlinked)
    .mockRejectedValueOnce(new SessionMoveApiError("Fixture could not read preflight", 503, null))
    .mockResolvedValueOnce(preflight([devbox(PERSONAL)]));
  const session: SessionPayload = {
    ...source,
    computer_move_request: {
      request_id: "req_preflight",
      reason: "The e2e suite runs faster there.",
      continuation_prompt: "echo",
      created_at: "2026-12-09T12:00:00Z",
      status: "proposed",
      computer: null,
    },
  };
  render(<SessionMoveRequestDock agentName="Claude" computerId="local" session={session} />, {
    wrapper: providers(client),
  });
  const card = within(await screen.findByTestId("session-move-request"));
  expect(await card.findByRole("button", { name: "Link this computer" })).toBeVisible();

  await act(async () => {
    await client.invalidateQueries({ queryKey: sessionMoveKeys.preflight("local", session.id) });
  });
  expect(await card.findByText("Fixture could not read preflight")).toBeVisible();
  expect(card.queryByRole("button", { name: "Link this computer" })).not.toBeInTheDocument();
  expect(card.getByTestId("session-move-request-confirm")).toBeDisabled();
  await user.click(card.getByRole("button", { name: "Try again" }));

  await waitFor(() => expect(card.getByTestId("session-move-request-confirm")).toBeEnabled());
  expect(previewSessionMove).toHaveBeenCalledTimes(3);
  expect(startSessionMove).not.toHaveBeenCalled();
});

describe("W8: the proposal dock confirms a kept-worktree release", () => {
  it("Should show the release block before it sends the reviewed digest", async () => {
    const user = userEvent.setup();
    answerPreflight(() =>
      preflight([devbox(PERSONAL, releasePreview("sha256:reviewed", "notes/todo.md"))])
    );
    const session: SessionPayload = {
      ...source,
      computer_move_request: {
        request_id: "req_01",
        reason: "The e2e suite runs faster there.",
        continuation_prompt: "echo",
        created_at: "2026-12-09T12:00:00Z",
        status: "proposed",
        computer: null,
      },
    };
    render(<SessionMoveRequestDock agentName="Claude" computerId="local" session={session} />, {
      wrapper: providers(newQueryClient()),
    });

    const card = await screen.findByTestId("session-move-request");
    const confirm = within(card).getByTestId("session-move-request-confirm");
    await waitFor(() => expect(confirm).toHaveTextContent("Move to devbox"));
    expect(within(card).queryByTestId("session-move-release-block")).toBeNull();
    await user.click(confirm);

    // The first click only opens the review: the block with the files, nothing sent yet.
    const block = await within(card).findByTestId("session-move-release-block");
    expect(within(block).getByTestId("session-move-release-files")).toHaveTextContent(
      "notes/todo.md"
    );
    expect(block).toHaveTextContent("Plus 2 ignored items deleted with it.");
    const release = within(card).getByTestId("session-move-request-confirm");
    expect(release).toHaveTextContent("Release and move");
    expect(startSessionMove).not.toHaveBeenCalled();

    await user.click(release);
    await waitFor(() => expect(startSessionMove).toHaveBeenCalledOnce());
    expect(startBody()).toMatchObject({
      request_id: "req_01",
      target: { computer: DEVBOX, profile: PERSONAL.id },
      release_retained: { worktree_id: "wt_fix_checkout", preview_digest: "sha256:reviewed" },
    });
  });
});

describe("UT-068: the open dialog reviews newly reported writers", () => {
  it("Should confirm the polled list and revision while the source snapshot stays pending", async () => {
    const moveId = "mv_01";
    const session = {
      ...source,
      computer_move: computerMoveFixture({
        move_id: moveId,
        phase: "pending",
        pending_reason: "turn",
      }),
    };
    const pending: SessionMoveStatusResponse = {
      move_id: moveId,
      phase: "pending",
      pending_reason: "turn",
      attempt: 0,
      bytes: 0,
      controller: "local",
      phase_history: [],
      progress: {
        move_id: moveId,
        phase: "pending",
        attempt: 0,
        prepare_step: "",
        bytes_done: 0,
        bytes_total: 0,
      },
      source: { computer_id: "local", computer_name: "MacBook", session_id: session.id },
      target: { computer_id: DEVBOX, computer_name: "devbox", session_id: "" },
      stopped: [],
      staged_files: 0,
      unstaged_files: 0,
      unpushed_commits: 0,
    };
    const client = newQueryClient();
    answerPreflight(() => preflight([]));
    vi.mocked(fetchSessionMove).mockResolvedValue(pending);
    const { result } = renderHook(
      () =>
        useSessionMoveDialog({
          preflightEnabled: true,
          source: session,
          sourceComputer: "local",
          onClose: vi.fn(),
        }),
      { wrapper: providers(client) }
    );
    await waitFor(() => expect(result.current.progress).not.toBeNull());
    expect(result.current.phase).toBe("progress");

    vi.mocked(fetchSessionMove).mockResolvedValue({
      ...pending,
      pending_reason: "writers_changed",
      writers: MOVE_WRITERS_PAYLOAD,
    });
    await act(async () => client.invalidateQueries({ queryKey: sessionMoveKeys.status(moveId) }));
    await waitFor(() => expect(result.current.phase).toBe("writers-changed"));
    expect(result.current.writers).toMatchObject([
      { id: "proc_31a", isNew: false },
      { id: "term_2", isNew: true },
    ]);

    vi.mocked(confirmSessionMoveWriters).mockResolvedValue({ ...pending, phase: "freezing" });
    act(() => result.current.confirmWriters());
    await waitFor(() =>
      expect(confirmSessionMoveWriters).toHaveBeenCalledWith(moveId, {
        writers_revision: MOVE_WRITERS_PAYLOAD.revision,
        confirmed_writers: ["proc_31a", "term_2"],
      })
    );
  });
});

describe("W10, W11: the chosen profile's preflight gates the start", () => {
  function renderDialog(client: QueryClient) {
    return renderHook(
      () =>
        useSessionMoveDialog({
          preflightEnabled: true,
          source,
          sourceComputer: "local",
          onClose: vi.fn(),
        }),
      { wrapper: providers(client) }
    );
  }

  it("Should recover a child refusal on the chosen profile even when another computer is available", async () => {
    const studio = { ...devbox(PERSONAL), computer_id: "cmp_studio", computer_name: "studio" };
    const refusal = { code: "move_live_descendants", message: "Stop child sessions." };
    let blocked = true;
    answerPreflight(
      () => preflight([devbox(PERSONAL), studio]),
      () => (blocked ? { ...preflight([]), eligible: false, refusal } : preflight([devbox(WORK)]))
    );
    const { result } = renderDialog(newQueryClient());
    await waitFor(() => expect(result.current.model.canSubmit).toBe(true));
    act(() => result.current.profile?.onChange(WORK.id));
    await waitFor(() => expect(result.current.sessionRefusal).toEqual(refusal));
    expect(result.current.model.canSubmit).toBe(false);
    expect(result.current.retryPreflight).toBeDefined();
    blocked = false;
    act(() => result.current.retryPreflight?.());
    await waitFor(() => expect(result.current.model.canSubmit).toBe(true));
    expect(result.current.sessionRefusal).toBeNull();
    expect(result.current.profile?.value).toBe(WORK.id);
    expect(startSessionMove).not.toHaveBeenCalled();
    act(() => result.current.submit());
    await waitFor(() =>
      expect(startBody()?.target).toEqual({ computer: DEVBOX, profile: WORK.id })
    );
  });

  it("Should refuse the chosen profile on an HTTP 200 refusal and start it once it recovers", async () => {
    let reads = 0;
    answerPreflight(
      () => preflight([devbox(PERSONAL)]),
      () => {
        reads += 1;
        return reads === 1
          ? {
              eligible: false,
              refusal: {
                code: "move_input_queued",
                message: "Clear or send its queued messages first.",
              },
              writers: [],
              monitors: [],
              targets: [],
            }
          : preflight([devbox(WORK)]);
      }
    );
    const { result } = renderDialog(newQueryClient());
    await waitFor(() => expect(result.current.model.canSubmit).toBe(true));

    act(() => result.current.profile?.onChange(WORK.id));
    expect(result.current.targetLoading).toBe(true);
    expect(result.current.model.canSubmit).toBe(false);
    await waitFor(() => expect(result.current.targetLoading).toBe(false));

    // The refusal is the chosen profile's answer: no fallback to Personal, no start.
    expect(result.current.targets[0]).toMatchObject({
      computerId: DEVBOX,
      refusal: "Clear or send its queued messages first.",
    });
    expect(result.current.profile?.value).toBe(WORK.id);
    expect(result.current.model.canSubmit).toBe(false);
    act(() => result.current.submit());
    expect(startSessionMove).not.toHaveBeenCalled();

    // The source recovered: picking the profile again reads it again.
    act(() => result.current.profile?.onChange(PERSONAL.id));
    act(() => result.current.profile?.onChange(WORK.id));
    await waitFor(() => expect(result.current.model.canSubmit).toBe(true));
    act(() => result.current.submit());
    await waitFor(() => expect(startSessionMove).toHaveBeenCalledOnce());
    expect(startBody()?.target).toEqual({ computer: DEVBOX, profile: WORK.id });
  });

  it("Should reread the chosen profile's preview after a stale one and confirm only the fresh digest", async () => {
    let digest = "sha256:first";
    let path = "notes/first.md";
    answerPreflight(
      () => preflight([devbox(PERSONAL, releasePreview("sha256:personal", "notes/personal.md"))]),
      () => preflight([devbox(WORK, releasePreview(digest, path))])
    );
    vi.mocked(startSessionMove).mockRejectedValueOnce(
      new SessionMoveApiError("The worktree changed.", 409, {
        code: "release_preview_stale",
        error: "The worktree changed.",
      })
    );
    const { result } = renderDialog(newQueryClient());
    await waitFor(() => expect(result.current.model.canSubmit).toBe(true));
    act(() => result.current.profile?.onChange(WORK.id));
    await waitFor(() =>
      expect(result.current.model.releaseHold?.files).toEqual([{ path: "notes/first.md" }])
    );
    await waitFor(() => expect(result.current.model.canSubmit).toBe(true));

    digest = "sha256:second";
    path = "notes/second.md";
    act(() => result.current.submit());
    await waitFor(() => expect(result.current.releaseStale).toBe(true));
    expect(startBody()?.release_retained?.preview_digest).toBe("sha256:first");

    // The targeted read for Work rereads, so its fresh files and digest render together.
    await waitFor(() =>
      expect(result.current.model.releaseHold?.files).toEqual([{ path: "notes/second.md" }])
    );
    await waitFor(() => expect(result.current.model.canSubmit).toBe(true));
    act(() => result.current.submit());
    await waitFor(() => expect(startSessionMove).toHaveBeenCalledTimes(2));
    expect(vi.mocked(startSessionMove).mock.calls[1]?.[0]).toMatchObject({
      target: { computer: DEVBOX, profile: WORK.id },
      release_retained: { preview_digest: "sha256:second" },
    });
  });
});

describe("W12, W13: the moved banner follows the resolver", () => {
  const studio = { computer_id: "cmp_studio", computer_name: "studio", session_id: "sess-c7e210" };
  const move = computerMoveFixture({
    source: { computer_id: "local", computer_name: "MacBook", session_id: source.id },
    target: { computer_id: DEVBOX, computer_name: "devbox", session_id: "sess-41bd07" },
  });
  const sealed: SessionPayload = {
    ...source,
    state: "stopped",
    archived_at: "2026-12-09T12:00:00Z",
    computer_move: move,
  };

  function renderBanner(client = newQueryClient(), openInThisWindow = vi.fn()) {
    render(
      <SessionMoveComposerSlot
        computerId="local"
        openInThisWindow={openInThisWindow}
        session={sealed}
      />,
      { wrapper: providers(client) }
    );
    return { client, openInThisWindow, banner: screen.getByTestId("session-moved-banner") };
  }

  it.each([
    [
      "a complete chain opens its end with no Last seen",
      { hops: 2, last_seen: false, location: studio },
      "Open on studio",
      null,
    ],
    [
      "a chain stopped after one hop names its target as last seen",
      { hops: 1, last_seen: true, location: move.target },
      "Open on devbox",
      "Last seen on devbox",
    ],
    [
      "a chain stopped at this copy names this copy, not the target",
      { hops: 0, last_seen: true, location: move.source },
      "Open on devbox",
      "Last seen on MacBook",
    ],
  ])("Should render %s", async (_, location, open, lastSeen) => {
    vi.mocked(resolveSessionMoveChain).mockResolvedValue(location);
    const { client, banner } = renderBanner();
    await waitFor(() =>
      expect(client.getQueryState(sessionMoveKeys.chain("local", sealed.id))?.status).toBe(
        "success"
      )
    );
    expect(await within(banner).findByRole("button", { name: open })).toBeInTheDocument();
    const line = within(banner).queryByTestId("session-moved-banner-last-seen");
    if (lastSeen === null) expect(line).toBeNull();
    else expect(line).toHaveTextContent(lastSeen);
  });

  it("Should open where the chain ends at the click when the session moved again", async () => {
    const user = userEvent.setup();
    vi.mocked(resolveSessionMoveChain).mockResolvedValue({
      hops: 1,
      last_seen: false,
      location: move.target,
    });
    vi.mocked(fetchSessionById).mockImplementation(async id => ({ ...source, id }));
    const { openInThisWindow, banner } = renderBanner();
    await waitFor(() => expect(resolveSessionMoveChain).toHaveBeenCalledOnce());
    const open = await within(banner).findByRole("button", { name: "Open on devbox" });

    // B moves on to C in another window: the mounted banner still shows B's answer.
    vi.mocked(resolveSessionMoveChain).mockResolvedValue({
      hops: 2,
      last_seen: false,
      location: studio,
    });
    await user.click(open);
    await waitFor(() => expect(openInThisWindow).toHaveBeenCalledOnce());
    expect(resolveSessionMoveChain).toHaveBeenCalledTimes(2);
    expect(openInThisWindow.mock.calls[0]?.[0]).toMatchObject({ id: studio.session_id });
    expect(vi.mocked(fetchSessionById).mock.calls[0]?.[3]).toBe("cmp_studio");
  });

  it("Should reread the chain a mounted banner shows on a move event", async () => {
    vi.mocked(resolveSessionMoveChain).mockResolvedValue({
      hops: 1,
      last_seen: false,
      location: move.target,
    });
    const { client, banner } = renderBanner();
    await waitFor(() => expect(resolveSessionMoveChain).toHaveBeenCalledOnce());

    vi.mocked(resolveSessionMoveChain).mockResolvedValue({
      hops: 2,
      last_seen: false,
      location: studio,
    });
    // B's own stream reports the next hop in this client: every resolved chain rereads.
    act(() =>
      applySessionMoveEventsToCache(
        client,
        "ws_remote",
        move.target.session_id,
        entriesSessionMoveEvents([
          {
            message: {
              parts: [
                {
                  type: "data-compozy-event",
                  data: {
                    type: "session.moved",
                    raw: { move_id: "mv_02", role: "source", target: studio },
                  },
                },
              ],
            },
          },
        ]),
        DEVBOX
      )
    );
    expect(await within(banner).findByRole("button", { name: "Open on studio" })).toBeVisible();
  });
});
