// Suite: OS terminal-window controller host gates
// Invariant: the journal query stays disabled until first reveal, and the
// unlock survives window remounts without crossing workspaces.
// Boundary IN: journal enable gate used by the host.
// Boundary OUT: recording stop reconcile and elapsed timer, owned by
// terminal-recording-state / use-terminal-recordings.
// Close invariant: termination needs an explicit decision or the same verified idle revision. Cancellation,
// stale scope, or failed termination keeps the managed window retryable.
// All projects invariant: an unbound window lists the aggregate and opens in place, bound, and
// an unbound window whose terminal never resolved always closes view-only.
// Resolution invariant: a window on the id-less route reads the catalog after it mounts, even
// when another window's read is still fresh; a window that names its terminal forces no read.

import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider, QueryObserver } from "@tanstack/react-query";
import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { toast } from "@compozy/ui";
import { createDeferred } from "@/test/event-recorder";
import {
  closeTerminal,
  createTerminal,
  fetchTerminalActivity,
  fetchTerminals,
  terminalKeys,
  terminalScope,
  TerminalApiError,
  TerminalProtocolError,
  type TerminalActivity,
} from "@/systems/terminal";
import { dismissTerminalRecord } from "@/systems/terminal/adapters/terminal-runs-api";
import { DEV_SERVER_TERMINAL, endedByRestart } from "@/systems/terminal/mocks/terminal-fixtures";
import {
  TerminalWindowClose,
  terminalAggregateCreateKey,
  terminalWindowCreateKey,
} from "../../../lib/terminal-window-close";
import { TerminalCloseDialog } from "../../../components/terminal-close-dialog";
import type { OsDesktopRuntimeStore, OsWindow } from "../../../lib/os-types";
import { OsShellContext, type OsShellHandle } from "../../../contexts/os-shell-context";
import { createWindowManagerProjectionAtom } from "../../../lib/window-manager-projection";
import { GLOBAL_DESKTOP_WORKSPACE_ID, WindowDataBindingContext } from "@/systems/workspace";
import { useTerminalWindowControllerState } from "../hooks/use-terminal-window-controller-state";
import { executeWindowManagerCommand } from "../../../adapters/window-manager-api";
import { RoutingCoordinator } from "../../../lib/routing-coordinator";
import { windowManagerKeys } from "../../../lib/window-manager-query";
import {
  parseWindowManagerSnapshot,
  parseWindowManagerClientView,
} from "../../../lib/window-manager-schemas";
import { parseSettingsWindowManagerSection } from "../../../lib/window-manager-settings-section";
import { windowManagerClientFixture, windowManagerStorySnapshot } from "../../../mocks/fixtures";
import { settingsWindowManagerSectionFixture } from "@/systems/settings/mocks/window-manager-fixtures";
import { WindowManagerRuntime } from "../../../runtime/window-manager-runtime";
import { useTerminalWindowCreation } from "../hooks/use-terminal-window-creation";
import { TerminalAggregateLocation } from "../terminal-aggregate-location";
import { terminalCreateWorktree, terminalNewTabSearch } from "../lib/terminal-new-tab";

vi.mock("@/systems/terminal/adapters/terminal-api", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/terminal/adapters/terminal-api")>();
  return {
    ...actual,
    fetchTerminals: vi.fn(),
    fetchTerminalActivity: vi.fn(),
    closeTerminal: vi.fn(),
    createTerminal: vi.fn(),
  };
});

vi.mock("@/systems/terminal/adapters/terminal-runs-api", () => ({
  runTerminalAgain: vi.fn(),
  dismissTerminalRecord: vi.fn(),
}));

vi.mock("../../../adapters/window-manager-api", async importOriginal => {
  const actual = await importOriginal<typeof import("../../../adapters/window-manager-api")>();
  return { ...actual, executeWindowManagerCommand: vi.fn() };
});

const terminalWindow: OsWindow = {
  id: "window:terminal",
  app: "terminal",
  instanceKey: DEV_SERVER_TERMINAL.id,
  route: { pathname: `/terminal/${DEV_SERVER_TERMINAL.id}`, search: {} },
  navStack: [],
  desktopId: "desktop:one",
  tabId: "tab:terminal",
  nodeId: null,
  pinned: false,
  inSplit: false,
  tabActive: true,
  shown: true,
};
const terminalExit = {
  at: "2026-09-10T17:00:00Z",
  cause: "signaled" as const,
  code: null,
  signal: "HUP" as const,
};

beforeEach(() => {
  vi.mocked(createTerminal).mockReset();
  vi.mocked(executeWindowManagerCommand).mockReset();
  vi.mocked(fetchTerminals).mockReset().mockResolvedValue([DEV_SERVER_TERMINAL]);
  vi.mocked(fetchTerminalActivity)
    .mockReset()
    .mockResolvedValue({
      state: "busy",
      reasons: ["foreground_process"],
      revision: "shell.2",
    });
  vi.mocked(dismissTerminalRecord).mockReset().mockResolvedValue(undefined);
  vi.mocked(closeTerminal).mockReset().mockResolvedValue(terminalExit);
  vi.spyOn(toast, "error")
    .mockClear()
    .mockImplementation(() => "toast");
});

// Invariant: terminal creation completes in its initiating query scope and cannot
// retarget a desktop after rebinding; completed creation remains recoverable
// after host remount. Owner: this terminal controller host suite.
describe("terminal creation scope", () => {
  it.each([
    "unchanged",
    "booting",
    "switching",
    "workspace",
    "profile",
    "unbound",
    "return",
  ] as const)(
    "Should preserve the initiating terminal when the shell scope is %s",
    async change => {
      const client = new QueryClient({ defaultOptions: { mutations: { retry: false } } });
      const runtime = new WindowManagerRuntime(client);
      const push = vi.fn();
      const replace = vi.fn();
      const coordinator = new RoutingCoordinator(runtime, { navigate: push, replace });
      const windowId = "w-story-terminal";
      const readyAtReply = change === "unchanged" || change === "booting";
      const boundAtReply = readyAtReply || change === "switching";
      const original = terminalScope("ws-atlas", "work");
      const other = terminalScope(
        change === "workspace" || change === "switching" ? "ws-other" : "ws-atlas",
        "other"
      );
      const readKeys = (scope: typeof original) => [
        terminalKeys.catalog(scope.key),
        terminalKeys.inputRequests(scope.key),
        terminalKeys.journalScope(scope.key),
      ];
      for (const key of [...readKeys(original), ...readKeys(other)]) client.setQueryData(key, []);
      const bind = (scope: typeof original) => {
        const snapshot = parseWindowManagerSnapshot(
          windowManagerStorySnapshot("/terminal", scope.key.workspaceId)
        );
        client.setQueryData(
          windowManagerKeys.snapshot(scope.key.workspaceId, scope.key.profileKey),
          snapshot
        );
        client.setQueryData(
          windowManagerKeys.config(scope.key.workspaceId, "client:web", scope.key.profileKey),
          parseSettingsWindowManagerSection(settingsWindowManagerSectionFixture)
        );
        runtime.bind({
          workspaceId: scope.key.workspaceId,
          profileId: scope.key.profileKey,
          clientId: "client:web",
        });
        runtime.setClient(
          parseWindowManagerClientView(
            windowManagerClientFixture("client:web", scope.key.workspaceId, windowId)
          )
        );
        return snapshot;
      };
      // The router matches the id-less route before the shell's first binding effect.
      const initialRoute = { pathname: "/terminal", search: {} };
      coordinator.reportRouteMatch(initialRoute);
      runtime.start();
      const snapshot = bind(original);
      coordinator.beginWorkspaceSwitch();
      if (change !== "booting") coordinator.completeHydration();
      const createdRoute = { pathname: `/terminal/${DEV_SERVER_TERMINAL.id}`, search: {} };
      const sent = createDeferred<void>();
      const release = createDeferred<void>();
      vi.mocked(executeWindowManagerCommand).mockImplementation(async () => {
        sent.resolve();
        await release.promise;
        return {
          snapshot: {
            ...snapshot,
            revision: snapshot.revision + 1,
            windows: {
              ...snapshot.windows,
              [windowId]: {
                ...snapshot.windows[windowId]!,
                instanceKey: DEV_SERVER_TERMINAL.id,
                route: createdRoute,
              },
            },
          },
          applied: true,
          client: null,
          diagnostics: [],
          rebasedFrom: null,
          changes: {
            desktopIds: [],
            windowIds: [windowId],
            tabIds: [],
            nodeIds: [],
            clientIds: [],
            tabSplit: [],
            tabUnsplit: [],
          },
        };
      });
      const created = createDeferred<typeof DEV_SERVER_TERMINAL>();
      vi.mocked(createTerminal).mockReturnValue(created.promise);
      const renderCreation = (initialScope: typeof original) =>
        renderHook(
          scope =>
            useTerminalWindowCreation({
              windowId,
              workspaceId: scope.key.workspaceId,
              catalogScope: scope,
              destinationScope: scope,
              coordinator,
            }),
          {
            initialProps: initialScope,
            wrapper: ({ children }: { children: ReactNode }) =>
              createElement(QueryClientProvider, { client }, children),
          }
        );
      const { result, rerender, unmount } = renderCreation(original);
      try {
        const identity = { id: "client:web", attachmentToken: "viewer-token" };
        let creation!: Promise<typeof DEV_SERVER_TERMINAL>;
        act(() => {
          creation = result.current.mutateAsync(identity);
        });
        await waitFor(() =>
          expect(createTerminal).toHaveBeenCalledExactlyOnceWith(
            "ws-atlas",
            {},
            { profile: "work" },
            identity
          )
        );
        expect(result.current.isPending).toBe(true);
        if (change === "booting") {
          // Query can publish a live desktop before the shell's hydration effect.
          expect(runtime.getState().hydration).toBe("live");
          coordinator.reportAuthoritativeState();
          coordinator.completeHydration();
          expect(push).not.toHaveBeenCalled();
          expect(replace).not.toHaveBeenCalled();
        } else if (change === "switching") {
          // The switch barrier protects the incoming deep link before the passive rebind.
          coordinator.beginWorkspaceSwitch();
          coordinator.reportRouteMatch(initialRoute);
        } else if (change !== "unchanged") {
          act(() => {
            if (change === "unbound") runtime.unbind();
            else bind(other);
          });
          rerender(other);
          if (change === "return") {
            act(() => {
              bind(original);
            });
            rerender(original);
          }
        }
        await act(async () => {
          created.resolve(DEV_SERVER_TERMINAL);
          try {
            if (boundAtReply) {
              await Promise.race([sent.promise, creation]);
              expect(runtime.getState().snapshot?.revision).toBe(snapshot.revision);
              expect(runtime.getState().windows[windowId]).toMatchObject({
                instanceKey: DEV_SERVER_TERMINAL.id,
                route: createdRoute,
              });
              // An authoritative report can arrive under the optimistic projection.
              coordinator.reportAuthoritativeState();
              expect(push).not.toHaveBeenCalled();
              expect(replace).not.toHaveBeenCalled();
            }
          } finally {
            release.resolve();
            await creation;
          }
        });
        for (const key of readKeys(original))
          expect(client.getQueryState(key)?.isInvalidated).toBe(true);
        for (const key of readKeys(other))
          expect(client.getQueryState(key)?.isInvalidated).toBe(false);
        if (boundAtReply) {
          expect(executeWindowManagerCommand).toHaveBeenCalledExactlyOnceWith(
            "ws-atlas",
            "work",
            "client:web",
            snapshot.revision,
            {
              commandId: "window.navigate",
              payload: {
                window_id: windowId,
                instance_key: DEV_SERVER_TERMINAL.id,
                route: { pathname: `/terminal/${DEV_SERVER_TERMINAL.id}`, search: {} },
              },
            },
            expect.any(AbortSignal)
          );
          expect(runtime.getState().snapshot?.revision).toBe(snapshot.revision + 1);
          expect(runtime.getState().windows[windowId]).toMatchObject({
            instanceKey: DEV_SERVER_TERMINAL.id,
            route: createdRoute,
          });
        } else {
          expect(executeWindowManagerCommand).not.toHaveBeenCalled();
        }
        if (readyAtReply) {
          expect(push).toHaveBeenCalledOnce();
          coordinator.reportAuthoritativeState();
          expect(push).toHaveBeenCalledExactlyOnceWith(createdRoute);
          expect(replace).not.toHaveBeenCalled();
        } else {
          expect(push).not.toHaveBeenCalled();
          expect(replace).not.toHaveBeenCalled();
        }
        await waitFor(() => expect(result.current.isPending).toBe(false));
        expect(result.current.completedTerminal).toEqual(
          boundAtReply || change === "return" ? DEV_SERVER_TERMINAL : null
        );
        if (change === "switching") {
          act(() => {
            bind(other);
            coordinator.completeHydration();
          });
          rerender(other);
          expect(result.current.completedTerminal).toBeNull();
          expect(runtime.getState().client?.workspaceId).toBe(other.key.workspaceId);
          expect(runtime.getState().windows[windowId]?.route).toEqual(initialRoute);
          expect(executeWindowManagerCommand).toHaveBeenCalledOnce();
          expect(push).not.toHaveBeenCalled();
          expect(replace).not.toHaveBeenCalled();
        } else if (!readyAtReply && change !== "return") {
          act(() => {
            bind(original);
          });
          rerender(original);
          expect(result.current.completedTerminal).toEqual(DEV_SERVER_TERMINAL);
          expect(executeWindowManagerCommand).not.toHaveBeenCalled();
        }
        if (change === "workspace") {
          unmount();
          const remounted = renderCreation(original);
          try {
            expect(remounted.result.current.completedTerminal).toEqual(DEV_SERVER_TERMINAL);
            expect(createTerminal).toHaveBeenCalledOnce();
            expect(executeWindowManagerCommand).not.toHaveBeenCalled();
          } finally {
            remounted.unmount();
          }
        }
      } finally {
        unmount();
        runtime.unbind();
        runtime.stop();
        client.clear();
      }
    }
  );

  // Invariant: a slow read of the terminal list does not hold back the terminal of the window.
  it.each([
    { name: "a list", listed: [] },
    { name: "no list, because its first read failed", listed: undefined },
  ])("Should list the new terminal while $name is read again", async ({ listed }) => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const scope = terminalScope("ws-atlas", "work");
    const catalogKey = terminalKeys.catalog(scope.key);
    if (listed) client.setQueryData(catalogKey, listed);
    const observer = new QueryObserver(client, {
      queryKey: catalogKey,
      queryFn: () => new Promise<never>(() => undefined),
    });
    const stop = observer.subscribe(() => undefined);
    vi.mocked(createTerminal).mockResolvedValue(DEV_SERVER_TERMINAL);
    const { result, unmount } = renderHook(
      () =>
        useTerminalWindowCreation({
          windowId: "w-slow-list",
          workspaceId: "ws-atlas",
          catalogScope: scope,
          destinationScope: scope,
          coordinator: { userRetarget: vi.fn() } as unknown as RoutingCoordinator,
        }),
      {
        wrapper: ({ children }: { children: ReactNode }) =>
          createElement(QueryClientProvider, { client }, children),
      }
    );
    try {
      await act(async () => {
        await result.current.mutateAsync({ id: "client:web", attachmentToken: "viewer-token" });
      });
      expect(client.getQueryData(catalogKey)).toEqual([DEV_SERVER_TERMINAL]);
    } finally {
      unmount();
      stop();
      client.clear();
    }
  });

  // Invariant (#1606): the tab New opens for a worktree creates its terminal in that worktree,
  // and a worktree the daemon refused falls back to the project root on the next create.
  it("Should create the terminal in the worktree New chose, then the root after a refusal", async () => {
    const search = terminalNewTabSearch({ workspace: "ws-atlas" }, "wt-feature");
    expect(search).toMatchObject({ workspace: "ws-atlas", new: "1" });
    expect(terminalCreateWorktree(search)).toBe("wt-feature");
    expect(terminalCreateWorktree(terminalNewTabSearch({}, null))).toBeNull();

    const client = new QueryClient({ defaultOptions: { mutations: { retry: false } } });
    const scope = terminalScope("ws-atlas", "work");
    vi.mocked(createTerminal).mockRejectedValueOnce(
      new TerminalApiError("worktree gone", 404, "worktree_not_found")
    );
    vi.mocked(createTerminal).mockResolvedValue(DEV_SERVER_TERMINAL);
    const { result, unmount } = renderHook(
      () =>
        useTerminalWindowCreation({
          windowId: "w-worktree-terminal",
          workspaceId: "ws-atlas",
          catalogScope: scope,
          destinationScope: scope,
          coordinator: { userRetarget: vi.fn() } as unknown as RoutingCoordinator,
          worktree: terminalCreateWorktree(search),
        }),
      {
        wrapper: ({ children }: { children: ReactNode }) =>
          createElement(QueryClientProvider, { client }, children),
      }
    );
    try {
      const identity = { id: "client:web", attachmentToken: "viewer-token" };
      await act(async () => {
        await result.current.mutateAsync(identity).catch(() => undefined);
      });
      // The refusal reaches the window before the operator tries again.
      await waitFor(() => expect(result.current.refusal).not.toBeNull());
      expect(createTerminal).toHaveBeenLastCalledWith(
        "ws-atlas",
        { worktree: "wt-feature" },
        { profile: "work" },
        identity
      );
      await act(async () => {
        await result.current.mutateAsync(identity);
      });
      expect(createTerminal).toHaveBeenLastCalledWith(
        "ws-atlas",
        {},
        { profile: "work" },
        identity
      );
      // An explicit restart keeps its own checkout even after a refused New request.
      act(() =>
        result.current.restart(
          identity,
          {
            terminalId: DEV_SERVER_TERMINAL.id,
            worktreeId: "wt-api",
            cwd: "/checkout/api/src",
          },
          () => false
        )
      );
      await waitFor(() =>
        expect(createTerminal).toHaveBeenLastCalledWith(
          "ws-atlas",
          { worktree: "wt-api", cwd: "/checkout/api/src" },
          { profile: "work" },
          identity
        )
      );
      await waitFor(() => expect(result.current.isPending).toBe(false));

      // A shell of a session restarts in that session, or without it after the session is gone.
      const calls = vi.mocked(createTerminal).mock.calls.length;
      vi.mocked(createTerminal).mockRejectedValueOnce(
        new TerminalApiError("session gone", 409, "profile_session_conflict")
      );
      const owned = {
        terminalId: DEV_SERVER_TERMINAL.id,
        worktreeId: null,
        cwd: "/checkout",
        sessionId: "sess-atlas",
      };
      act(() => result.current.restart(identity, owned, () => false));
      await waitFor(() =>
        expect(
          vi
            .mocked(createTerminal)
            .mock.calls.slice(calls)
            .map(([, body]) => body)
        ).toEqual([{ cwd: "/checkout", session_id: "sess-atlas" }, { cwd: "/checkout" }])
      );
      await waitFor(() => expect(result.current.isPending).toBe(false));
      expect(result.current.refusal).toBeNull();
    } finally {
      unmount();
      client.clear();
    }
  });
});

import { terminalJournalQueryEnabled } from "../lib/terminal-window-journal";
import { terminalJournalUnlockLogic } from "@/systems/terminal/stores/terminal-journal-unlock-store";

describe("useTerminalWindowControllerState journal and recording host gates", () => {
  it("Should keep the journal query disabled until the journal is first opened", () => {
    expect(terminalJournalQueryEnabled("", false)).toBe(false);
    expect(terminalJournalQueryEnabled("ws-atlas", false)).toBe(false);
    expect(terminalJournalQueryEnabled("ws-atlas", true)).toBe(true);
  });

  it("Should preserve first-open state across window remounts without crossing workspaces", () => {
    const store = terminalJournalUnlockLogic.createStore();

    store.trigger.journalOpened({ workspaceId: "ws-atlas" });

    expect(store.getSnapshot().context.unlockedWorkspaces).toEqual({ "ws-atlas": true });
    expect(store.getSnapshot().context.unlockedWorkspaces["ws-other"]).toBeUndefined();
  });
});

describe("terminal window close lifecycle", () => {
  function setup() {
    const controller = new TerminalWindowClose();
    const guard = controller.guard("ws-close", new QueryClient());
    return { controller, guard };
  }

  const idle: TerminalActivity = { state: "idle", reasons: [], revision: "shell.1" };
  const second = { ...DEV_SERVER_TERMINAL, id: "idle-terminal", title: "Idle prompt" };
  const mixedGroup = [
    terminalWindow,
    { ...terminalWindow, id: "window:idle", instanceKey: second.id },
  ];

  it("Should close a verified idle shell on its own computer without a dialog", async () => {
    vi.mocked(fetchTerminalActivity).mockResolvedValue(idle);
    const { controller, guard } = setup();
    const remote = {
      ...terminalWindow,
      route: { ...terminalWindow.route, search: { computer: "remote-a" } },
    };
    const changes = vi.fn();
    const subscription = controller.confirmation.subscribe(changes);
    changes.mockClear();
    try {
      await expect(guard([remote], () => true)).resolves.toBe(true);
      expect(changes).not.toHaveBeenCalled();
      const profile = { profile: DEV_SERVER_TERMINAL.profile_name };
      expect(fetchTerminalActivity).toHaveBeenCalledExactlyOnceWith(
        "ws-close",
        DEV_SERVER_TERMINAL.id,
        profile,
        expect.any(AbortSignal),
        "remote-a"
      );
      expect(closeTerminal).toHaveBeenCalledExactlyOnceWith(
        "ws-close",
        DEV_SERVER_TERMINAL.id,
        profile,
        { ifIdleRevision: idle.revision },
        expect.any(AbortSignal),
        "remote-a"
      );
    } finally {
      subscription.unsubscribe();
    }
  });

  it.each([
    ["foreground_process", "Foreground process running"],
    ["subprocess", "Child process running"],
    ["shell_command", "Command in progress"],
    ["pending_input", "Waiting for input"],
    ["recording", "Recording in progress"],
    ["unverified", "Could not verify activity"],
  ] as const)(
    "Should explain %s before termination and let the operator cancel",
    async (reason, text) => {
      vi.mocked(fetchTerminalActivity).mockResolvedValue({
        state: reason === "unverified" ? "unknown" : "busy",
        reasons: [reason],
        revision: "shell.3",
      });
      const { controller, guard } = setup();
      const result = guard([terminalWindow], () => true);
      await waitFor(() => expect(controller.confirmation.get()).not.toBeNull());
      render(createElement(TerminalCloseDialog, { controller }));
      expect(await screen.findByText(text)).toBeVisible();
      expect(closeTerminal).not.toHaveBeenCalled();
      fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
      await expect(result).resolves.toBe(false);
      expect(closeTerminal).not.toHaveBeenCalled();
    }
  );

  it("Should localize a mixed group and keep its idle close conditional", async () => {
    const previous = getLocalePreference();
    const { controller, guard } = setup();
    vi.mocked(fetchTerminals).mockResolvedValue([DEV_SERVER_TERMINAL, second]);
    vi.mocked(fetchTerminalActivity).mockImplementation(async (_workspace, id) =>
      id === second.id ? idle : { state: "busy", reasons: ["recording"], revision: "busy.1" }
    );
    try {
      setLocalePreference("en");
      const result = guard(mixedGroup, () => true);
      await waitFor(() => expect(controller.confirmation.get()?.total).toBe(2));
      render(createElement(TerminalCloseDialog, { controller }));
      const dialog = await screen.findByRole("dialog", { name: "Close 2 terminals?" });
      expect(screen.getAllByRole("listitem")).toHaveLength(1);
      expect(screen.queryByText(second.title)).toBeNull();
      expect(dialog).toHaveTextContent("Recording in progress");
      act(() => setLocalePreference("pt-BR"));
      expect(dialog).toHaveAccessibleName("Fechar 2 terminais?");
      expect(dialog).toHaveTextContent("Gravação em andamento");
      expect(screen.getByRole("list", { name: "Terminais que exigem confirmação" })).toBeVisible();
      fireEvent.click(screen.getByRole("button", { name: "Encerrar e fechar" }));
      await expect(result).resolves.toBe(true);
      expect(closeTerminal).toHaveBeenCalledTimes(2);
      expect(closeTerminal).toHaveBeenCalledWith(
        "ws-close",
        second.id,
        { profile: second.profile_name },
        { ifIdleRevision: idle.revision },
        expect.any(AbortSignal)
      );
      expect(closeTerminal).toHaveBeenCalledWith(
        "ws-close",
        DEV_SERVER_TERMINAL.id,
        { profile: DEV_SERVER_TERMINAL.profile_name },
        "HUP",
        expect.any(AbortSignal)
      );
    } finally {
      act(() => setLocalePreference(previous));
    }
  });

  it("Should preserve the entire group when an idle member starts work during confirmation", async () => {
    vi.mocked(fetchTerminals).mockResolvedValue([DEV_SERVER_TERMINAL, second]);
    vi.mocked(fetchTerminalActivity)
      .mockResolvedValueOnce({ state: "busy", reasons: ["pending_input"], revision: "first.1" })
      .mockResolvedValueOnce(idle);
    const { controller, guard } = setup();
    const result = guard(mixedGroup, () => true);
    await waitFor(() => expect(controller.confirmation.get()?.items).toHaveLength(1));
    controller.confirmation.get()?.answer(true);
    await expect(result).resolves.toBe(false);
    expect(closeTerminal).not.toHaveBeenCalled();
    expect(toast.error).toHaveBeenCalledWith("Could not close terminal", {
      description: "The terminal changed while closing. Try again.",
    });
  });

  it.each([
    new TerminalApiError("activity changed", 409, "terminal_activity_changed"),
    new TerminalApiError("unknown field", 400, "invalid_request"),
  ])(
    "Should keep the window and never downgrade a rejected guard with status $status",
    async error => {
      vi.mocked(fetchTerminalActivity).mockResolvedValue(idle);
      vi.mocked(closeTerminal).mockRejectedValueOnce(error);
      const { controller, guard } = setup();
      await expect(guard([terminalWindow], () => true)).resolves.toBe(false);
      expect(controller.confirmation.get()).toBeNull();
      expect(closeTerminal).toHaveBeenCalledExactlyOnceWith(
        "ws-close",
        DEV_SERVER_TERMINAL.id,
        { profile: DEV_SERVER_TERMINAL.profile_name },
        { ifIdleRevision: idle.revision },
        expect.any(AbortSignal)
      );
      expect(toast.error).toHaveBeenCalledWith("Could not close terminal", {
        description:
          error.status === 409
            ? "The terminal changed while closing. Try again."
            : "CompozyOS could not confirm an idle prompt. Try closing the terminal again.",
      });
    }
  );

  it.each([401, 403])(
    "Should stop without confirmation when inspection returns %i",
    async status => {
      vi.mocked(fetchTerminalActivity).mockRejectedValue(
        new TerminalApiError("denied", status, "forbidden")
      );
      const { controller, guard } = setup();
      await expect(guard([terminalWindow], () => true)).resolves.toBe(false);
      expect(controller.confirmation.get()).toBeNull();
      expect(closeTerminal).not.toHaveBeenCalled();
    }
  );

  it.each([
    new TerminalProtocolError(404),
    new TypeError("network"),
    new DOMException("timeout", "TimeoutError"),
    new TerminalApiError("unavailable", 503, "service_unavailable"),
  ])("Should require explicit confirmation when activity is unavailable (%s)", async error => {
    vi.mocked(fetchTerminalActivity).mockRejectedValue(error);
    const { controller, guard } = setup();
    const result = guard([terminalWindow], () => true);
    await waitFor(() =>
      expect(controller.confirmation.get()?.items[0]?.reasons).toEqual(["unverified"])
    );
    expect(closeTerminal).not.toHaveBeenCalled();
    controller.confirmation.get()?.answer(true);
    await expect(result).resolves.toBe(true);
    expect(closeTerminal).toHaveBeenCalledExactlyOnceWith(
      "ws-close",
      DEV_SERVER_TERMINAL.id,
      { profile: DEV_SERVER_TERMINAL.profile_name },
      "HUP",
      expect.any(AbortSignal)
    );
  });

  it("Should refuse a mixed group if the idle recheck times out", async () => {
    const { controller, guard } = setup();
    vi.mocked(fetchTerminals).mockResolvedValue([DEV_SERVER_TERMINAL, second]);
    vi.mocked(fetchTerminalActivity)
      .mockResolvedValueOnce({ state: "busy", reasons: ["recording"], revision: "busy.1" })
      .mockResolvedValueOnce(idle)
      .mockRejectedValueOnce(new TypeError("network"));
    const result = guard(mixedGroup, () => true);
    await waitFor(() => expect(controller.confirmation.get()?.total).toBe(2));
    controller.confirmation.get()?.answer(true);
    await expect(result).resolves.toBe(false);
    expect(closeTerminal).not.toHaveBeenCalled();
  });

  it("Should refuse a replacement with the same ID and profile but a later creation time", async () => {
    vi.mocked(fetchTerminalActivity).mockResolvedValue(idle);
    vi.mocked(fetchTerminals)
      .mockResolvedValueOnce([DEV_SERVER_TERMINAL])
      .mockResolvedValueOnce([{ ...DEV_SERVER_TERMINAL, created_at: "2026-12-21T10:01:00Z" }]);
    const { guard } = setup();
    await expect(guard([terminalWindow], () => true)).resolves.toBe(false);
    expect(closeTerminal).not.toHaveBeenCalled();
  });

  it.each([null, "ws-desktop"])(
    "Should close a mixed bound group from desktop %s",
    async desktop => {
      const project = { ...DEV_SERVER_TERMINAL, workspace_id: "ws-bound" };
      const user = { ...DEV_SERVER_TERMINAL, id: "user-terminal", workspace_id: "" };
      vi.mocked(fetchTerminals).mockImplementation(async workspace =>
        workspace === "ws-bound" ? [project] : [user]
      );
      const controller = new TerminalWindowClose();
      const client = new QueryClient();
      const affectedKeys = [
        terminalKeys.catalog({ workspaceId: "ws-bound", profileKey: "default" }),
        terminalKeys.catalog({ workspaceId: "@user", profileKey: "default" }),
        terminalKeys.aggregate("", "default"),
        terminalKeys.aggregate("@user,ws-bound", "default"),
      ];
      const unrelated = terminalKeys.catalog({ workspaceId: "ws-other", profileKey: "default" });
      for (const key of [...affectedKeys, unrelated]) client.setQueryData(key, []);
      const guard = controller.guard(desktop, client);
      const bound = (id: string, workspace: string) => ({
        ...terminalWindow,
        instanceKey: id,
        route: { ...terminalWindow.route, search: { workspace } },
      });
      const result = guard([bound(project.id, "ws-bound"), bound(user.id, "@user")], () => true);
      await waitFor(() =>
        expect(controller.confirmation.get()?.items.map(item => item.terminal)).toEqual([
          project,
          user,
        ])
      );
      controller.confirmation.get()?.answer(true);
      await expect(result).resolves.toBe(true);
      for (const key of affectedKeys) expect(client.getQueryState(key)?.isInvalidated).toBe(true);
      expect(client.getQueryState(unrelated)?.isInvalidated).toBe(false);
      expect(closeTerminal).toHaveBeenCalledWith(
        "ws-bound",
        project.id,
        { profile: project.profile_name },
        "HUP",
        expect.any(AbortSignal)
      );
      expect(closeTerminal).toHaveBeenCalledWith(
        "@user",
        user.id,
        { profile: user.profile_name },
        "HUP",
        expect.any(AbortSignal)
      );
    }
  );

  it("Should close a missing bound terminal from All projects without confirmation", async () => {
    vi.mocked(fetchTerminals).mockResolvedValue([]);
    const controller = new TerminalWindowClose();
    const guard = controller.guard(null, new QueryClient());
    await expect(
      guard(
        [
          {
            ...terminalWindow,
            route: { ...terminalWindow.route, search: { workspace: "ws-bound" } },
          },
        ],
        () => true
      )
    ).resolves.toBe(true);
    expect(controller.confirmation.get()).toBeNull();
    expect(closeTerminal).not.toHaveBeenCalled();
    expect(toast.error).not.toHaveBeenCalled();
  });

  it("Should close an unbound terminal window under All projects unless it is creating one", async () => {
    // Invariant: a window opened by id without its project, whose terminal the
    // aggregate never resolved, closes view-only — never trapped — but holds while
    // its launcher is creating a terminal for it (#1712).
    const client = new QueryClient();
    const controller = new TerminalWindowClose();
    const guard = controller.guard(GLOBAL_DESKTOP_WORKSPACE_ID, client);
    await expect(guard([terminalWindow], () => true)).resolves.toBe(true);
    expect(controller.confirmation.get()).toBeNull();
    expect(fetchTerminals).not.toHaveBeenCalled();
    expect(toast.error).not.toHaveBeenCalled();

    let fail!: (error: Error) => void;
    const creation = client
      .getMutationCache()
      .build(client, {
        mutationKey: terminalAggregateCreateKey(terminalWindow.id),
        mutationFn: () =>
          new Promise((_resolve, reject) => {
            fail = reject;
          }),
      })
      .execute(undefined)
      .catch(() => undefined);
    await waitFor(() => expect(fail).toBeDefined());
    await expect(guard([terminalWindow], () => true)).resolves.toBe(false);
    fail(new Error("create unavailable"));
    await creation;
    await expect(guard([terminalWindow], () => true)).resolves.toBe(true);
    expect(closeTerminal).not.toHaveBeenCalled();
  });

  it("Should keep a terminal-showing window closable while it opens another", async () => {
    vi.mocked(fetchTerminals).mockResolvedValue([]);
    const client = new QueryClient();
    const creation = client
      .getMutationCache()
      .build(client, {
        mutationKey: terminalWindowCreateKey(terminalWindow.id),
        mutationFn: () => new Promise(() => {}),
      })
      .execute(undefined)
      .catch(() => undefined);
    const guard = new TerminalWindowClose().guard("ws-close", client);
    await expect(guard([terminalWindow], () => true)).resolves.toBe(true);
    void creation;
  });

  it("Should hold an unbound terminal window until the partition is known", async () => {
    // The view-only close is for the All projects aggregate only; an unknown
    // partition may hide a running terminal that deserves its confirmation.
    const guard = new TerminalWindowClose().guard(null, new QueryClient());
    await expect(guard([terminalWindow], () => true)).resolves.toBe(false);
    expect(toast.error).toHaveBeenCalled();
    expect(closeTerminal).not.toHaveBeenCalled();
  });

  it("Should leave process and window intact when confirmation is canceled", async () => {
    const { controller, guard } = setup();
    const result = guard([terminalWindow], () => true);
    await waitFor(() => expect(controller.confirmation.get()).not.toBeNull());
    controller.cancel();
    await expect(result).resolves.toBe(false);
    expect(closeTerminal).not.toHaveBeenCalled();
  });

  it("Should close only selected running terminals using their exact workspace and profile", async () => {
    const other = { ...DEV_SERVER_TERMINAL, id: "unrelated" };
    vi.mocked(fetchTerminals).mockResolvedValue([DEV_SERVER_TERMINAL, other]);
    const { controller, guard } = setup();
    const result = guard([terminalWindow], () => true);
    await waitFor(() =>
      expect(controller.confirmation.get()?.items.map(item => item.terminal)).toEqual([
        DEV_SERVER_TERMINAL,
      ])
    );
    controller.confirmation.get()?.answer(true);
    await expect(result).resolves.toBe(true);
    expect(closeTerminal).toHaveBeenCalledExactlyOnceWith(
      "ws-close",
      DEV_SERVER_TERMINAL.id,
      { profile: DEV_SERVER_TERMINAL.profile_name },
      "HUP",
      expect.any(AbortSignal)
    );
  });

  it.each(["ws-other", null])(
    "Should retain pending creation when rebinding to workspace %s",
    async workspaceId => {
      const client = new QueryClient();
      const controller = new TerminalWindowClose();
      let fail!: (error: Error) => void;
      const mutation = client.getMutationCache().build(client, {
        mutationKey: terminalWindowCreateKey(terminalWindow.id),
        mutationFn: () =>
          new Promise((_resolve, reject) => {
            fail = reject;
          }),
      });
      const creation = mutation.execute(undefined).catch(() => undefined);
      await waitFor(() => expect(fail).toBeDefined());
      const guard = controller.guard("ws-close", client);
      const launcher = { ...terminalWindow, instanceKey: null };
      await expect(guard([launcher], () => true)).resolves.toBe(false);
      // The launcher keeps its identity while workspace/profile selection changes.
      // Its initiating mutation must remain visible to the new shell guard.
      controller.cancel();
      const rebound = controller.guard(workspaceId, client);
      await expect(rebound([launcher], () => true)).resolves.toBe(false);
      await expect(rebound([{ ...launcher, id: "another-window" }], () => true)).resolves.toBe(
        true
      );
      fail(new Error("create unavailable"));
      await creation;
      await expect(rebound([launcher], () => true)).resolves.toBe(true);
      expect(closeTerminal).not.toHaveBeenCalled();
    }
  );

  it("Should await all concurrent closes after partial failure before allowing a fresh retry", async () => {
    const second = { ...DEV_SERVER_TERMINAL, id: "second", profile_name: "second-profile" };
    vi.mocked(fetchTerminals).mockResolvedValue([DEV_SERVER_TERMINAL, second]);
    let rejectFirst!: (error: Error) => void;
    let resolveSecond!: (exit: typeof terminalExit) => void;
    vi.mocked(closeTerminal)
      .mockReturnValueOnce(
        new Promise((_resolve, reject) => {
          rejectFirst = reject;
        })
      )
      .mockReturnValueOnce(
        new Promise(resolve => {
          resolveSecond = resolve;
        })
      );
    const { controller, guard } = setup();
    const windows = [
      terminalWindow,
      { ...terminalWindow, id: "window:second", instanceKey: second.id },
    ];
    const settled = vi.fn();
    const result = guard(windows, () => true).then(settled);
    await waitFor(() => expect(controller.confirmation.get()).not.toBeNull());
    controller.confirmation.get()?.answer(true);
    await waitFor(() => expect(closeTerminal).toHaveBeenCalledTimes(2));
    await act(async () => {
      rejectFirst(new Error("first close refused"));
    });
    expect(settled).not.toHaveBeenCalled();
    expect(toast.error).not.toHaveBeenCalled();
    resolveSecond(terminalExit);
    await result;
    expect(settled).toHaveBeenCalledExactlyOnceWith(false);
    expect(toast.error).toHaveBeenCalledWith("Could not close terminal", {
      description: "first close refused",
    });

    vi.mocked(fetchTerminals).mockResolvedValue([
      DEV_SERVER_TERMINAL,
      { ...second, state: "exited" },
    ]);
    const retry = guard(windows, () => true);
    await waitFor(() =>
      expect(controller.confirmation.get()?.items.map(item => item.terminal)).toEqual([
        DEV_SERVER_TERMINAL,
      ])
    );
    controller.confirmation.get()?.answer(true);
    await expect(retry).resolves.toBe(true);
    expect(closeTerminal).toHaveBeenCalledTimes(3);
    expect(closeTerminal).toHaveBeenLastCalledWith(
      "ws-close",
      DEV_SERVER_TERMINAL.id,
      { profile: DEV_SERVER_TERMINAL.profile_name },
      "HUP",
      expect.any(AbortSignal)
    );
  });

  it("Should reject the complete batch before terminating any unconfirmed profile", async () => {
    const second = { ...DEV_SERVER_TERMINAL, id: "second" };
    vi.mocked(fetchTerminals).mockResolvedValue([DEV_SERVER_TERMINAL, second]);
    const { controller, guard } = setup();
    const result = guard(
      [terminalWindow, { ...terminalWindow, id: "window:second", instanceKey: second.id }],
      () => true
    );
    await waitFor(() => expect(controller.confirmation.get()).not.toBeNull());
    vi.mocked(fetchTerminals).mockResolvedValue([
      DEV_SERVER_TERMINAL,
      { ...second, profile_name: "changed" },
    ]);
    controller.confirmation.get()?.answer(true);
    await expect(result).resolves.toBe(false);
    expect(closeTerminal).not.toHaveBeenCalled();
  });

  it.each(["exited", "missing"])(
    "Should close an %s terminal window without warning",
    async state => {
      vi.mocked(fetchTerminals).mockResolvedValue(
        state === "missing" ? [] : [{ ...DEV_SERVER_TERMINAL, state: "exited" }]
      );
      const { controller, guard } = setup();
      await expect(guard([terminalWindow], () => true)).resolves.toBe(true);
      expect(controller.confirmation.get()).toBeNull();
      expect(closeTerminal).not.toHaveBeenCalled();
    }
  );

  it.each([
    ["deletes the record", undefined, true],
    [
      "finds the record already deleted",
      new TerminalApiError("not found", 404, "terminal_not_found"),
      true,
    ],
    [
      "finds that another client ran it again",
      new TerminalApiError("run changed", 409, "terminal_run_changed"),
      false,
    ],
  ])(
    "Should close the window of a terminal that a restart ended when it %s",
    async (_case, error, closed) => {
      const ended = endedByRestart({}, { id: DEV_SERVER_TERMINAL.id, run: 3 });
      vi.mocked(fetchTerminals).mockResolvedValue([ended]);
      if (error) vi.mocked(dismissTerminalRecord).mockRejectedValueOnce(error);
      const { controller, guard } = setup();
      await expect(guard([terminalWindow], () => true)).resolves.toBe(closed);
      expect(dismissTerminalRecord).toHaveBeenCalledExactlyOnceWith(
        "ws-close",
        ended.id,
        3,
        { profile: ended.profile_name },
        expect.any(AbortSignal)
      );
      expect(controller.confirmation.get()).toBeNull();
      expect(fetchTerminalActivity).not.toHaveBeenCalled();
      expect(closeTerminal).not.toHaveBeenCalled();
    }
  );

  it("Should re-read a terminal that exits while the dialog is open", async () => {
    const { controller, guard } = setup();
    const result = guard([terminalWindow], () => true);
    await waitFor(() => expect(controller.confirmation.get()).not.toBeNull());
    vi.mocked(fetchTerminals).mockResolvedValue([{ ...DEV_SERVER_TERMINAL, state: "exited" }]);
    controller.confirmation.get()?.answer(true);
    await expect(result).resolves.toBe(true);
    expect(closeTerminal).not.toHaveBeenCalled();
  });

  it("Should abandon termination after the window or workspace changes", async () => {
    let current = true;
    const { controller, guard } = setup();
    const result = guard([terminalWindow], () => current);
    await waitFor(() => expect(controller.confirmation.get()).not.toBeNull());
    current = false;
    controller.confirmation.get()?.answer(true);
    await expect(result).resolves.toBe(false);
    expect(closeTerminal).not.toHaveBeenCalled();
  });

  it.each([
    new Error("close refused"),
    new TerminalApiError("unavailable", 503, "service_unavailable"),
  ])("Should surface termination failure and allow a fresh retry", async error => {
    const { controller, guard } = setup();
    vi.mocked(closeTerminal).mockRejectedValueOnce(error);
    const result = guard([terminalWindow], () => true);
    await waitFor(() => expect(controller.confirmation.get()).not.toBeNull());
    controller.confirmation.get()?.answer(true);
    await expect(result).resolves.toBe(false);
    expect(toast.error).toHaveBeenCalledWith("Could not close terminal", expect.any(Object));
    const retry = guard([terminalWindow], () => true);
    await waitFor(() => expect(controller.confirmation.get()).not.toBeNull());
    controller.confirmation.get()?.answer(true);
    await expect(retry).resolves.toBe(true);
  });

  it("Should tolerate a terminal removed between the final read and close", async () => {
    vi.mocked(closeTerminal).mockRejectedValue(
      new TerminalApiError("missing", 404, "terminal_not_found")
    );
    const { controller, guard } = setup();
    const result = guard([terminalWindow], () => true);
    await waitFor(() => expect(controller.confirmation.get()).not.toBeNull());
    controller.confirmation.get()?.answer(true);
    await expect(result).resolves.toBe(true);
  });

  it("Should preserve a window when the daemon cannot prove its terminal state", async () => {
    vi.mocked(fetchTerminals).mockRejectedValue(new Error("offline"));
    const { guard } = setup();
    await expect(guard([terminalWindow], () => true)).resolves.toBe(false);
    expect(closeTerminal).not.toHaveBeenCalled();
  });

  it("Should close other apps without touching the terminal API", async () => {
    const { guard } = setup();
    await expect(guard([{ ...terminalWindow, app: "loops" }], () => true)).resolves.toBe(true);
    expect(fetchTerminals).not.toHaveBeenCalled();
  });
});

// Invariant (W-20): an unbound Terminal window on the All projects desktop is the Terminal
// launcher — running terminals with project badges, never exited ones — and opening one, or a new
// one in the project the operator picks, binds this window to that terminal's own scope in place
// (route `workspace`).
describe("terminal window under All projects", () => {
  const workspaces = [{ id: "ws-atlas", name: "atlas" }];
  const userTerminal = { ...DEV_SERVER_TERMINAL, id: "term-user", title: "home", workspace_id: "" };
  const exitedTerminal = { ...DEV_SERVER_TERMINAL, id: "term-exited", state: "exited" as const };

  function renderAggregate(
    overrides: {
      requestedId?: string | null;
      terminals?: (typeof DEV_SERVER_TERMINAL)[];
    } = {}
  ) {
    const coordinator = { userRetarget: vi.fn().mockResolvedValue(undefined) };
    render(
      createElement(
        QueryClientProvider,
        { client: new QueryClient() },
        createElement(TerminalAggregateLocation, {
          windowId: "w-terminal",
          catalog: {
            data: overrides.terminals ?? [DEV_SERVER_TERMINAL, userTerminal, exitedTerminal],
            error: null,
            isPending: false,
            refetch: vi.fn(),
          },
          coordinator,
          requestedId: overrides.requestedId ?? null,
          workspaces,
          profile: "work",
          readOnly: false,
          viewer: { id: "client:web", attachmentToken: "token" },
        })
      )
    );
    return coordinator;
  }

  it("Should name each running terminal's project and open it bound to that scope", () => {
    const coordinator = renderAggregate();
    fireEvent.click(screen.getByTestId("terminal-launcher-idle"));
    const row = screen.getByTestId(`terminal-launcher-running-${DEV_SERVER_TERMINAL.id}`);
    expect(row).toHaveTextContent("atlas");
    expect(screen.getByTestId("terminal-launcher-running-term-user")).toHaveTextContent("User");
    expect(screen.queryByTestId("terminal-launcher-running-term-exited")).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId("terminal-launcher-running-term-user"));
    expect(coordinator.userRetarget).toHaveBeenCalledWith("w-terminal", {
      app: "terminal",
      instanceKey: "term-user",
      route: { pathname: "/terminal/term-user", search: { workspace: "@user" } },
    });
  });

  it("Should bind a terminal opened by id once the aggregate names its project", async () => {
    const coordinator = renderAggregate({ requestedId: DEV_SERVER_TERMINAL.id });
    await waitFor(() =>
      expect(coordinator.userRetarget).toHaveBeenCalledWith(
        "w-terminal",
        expect.objectContaining({
          instanceKey: DEV_SERVER_TERMINAL.id,
          route: expect.objectContaining({ search: { workspace: "ws-atlas" } }),
        })
      )
    );
  });

  it("Should open a new terminal in the chosen project and bind to it", async () => {
    vi.mocked(createTerminal).mockResolvedValue({ ...DEV_SERVER_TERMINAL, id: "term-new" });
    const coordinator = renderAggregate();
    fireEvent.click(screen.getByTestId("terminal-launcher-new-ws-atlas"));

    await waitFor(() =>
      expect(createTerminal).toHaveBeenCalledWith(
        "ws-atlas",
        {},
        { profile: "work" },
        { id: "client:web", attachmentToken: "token" }
      )
    );
    await waitFor(() =>
      expect(coordinator.userRetarget).toHaveBeenCalledWith(
        "w-terminal",
        expect.objectContaining({
          instanceKey: "term-new",
          route: { pathname: "/terminal/term-new", search: { workspace: "ws-atlas" } },
        })
      )
    );
  });
});

describe("terminal window resolution read", () => {
  const terminalPath = `/terminal/${DEV_SERVER_TERMINAL.id}`;

  function windowsHost() {
    // Production's stale time: a catalog another window just read is still fresh.
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: 30_000 }, mutations: { retry: false } },
    });
    const windows: Record<string, { app: string; instanceKey: string | null; route: unknown }> = {};
    const projection = createWindowManagerProjectionAtom({
      windows,
      client: null,
      clientAttachmentToken: null,
    } as unknown as OsDesktopRuntimeStore);
    const shell = { projection, manager: {}, coordinator: {} } as unknown as OsShellHandle;
    const wrapper = ({ children }: { children: ReactNode }) =>
      createElement(
        QueryClientProvider,
        { client },
        createElement(
          OsShellContext.Provider,
          { value: shell },
          createElement(
            WindowDataBindingContext.Provider,
            { value: { partition: "ws-atlas", binding: null } },
            children
          )
        )
      );
    const mount = (windowId: string, pathname: string, search: Record<string, unknown> = {}) => {
      const instanceKey = pathname === "/terminal" ? null : DEV_SERVER_TERMINAL.id;
      act(() => {
        projection.set({
          ...projection.get(),
          windows: {
            ...projection.get().windows,
            [windowId]: { app: "terminal", instanceKey, route: { pathname, search } },
          },
        } as OsDesktopRuntimeStore);
      });
      return renderHook(() => useTerminalWindowControllerState(windowId), { wrapper });
    };
    return { mount };
  }

  it("Should read the catalog for an id-less window mounted while another window's read is fresh", async () => {
    const { mount } = windowsHost();
    const named = mount("w-named", terminalPath);
    await waitFor(() => expect(named.result.current.catalog.isSuccess).toBe(true));
    expect(fetchTerminals).toHaveBeenCalledTimes(1);

    // The head's New terminal: a fresh window on the id-less route.
    const fresh = mount("w-new", "/terminal", { new: "1" });
    await waitFor(() => expect(fresh.result.current.catalog.isFetchedAfterMount).toBe(true));
    expect(fetchTerminals).toHaveBeenCalledTimes(2);
    expect(fresh.result.current.createRequested).toBe(true);
  });

  it("Should not force a catalog read for a window whose route names its terminal", async () => {
    const { mount } = windowsHost();
    const first = mount("w-first", terminalPath);
    await waitFor(() => expect(first.result.current.catalog.isSuccess).toBe(true));
    expect(fetchTerminals).toHaveBeenCalledTimes(1);

    const second = mount("w-second", terminalPath);
    await act(async () => {
      await Promise.resolve();
    });
    expect(second.result.current.catalog.data).toEqual([DEV_SERVER_TERMINAL]);
    expect(second.result.current.catalog.isFetchedAfterMount).toBe(false);
    expect(fetchTerminals).toHaveBeenCalledTimes(1);
  });
});
