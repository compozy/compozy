// Suite: upgrade notice
// Invariant: the notice shows while the snapshot's `migration` reports an unacknowledged failed
// migration; a successful one shows nothing inline (the bell announces it); dismissing posts `ack`
// and hides it at once without coming back before or after the frame; a snapshot without
// `migration` (another client's ack) hides it; a failed migration offers Retry and shows "Retrying" while it runs; a retry the
// daemon would refuse because the layout changed since the failure (or a 409 that still arrives)
// is offered as a confirmed "Replace current layout": confirming sends `replace: true` once,
// cancelling sends nothing (US-017.AC-6, EC-6, EC-8; operator decision Q1 — a).
// The agent reach notice shows while the daemon lists `agent_reach`, and one answer removes it.
// Owning layer: OsUpgradeNotice + useOsUpgradeNotice over the shell projection of the cached
// snapshot. Boundary OUT: the migration HTTP adapter (mocked at the I/O boundary); the stream's
// same-revision frame handling is owned by the stream hook suite.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, render, screen, renderHook, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type * as React from "react";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { resetProfileViews, setProfileView } from "@/systems/profiles";
import { handlers as profileHandlers } from "@/systems/profiles/mocks";
import { settingsKeys } from "@/systems/settings";
import { projectHookFixture } from "@/systems/settings/mocks/project-declaration-fixtures";
import { setActiveWorkspaceId } from "@/systems/workspace";
import { handlers as workspaceHandlers, primaryWorkspaceFixture } from "@/systems/workspace/mocks";

import { WindowManagerApiError } from "../../adapters/window-manager-api";
import { DeskProfileContext } from "../../contexts/desk-profile-context";
import { OsShellContext, type OsShellHandle } from "../../contexts/os-shell-context";
import type { OsDesktopRuntimeStore } from "../../lib/os-types";
import { createWindowManagerProjectionAtom } from "../../lib/window-manager-projection";
import { windowManagerKeys } from "../../lib/window-manager-query";
import type {
  WindowManagerMigrationStatus,
  WindowManagerSnapshot,
} from "../../lib/window-manager-types";
import { deriveUpgradeNoticeState } from "../../hooks/use-os-upgrade-notice";
import { useProjectApprovalNotice } from "../../hooks/use-project-approval-notice";
import { projectApprovalNoticeStore } from "../../stores/project-approval-notice-store";
import { AgentReachNotice, OsUpgradeNotice } from "../os-upgrade-notice";

const api = vi.hoisted(() => ({ updateWindowManagerMigration: vi.fn() }));

vi.mock("../../adapters/window-manager-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/window-manager-api")>()),
  updateWindowManagerMigration: api.updateWindowManagerMigration,
}));

const SNAPSHOT_KEY = windowManagerKeys.snapshot("workspace:test", "default");
/** The revision of the rendered snapshot; a failure left at it can still be retried plainly. */
const REVISION = 7;

const SUMMARY = {
  desktops: 2,
  tabs: 7,
  windows: 9,
  floatingToTabs: 3,
  minimizedToTabs: 2,
  islandsMerged: 1,
  pinsDropped: 1,
  zoomDesktopsMerged: 0,
};

function status(
  overrides: Partial<WindowManagerMigrationStatus> = {}
): WindowManagerMigrationStatus {
  return {
    state: "migrated",
    fromVersion: 5,
    at: "2026-11-12T15:00:00Z",
    acknowledged: false,
    summary: SUMMARY,
    error: null,
    failureRevision: null,
    ...overrides,
  };
}

function snapshotWith(migration: WindowManagerMigrationStatus | null): WindowManagerSnapshot {
  return { workspaceId: "workspace:test", revision: REVISION, migration } as WindowManagerSnapshot;
}

function failedStatus(failureRevision: number): WindowManagerMigrationStatus {
  return status({
    state: "failed",
    summary: null,
    error: { code: "window_manager_invalid_snapshot", path: null, message: "bad tree" },
    failureRevision,
  });
}

/** The shell projection follows the cached snapshot, as the runtime publishes it. */
function renderNotice(migration: WindowManagerMigrationStatus | null) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  queryClient.setQueryData(SNAPSHOT_KEY, snapshotWith(migration));
  const view = () =>
    ({ snapshot: queryClient.getQueryData(SNAPSHOT_KEY) ?? null }) as OsDesktopRuntimeStore;
  const projection = createWindowManagerProjectionAtom(view());
  queryClient.getQueryCache().subscribe(() => projection.set(view()));
  const shell = { projection } as unknown as OsShellHandle;
  const wrapper = ({ children }: { children: React.ReactNode }) => (
    <QueryClientProvider client={queryClient}>
      <OsShellContext.Provider value={shell}>
        <DeskProfileContext value="default">{children}</DeskProfileContext>
      </OsShellContext.Provider>
    </QueryClientProvider>
  );
  /** A `snapshot` frame at the same revision, as the stream applies it. */
  const frame = (next: WindowManagerMigrationStatus | null) =>
    act(() => {
      queryClient.setQueryData(SNAPSHOT_KEY, snapshotWith(next));
    });
  return { ...render(<OsUpgradeNotice />, { wrapper }), frame };
}

beforeEach(() => {
  api.updateWindowManagerMigration.mockReset();
});

describe("deriveUpgradeNoticeState", () => {
  const idle = { revision: REVISION, acknowledging: false, retrying: false, refusedAt: null };

  it("Should show nothing inline for no migration, a success or an acknowledged failure", () => {
    expect(deriveUpgradeNoticeState({ ...idle, migration: null })).toBeNull();
    expect(deriveUpgradeNoticeState({ ...idle, migration: status() })).toBeNull();
    expect(
      deriveUpgradeNoticeState({
        ...idle,
        migration: { ...failedStatus(REVISION), acknowledged: true },
      })
    ).toBeNull();
  });

  it("Should hide a failure while its dismissal is in flight, even during a retry", () => {
    expect(
      deriveUpgradeNoticeState({
        ...idle,
        migration: failedStatus(REVISION),
        acknowledging: true,
        retrying: true,
      })
    ).toBeNull();
  });

  it("Should read a failure as retrying, refused by revision, refused by a 409, or plain", () => {
    const failed = failedStatus(REVISION);
    expect(deriveUpgradeNoticeState({ ...idle, migration: failed, retrying: true })).toBe(
      "retrying"
    );
    expect(deriveUpgradeNoticeState({ ...idle, migration: failedStatus(REVISION - 3) })).toBe(
      "layout-changed"
    );
    expect(deriveUpgradeNoticeState({ ...idle, migration: failed, refusedAt: failed.at })).toBe(
      "layout-changed"
    );
    expect(
      deriveUpgradeNoticeState({ ...idle, migration: failed, refusedAt: "2026-11-12T14:00:00Z" })
    ).toBe("failed");
    expect(deriveUpgradeNoticeState({ ...idle, migration: failed, revision: null })).toBe("failed");
  });
});

describe("OsUpgradeNotice", () => {
  it("Should show nothing inline for a successful conversion", () => {
    const { container } = renderNotice(status());

    expect(container.querySelector('[data-slot="os-upgrade-notice"]')).toBeNull();
    expect(screen.queryByText("Your windows are now tabs")).toBeNull();
  });

  it("Should show a failure until dismissed, then hide at once and stay hidden after the frame", async () => {
    const user = userEvent.setup();
    let finishAck: (value: WindowManagerMigrationStatus) => void = () => {};
    api.updateWindowManagerMigration.mockReturnValue(
      new Promise(resolve => {
        finishAck = resolve;
      })
    );
    const { frame } = renderNotice(failedStatus(REVISION));

    expect(screen.getByText("We could not move your layout to tabs")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(api.updateWindowManagerMigration).toHaveBeenCalledWith(
      "workspace:test",
      "default",
      "ack"
    );
    // Hidden while the ack is in flight, and still hidden once it settles before the frame.
    expect(screen.queryByText("We could not move your layout to tabs")).toBeNull();
    await act(async () => finishAck({ ...failedStatus(REVISION), acknowledged: true }));
    expect(screen.queryByText("We could not move your layout to tabs")).toBeNull();
    frame(null);
    expect(screen.queryByText("We could not move your layout to tabs")).toBeNull();
  });

  it("Should hide when a same-revision snapshot arrives without a migration", () => {
    const { frame } = renderNotice(failedStatus(REVISION));
    expect(screen.getByText("We could not move your layout to tabs")).toBeInTheDocument();

    frame(null);
    expect(screen.queryByText("We could not move your layout to tabs")).toBeNull();
    expect(screen.queryByRole("button", { name: "Dismiss" })).toBeNull();
  });

  it("Should show the failure when a snapshot reports a failed, unacknowledged migration", () => {
    const { frame } = renderNotice(null);
    expect(screen.queryByRole("button", { name: "Dismiss" })).toBeNull();

    frame(failedStatus(REVISION));
    expect(screen.getByText("We could not move your layout to tabs")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
  });

  it("Should offer Retry on a failed migration and show it running", async () => {
    const user = userEvent.setup();
    const failed = failedStatus(REVISION);
    let finishRetry: (value: WindowManagerMigrationStatus) => void = () => {};
    api.updateWindowManagerMigration.mockReturnValue(
      new Promise(resolve => {
        finishRetry = resolve;
      })
    );
    renderNotice(failed);

    expect(screen.getByText("We could not move your layout to tabs")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(api.updateWindowManagerMigration).toHaveBeenCalledWith(
      "workspace:test",
      "default",
      "retry",
      { replace: false }
    );
    expect(await screen.findByRole("button", { name: "Retrying" })).toBeDisabled();

    // A conversion that succeeds leaves the inline notice for the bell.
    await act(async () => finishRetry(status()));
    expect(screen.queryByText("We could not move your layout to tabs")).toBeNull();
    expect(screen.queryByText("Your windows are now tabs")).toBeNull();
  });

  it("Should offer a confirmed replace when the layout changed after the failure, sending replace once", async () => {
    const user = userEvent.setup();
    let finishReplace: (value: WindowManagerMigrationStatus) => void = () => {};
    api.updateWindowManagerMigration.mockReturnValue(
      new Promise(resolve => {
        finishReplace = resolve;
      })
    );
    renderNotice(failedStatus(REVISION - 3));

    expect(screen.getByText("We could not move your layout to tabs")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
    await user.click(screen.getByRole("button", { name: "Replace current layout" }));
    expect(screen.getByText("Replace current layout?")).toBeInTheDocument();
    expect(api.updateWindowManagerMigration).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: "Replace layout" }));
    expect(api.updateWindowManagerMigration).toHaveBeenCalledTimes(1);
    expect(api.updateWindowManagerMigration).toHaveBeenCalledWith(
      "workspace:test",
      "default",
      "retry",
      { replace: true }
    );
    expect(await screen.findByRole("button", { name: "Retrying" })).toBeDisabled();
    expect(screen.queryByText("Replace current layout?")).toBeNull();

    await act(async () => finishReplace(status()));
    expect(screen.queryByText("We could not move your layout to tabs")).toBeNull();
  });

  it("Should send nothing and keep the notice when the replace is cancelled", async () => {
    const user = userEvent.setup();
    renderNotice(failedStatus(REVISION - 3));

    await user.click(screen.getByRole("button", { name: "Replace current layout" }));
    await user.click(screen.getByRole("button", { name: "Cancel" }));

    expect(screen.queryByText("Replace current layout?")).toBeNull();
    expect(screen.getByRole("button", { name: "Replace current layout" })).toBeEnabled();
    expect(api.updateWindowManagerMigration).not.toHaveBeenCalled();
  });

  it("Should keep offering the replace when a replaced conversion fails again", async () => {
    const user = userEvent.setup();
    const failed = failedStatus(REVISION - 3);
    api.updateWindowManagerMigration.mockResolvedValue({
      ...failed,
      at: "2026-11-12T16:00:00Z",
      error: { code: "window_manager_invalid_snapshot", path: null, message: "still bad" },
    });
    renderNotice(failed);

    await user.click(screen.getByRole("button", { name: "Replace current layout" }));
    await user.click(screen.getByRole("button", { name: "Replace layout" }));

    expect(await screen.findByRole("button", { name: "Replace current layout" })).toBeEnabled();
    expect(screen.getByText("We could not move your layout to tabs")).toBeInTheDocument();
  });

  it("Should not reopen the replace confirmation when the notice returns to the offer [R11-02]", async () => {
    const user = userEvent.setup();
    const failed = failedStatus(REVISION - 3);
    const { frame } = renderNotice(failed);
    await user.click(screen.getByRole("button", { name: "Replace current layout" }));
    expect(screen.getByText("Replace current layout?")).toBeInTheDocument();

    // Another client replaced the layout: the notice leaves the offer, then a frame brings it back.
    frame(null);
    expect(screen.queryByText("Replace current layout?")).toBeNull();
    frame(failed);

    expect(screen.getByRole("button", { name: "Replace current layout" })).toBeEnabled();
    expect(screen.queryByText("Replace current layout?")).toBeNull();
    expect(api.updateWindowManagerMigration).not.toHaveBeenCalled();
  });

  it("Should hold a refused retry for the status it was sent for [R11-03]", async () => {
    const user = userEvent.setup();
    let refuse: (error: unknown) => void = () => {};
    api.updateWindowManagerMigration.mockReturnValueOnce(
      new Promise((_resolve, reject) => {
        refuse = reject;
      })
    );
    const { frame } = renderNotice(failedStatus(REVISION));
    await user.click(screen.getByRole("button", { name: "Retry" }));

    // A newer failure at the same revision arrives before the 409 answers the first retry.
    frame({ ...failedStatus(REVISION), at: "2026-11-12T16:00:00Z" });
    await act(async () => {
      refuse(new WindowManagerApiError("revision conflict", 409, null));
    });

    expect(await screen.findByRole("button", { name: "Retry" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Replace current layout" })).toBeNull();
  });

  it("Should turn a refused plain retry into the confirmed replace", async () => {
    const user = userEvent.setup();
    api.updateWindowManagerMigration.mockRejectedValueOnce(
      new WindowManagerApiError("revision conflict", 409, null)
    );
    renderNotice(failedStatus(REVISION));

    await user.click(screen.getByRole("button", { name: "Retry" }));

    expect(await screen.findByRole("button", { name: "Replace current layout" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
    expect(api.updateWindowManagerMigration).toHaveBeenCalledTimes(1);
  });
});

describe("AgentReachNotice", () => {
  const server = setupServer();
  beforeAll(() => server.listen({ onUnhandledRequest: "error" }));
  afterAll(() => server.close());
  afterEach(() => {
    cleanup();
    server.resetHandlers();
  });

  /** A daemon that lists the notices until each one is dismissed. */
  function serveNotices(...keys: string[]) {
    let notices = keys.map(key => ({ key, created_at: "2026-12-28T10:00:00Z", payload: {} }));
    const dismissed: unknown[] = [];
    server.use(
      http.get("*/api/migration-notices", () => HttpResponse.json({ notices })),
      http.post("*/api/migration-notices/:key/dismiss", ({ params }) => {
        dismissed.push(params.key);
        notices = notices.filter(notice => notice.key !== params.key);
        return new HttpResponse(null, { status: 204 });
      })
    );
    return dismissed;
  }

  function renderReach(onReview = vi.fn()) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <AgentReachNotice onReview={onReview} />
      </QueryClientProvider>
    );
    return { client, onReview };
  }

  const TITLE = "Full access now covers every project, profile and connected computer";

  it.each([
    ["Dismiss", 0],
    ["Review agents", 1],
  ])("Should leave for good after %s", async (name, reviews) => {
    const user = userEvent.setup();
    const dismissed = serveNotices("agent_reach");
    const { onReview } = renderReach();
    expect(await screen.findByText(TITLE)).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name }));

    await waitFor(() => expect(dismissed).toEqual(["agent_reach"]));
    expect(screen.queryByText(TITLE)).toBeNull();
    expect(onReview).toHaveBeenCalledTimes(reviews);
  });

  it("Should show nothing for the notice of another change", async () => {
    serveNotices("gateway_removed");
    const { client } = renderReach();
    await waitFor(() => expect(client.isFetching()).toBe(0));
    expect(screen.queryByText(TITLE)).toBeNull();
  });
});

describe("Project approval notice", () => {
  const server = setupServer(...profileHandlers, ...workspaceHandlers);
  const workspaceId = primaryWorkspaceFixture.id;
  const key = settingsKeys
    .forComputer(LOCAL_COMPUTER_ID)
    .projectDeclarations(workspaceId, "default");
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: React.ReactNode }) => (
    <QueryClientProvider client={client}>
      <ComputerScopeContext value={LOCAL_COMPUTER_ID}>{children}</ComputerScopeContext>
    </QueryClientProvider>
  );

  beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
  afterAll(() => server.close());
  afterEach(() => {
    cleanup();
    client.clear();
    projectApprovalNoticeStore.trigger.storageCleared();
    server.resetHandlers();
    resetProfileViews();
    setActiveWorkspaceId(null);
  });

  const storageKey =
    "compozy.project-approval." + JSON.stringify([LOCAL_COMPUTER_ID, workspaceId, "default"]);
  const storedSignature = JSON.stringify([
    JSON.stringify([projectHookFixture.id, projectHookFixture.digest]),
  ]);

  it("reads existing dismissals and preserves a newer dismissal from another window", async () => {
    setActiveWorkspaceId(workspaceId);
    setProfileView({ kind: "profile", profile: "default" });
    const declarations = [projectHookFixture];
    server.use(
      http.get("*/api/settings/project-declarations", () => HttpResponse.json({ declarations }))
    );
    localStorage.setItem(storageKey, storedSignature);
    const { result } = renderHook(useProjectApprovalNotice, { wrapper });
    await waitFor(() => expect(client.getQueryData(key)).toEqual({ declarations }));
    expect(result.current).toBeNull();

    const newer = { ...projectHookFixture, digest: "build-v2" };
    const newValue = JSON.stringify([JSON.stringify([newer.id, newer.digest])]);
    act(() => {
      localStorage.setItem(storageKey, newValue);
      window.dispatchEvent(new StorageEvent("storage", { key: storageKey, newValue }));
    });
    await waitFor(() => expect(result.current?.count).toBe(1));
    expect(localStorage.getItem(storageKey)).toBe(newValue);
    act(() => {
      client.setQueryData(key, { declarations: [newer] });
    });
    await waitFor(() => expect(result.current).toBeNull());
    expect(localStorage.getItem(storageKey)).toBe(newValue);
    act(() => {
      localStorage.removeItem(storageKey);
      window.dispatchEvent(new StorageEvent("storage", { key: storageKey, newValue: null }));
    });
    await waitFor(() => expect(result.current?.count).toBe(1));
  });

  it("retains the dismissal across remounts when storage rejects the write", async () => {
    setActiveWorkspaceId(workspaceId);
    setProfileView({ kind: "profile", profile: "default" });
    server.use(
      http.get("*/api/settings/project-declarations", () =>
        HttpResponse.json({ declarations: [projectHookFixture] })
      )
    );
    const first = renderHook(useProjectApprovalNotice, { wrapper });
    await waitFor(() => expect(first.result.current?.count).toBe(1));
    const write = vi.spyOn(Storage.prototype, "setItem").mockImplementationOnce(() => {
      throw new DOMException("Storage unavailable", "QuotaExceededError");
    });
    try {
      act(() => first.result.current?.dismiss());
      expect(write).toHaveBeenCalledWith(storageKey, storedSignature);
      expect(localStorage.getItem(storageKey)).toBeNull();
      expect(first.result.current).toBeNull();
      first.unmount();
      const next = renderHook(useProjectApprovalNotice, { wrapper });
      expect(next.result.current).toBeNull();
    } finally {
      write.mockRestore();
    }
  });

  it("remembers dismissal across remount and reorder, and resets on a new scope or version", async () => {
    setActiveWorkspaceId(workspaceId);
    setProfileView({ kind: "profile", profile: "default" });
    let declarations = [
      projectHookFixture,
      { ...projectHookFixture, id: "hook-next", name: "next", digest: "next-v1" },
    ];
    server.use(
      http.get("*/api/settings/project-declarations", () => HttpResponse.json({ declarations }))
    );
    const refresh = () =>
      act(async () => {
        await client.invalidateQueries({ queryKey: key });
      });

    const first = renderHook(useProjectApprovalNotice, { wrapper });
    await waitFor(() => expect(first.result.current?.count).toBe(2));
    act(() => first.result.current?.dismiss());
    expect(localStorage.getItem(storageKey)).toBeTruthy();
    first.unmount();

    declarations.reverse();
    client.removeQueries({ queryKey: key });
    const next = renderHook(useProjectApprovalNotice, { wrapper });
    await waitFor(() => expect(client.getQueryData(key)).toEqual({ declarations }));
    next.rerender();
    expect(next.result.current).toBeNull();

    act(() => {
      setProfileView({ kind: "profile", profile: "marketing" });
    });
    await waitFor(() => expect(next.result.current?.count).toBe(2));
    act(() => {
      setProfileView({ kind: "profile", profile: "default" });
    });
    expect(next.result.current).toBeNull();

    declarations = declarations.map(item => ({ ...item, digest: "v3" }));
    await refresh();
    await waitFor(() => expect(next.result.current?.count).toBe(2));
    act(() => next.result.current?.dismiss());
    const previous = declarations;
    declarations = [];
    await refresh();
    next.rerender();
    expect(next.result.current).toBeNull();
    expect(localStorage.getItem(storageKey)).toBeNull();
    declarations = previous;
    await refresh();
    await waitFor(() => expect(next.result.current?.count).toBe(2));
    next.unmount();
  });
});
