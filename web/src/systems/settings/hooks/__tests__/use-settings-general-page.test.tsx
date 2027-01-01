import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { rehydrateStore } from "@xstate/store/persist";
import { act, renderHook, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { statusFixture } from "@/systems/status/mocks";

vi.mock("@/systems/status/adapters/daemon-api", () => ({
  fetchStatus: vi.fn(async () => statusFixture),
}));

vi.mock("@tanstack/react-router", () => ({
  useMatchRoute: () => () => false,
}));

const workspaceState = vi.hoisted(() => ({
  activeWorkspaceId: "ws_alpha" as string | null,
}));

vi.mock("@/systems/workspace/hooks/use-active-workspace", () => ({
  useActiveWorkspace: () => ({
    activeWorkspaceId: workspaceState.activeWorkspaceId,
  }),
}));

vi.mock("@/systems/settings/adapters/settings-api", () => ({
  getSettingsGeneral: vi.fn(),
  listSettingsApplyRecords: vi.fn(),
  getSettingsUpdate: vi.fn(),
  applySettingsUpdate: vi.fn(),
  cancelSettingsUpdate: vi.fn(),
  checkSettingsUpdate: vi.fn(),
  reloadSettings: vi.fn(),
  updateSettingsGeneral: vi.fn(),
  getSettingsRestartStatus: vi.fn(),
  triggerSettingsRestart: vi.fn(),
  SettingsApiError: class SettingsApiError extends Error {
    status = 500;
  },
}));

vi.mock("@/systems/settings/adapters/restart-schedule-api", () => ({
  getOpenScheduledRestart: vi.fn(async () => null),
  getRestartImpact: vi.fn(async () => restartImpactQuietFixture),
}));

import {
  applySettingsUpdate,
  cancelSettingsUpdate,
  checkSettingsUpdate,
  getSettingsGeneral,
  getSettingsRestartStatus,
  listSettingsApplyRecords,
  getSettingsUpdate,
  reloadSettings,
  updateSettingsGeneral,
} from "@/systems/settings/adapters/settings-api";
import { RestartDialogHost } from "@/systems/settings/components/restart-dialog-host";
import { restartImpactQuietFixture } from "@/systems/settings/mocks/restart-fixtures";
import { restartDialogStore } from "@/systems/settings/stores/restart-dialog-store";
import { resetSettingsRestartStore } from "@/systems/settings/stores/use-settings-restart-store";
import {
  settingsRestartStorageKey,
  settingsRestartStore,
} from "@/systems/settings/stores/settings-restart-store";
import { settingsKeys } from "@/systems/settings/lib/query-keys";
import {
  settingsUpdateBothAvailableFixture,
  settingsUpdateStagedFixture,
  settingsUpdateStatusFixture,
} from "@/systems/settings/mocks/settings-update-fixture";
import {
  settingsRestartRequiredMutationFixture,
  settingsRestartStatusFixture,
} from "@/systems/settings/mocks/fixtures";

import { WindowLiveDataContext } from "@/hooks/use-window-live-data";
import { useSettingsGeneral } from "../use-settings-sections";
import { useSettingsGeneralPage } from "../use-settings-general-page";
import type { SettingsGeneralSection, SettingsMutationResult } from "@/systems/settings";

const envelope: SettingsGeneralSection = {
  section: "general",
  scope: "user",
  available_scopes: ["user"],
  actions: {
    restart: { available: true, behavior: "action_trigger", name: "restart" },
  },
  config: {
    daemon: {
      memory_report_interval: "5m",
      reload_timeouts: { mcp: "10s", providers: "5s" },
      socket: "/tmp/compozy.sock",
    },
    http: { host: "127.0.0.1", port: 2123 },
    limits: { max_concurrent_agents: 20 },
    permissions: { mode: "approve-all" },
    redact: { enabled: true },
    session_timeout: "0s",
    idle_release_after: "30m0s",
    terminal: {
      default_shell: "",
      shell_integration: true,
      scrollback_bytes: 1_048_576,
      detached_ttl: "24h",
      exit_retention: "15m",
      recording: false,
      recording_retention_days: 30,
      max_per_workspace: 8,
      max_per_daemon: 32,
      max_subscribers: 16,
    },
  },
  config_paths: {
    daemon_info: "/tmp/daemon.json",
    global_config: "~/.compozy/config.toml",
    global_mcp_sidecar: "~/.compozy/mcp.json",
    home_dir: "~/.compozy",
    log_file: "~/.compozy/compozy.log",
  },
  runtime: {
    active_agents: 1,
    active_sessions: 1,
    available: true,
    total_sessions: 1,
    uptime_seconds: 60,
  },
};

function createWrapper() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const wrapper = ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);
  return { queryClient, wrapper };
}

/** The page opens the restart dialog of the shell. The update starts when a person confirms it. */
function createDialogWrapper() {
  const { queryClient, wrapper: Provider } = createWrapper();
  const wrapper = ({ children }: { children: ReactNode }) => (
    <Provider>
      {children}
      <RestartDialogHost />
    </Provider>
  );
  return { queryClient, wrapper };
}

async function confirmUpdateNow() {
  const now = await screen.findByTestId("restart-dialog-now");
  expect(applySettingsUpdate).not.toHaveBeenCalled();
  await userEvent.click(now);
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>(next => {
    resolve = next;
  });
  return { promise, resolve };
}

beforeEach(() => {
  vi.clearAllMocks();
  workspaceState.activeWorkspaceId = "ws_alpha";
  resetSettingsRestartStore();
  restartDialogStore.trigger.restartDialogReset();
  vi.mocked(getSettingsGeneral).mockResolvedValue(envelope);
  vi.mocked(listSettingsApplyRecords).mockResolvedValue({ entries: [] });
  vi.mocked(reloadSettings).mockResolvedValue({
    active_config_hash: "sha256:test-active",
    active_generation: 1,
    applied: true,
    apply_record_id: "cfg_apply_reload",
    lifecycle: "live",
    next_action: "none",
    restart_required: false,
  });
  vi.mocked(getSettingsUpdate).mockResolvedValue(settingsUpdateBothAvailableFixture);
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("useSettingsGeneralPage", () => {
  it("Should read once while hidden and resume periodic reads only in a live tab", async () => {
    const { queryClient } = createWrapper();
    let live = false;
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>
        <WindowLiveDataContext value={live}>{children}</WindowLiveDataContext>
      </QueryClientProvider>
    );
    const { result, rerender, unmount } = renderHook(() => useSettingsGeneral(), { wrapper });
    await waitFor(() => expect(result.current.data).toEqual(envelope));
    vi.useFakeTimers();
    try {
      live = true;
      rerender();
      await act(() => vi.advanceTimersByTimeAsync(60_000));
      expect(getSettingsGeneral).toHaveBeenCalledTimes(2);
      live = false;
      rerender();
      await act(() => vi.advanceTimersByTimeAsync(120_000));
      expect(getSettingsGeneral).toHaveBeenCalledTimes(2);
      expect(result.current.data).toEqual(envelope);
    } finally {
      unmount();
      queryClient.clear();
      vi.useRealTimers();
    }
  });

  it("clears a dirty draft when the active workspace changes", async () => {
    const { wrapper } = createWrapper();
    const { result, rerender } = renderHook(() => useSettingsGeneralPage(), { wrapper });

    await waitFor(() => {
      expect(result.current.envelope).toBeTruthy();
      expect(result.current.draft).toEqual(envelope.config);
    });

    act(() => {
      result.current.setDraft({
        ...envelope.config,
        limits: { ...envelope.config.limits, max_concurrent_agents: 37 },
      });
    });

    await waitFor(() => expect(result.current.isDirty).toBe(true));

    act(() => {
      workspaceState.activeWorkspaceId = "ws_beta";
      rerender();
    });

    await waitFor(() => {
      expect(result.current.draft).toEqual(envelope.config);
      expect(result.current.isDirty).toBe(false);
    });
  });

  it("Should adopt the saved canonical duration and clear the acknowledged draft", async () => {
    const canonical = {
      ...envelope,
      config: { ...envelope.config, idle_release_after: "4h0m0s" },
    };
    vi.mocked(updateSettingsGeneral).mockImplementation(async () => {
      vi.mocked(getSettingsGeneral).mockResolvedValue(canonical);
      return settingsRestartRequiredMutationFixture;
    });
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useSettingsGeneralPage(), { wrapper });
    await waitFor(() => expect(result.current.draft).toBeTruthy());

    act(() => {
      result.current.setDraft({ ...envelope.config, idle_release_after: "14400s" });
    });
    expect(result.current.isDirty).toBe(true);
    act(() => result.current.handleSave());

    await waitFor(() => {
      expect(result.current.isSaving).toBe(false);
      expect(result.current.draft?.idle_release_after).toBe("4h0m0s");
      expect(result.current.isDirty).toBe(false);
    });
    expect(updateSettingsGeneral).toHaveBeenCalledExactlyOnceWith({
      config: { ...envelope.config, idle_release_after: "14400s" },
    });
    expect(result.current.lastAppliedLabel).toContain("restart required");
  });

  it.each(["ws_alpha", "ws_beta"])(
    "Should retain a newer draft in %s when an earlier save finishes",
    async workspace => {
      const pending = deferred<SettingsMutationResult>();
      vi.mocked(updateSettingsGeneral).mockReturnValue(pending.promise);
      const { wrapper } = createWrapper();
      const { result, rerender } = renderHook(() => useSettingsGeneralPage(), { wrapper });
      await waitFor(() => expect(result.current.draft).toBeTruthy());

      act(() => {
        result.current.setDraft({ ...envelope.config, idle_release_after: "14400s" });
      });
      act(() => result.current.handleSave());
      await waitFor(() => expect(updateSettingsGeneral).toHaveBeenCalledTimes(1));

      act(() => {
        workspaceState.activeWorkspaceId = workspace;
        rerender();
      });
      act(() => {
        result.current.setDraft({ ...envelope.config, idle_release_after: "3600s" });
      });
      vi.mocked(getSettingsGeneral).mockResolvedValue({
        ...envelope,
        config: { ...envelope.config, idle_release_after: "4h0m0s" },
      });
      await act(async () => pending.resolve(settingsRestartRequiredMutationFixture));

      await waitFor(() => {
        expect(result.current.isSaving).toBe(false);
        expect(result.current.envelope?.config.idle_release_after).toBe("4h0m0s");
      });
      expect(result.current.draft?.idle_release_after).toBe("3600s");
      expect(result.current.isDirty).toBe(true);
    }
  );

  // UT-047 (#1167). Invariant: the editor command saves inside `config.desktop`, and a 400
  // validation answer naming the key stays the page's save error for the row to show.
  it("Should send the editor command in config.desktop and surface its validation error", async () => {
    vi.mocked(updateSettingsGeneral).mockRejectedValue(
      new Error("desktop.editor_command must contain {path}")
    );
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useSettingsGeneralPage(), { wrapper });
    await waitFor(() => expect(result.current.draft).toBeTruthy());

    act(() => {
      result.current.setDraft({ ...envelope.config, desktop: { editor_command: "code -g" } });
    });
    act(() => result.current.handleSave());

    await waitFor(() =>
      expect(result.current.saveError).toBe("desktop.editor_command must contain {path}")
    );
    expect(updateSettingsGeneral).toHaveBeenCalledExactlyOnceWith({
      config: { ...envelope.config, desktop: { editor_command: "code -g" } },
    });
  });

  it("Should retain the dirty draft when the save fails", async () => {
    vi.mocked(updateSettingsGeneral).mockRejectedValue(new Error("Couldn't save General"));
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useSettingsGeneralPage(), { wrapper });
    await waitFor(() => expect(result.current.draft).toBeTruthy());

    act(() => {
      result.current.setDraft({ ...envelope.config, idle_release_after: "14400s" });
    });
    act(() => result.current.handleSave());

    await waitFor(() => expect(result.current.saveError).toBe("Couldn't save General"));
    expect(result.current.draft?.idle_release_after).toBe("14400s");
    expect(result.current.isDirty).toBe(true);
    expect(result.current.lastAppliedLabel).toBeNull();
  });

  it("Should apply every eligible target in one request and expose the daemon's answer", async () => {
    vi.mocked(applySettingsUpdate).mockResolvedValue({
      targets: ["runtime", "app"],
      status: "accepted",
      operation_id: "op-7f3a2c",
      message: "Started the runtime update.",
      holder: null,
    });
    const { wrapper } = createDialogWrapper();
    const { result } = renderHook(() => useSettingsGeneralPage(), { wrapper });

    await waitFor(() => expect(result.current.update.data).toBeTruthy());

    act(() => {
      result.current.updateActions.apply();
    });
    await confirmUpdateNow();

    await waitFor(() => {
      expect(applySettingsUpdate).toHaveBeenCalledWith({ targets: ["runtime", "app"] });
      expect(result.current.updateActions.result).toMatchObject({
        status: "accepted",
        operation_id: "op-7f3a2c",
      });
    });
  });

  it("Should keep the installed-target update pending until restart completes", async () => {
    vi.mocked(applySettingsUpdate).mockResolvedValue({
      targets: ["runtime"],
      status: "accepted",
      restart_operation_id: "restart-installed",
      message: "Restart accepted.",
      holder: null,
    });
    vi.mocked(getSettingsRestartStatus).mockResolvedValue({
      ...settingsRestartStatusFixture,
      operation_id: "restart-installed",
      status: "stopping",
    });
    const { wrapper, queryClient } = createDialogWrapper();
    const queryKey = settingsKeys.restartStatus("restart-installed");
    queryClient.setQueryDefaults(queryKey, { retryDelay: 0 });
    const { result } = renderHook(() => useSettingsGeneralPage(), { wrapper });
    await waitFor(() => expect(result.current.update.data).toBeTruthy());

    act(() => result.current.updateActions.apply());
    await confirmUpdateNow();

    await waitFor(() => {
      expect(getSettingsRestartStatus).toHaveBeenCalledWith("restart-installed", expect.anything());
      expect(result.current.updateActions.isApplying).toBe(true);
    });

    vi.mocked(getSettingsRestartStatus).mockRejectedValue(
      Object.assign(new Error("Daemon temporarily unavailable"), { status: 503 })
    );
    await act(async () => {
      await queryClient.refetchQueries({ queryKey });
    });
    expect(queryClient.getQueryState(queryKey)?.status).toBe("error");
    expect(result.current.updateActions.isApplying).toBe(true);

    vi.mocked(getSettingsRestartStatus).mockResolvedValue({
      ...settingsRestartStatusFixture,
      operation_id: "restart-installed",
      status: "ready",
    });
    await act(async () => {
      await queryClient.refetchQueries({ queryKey });
    });
    await waitFor(() => expect(result.current.updateActions.isApplying).toBe(false));
  });

  it("Should block another update after reload until the saved restart is ready", async () => {
    const operationId = "restart-before-reload";
    sessionStorage.setItem(
      settingsRestartStorageKey,
      JSON.stringify({
        version: 2,
        context: { ...settingsRestartStore.getSnapshot().context, operationId },
      })
    );
    await act(async () => {
      await rehydrateStore(settingsRestartStore);
    });

    const stopping = {
      ...settingsRestartStatusFixture,
      operation_id: operationId,
      status: "stopping" as const,
    };
    vi.mocked(getSettingsRestartStatus).mockResolvedValue(stopping);
    const { wrapper, queryClient } = createWrapper();
    const { result } = renderHook(() => useSettingsGeneralPage(), { wrapper });
    await waitFor(() => {
      expect(result.current.update.data).toBeTruthy();
      expect(getSettingsRestartStatus).toHaveBeenCalledWith(operationId, expect.anything());
      expect(result.current.updateActions.isApplying).toBe(true);
    });

    act(() => result.current.updateActions.apply());
    expect(restartDialogStore.getSnapshot().context.open).toBe(false);
    expect(applySettingsUpdate).not.toHaveBeenCalled();

    vi.mocked(getSettingsRestartStatus).mockResolvedValue({ ...stopping, status: "ready" });
    await act(async () => {
      await queryClient.refetchQueries({ queryKey: settingsKeys.restartStatus(operationId) });
    });
    await waitFor(() => expect(result.current.updateActions.isApplying).toBe(false));
  });

  it("Should keep a blocked apply answer verbatim instead of reporting success", async () => {
    vi.mocked(applySettingsUpdate).mockResolvedValue({
      targets: ["runtime"],
      status: "blocked",
      message:
        "A runtime update is already in progress (holder pid 4242). Retry after it completes.",
      holder: {
        pid: 4242,
        pid_start_time: "2026-08-20T14:02:10Z",
        surface: "cli",
        executor_generation: "gen-1",
        lease_expires_at: "2026-08-20T14:07:11Z",
      },
    });
    const { wrapper } = createDialogWrapper();
    const { result } = renderHook(() => useSettingsGeneralPage(), { wrapper });

    await waitFor(() => expect(result.current.update.data).toBeTruthy());

    act(() => {
      result.current.updateActions.apply();
    });
    await confirmUpdateNow();

    await waitFor(() => {
      expect(result.current.updateActions.result).toMatchObject({ status: "blocked" });
    });
    expect(result.current.updateActions.result?.message).toContain("holder pid 4242");
    expect(result.current.updateActions.error).toBeNull();
  });

  it("Should cancel a dormant operation and expose the archived outcome", async () => {
    vi.mocked(getSettingsUpdate).mockResolvedValue(settingsUpdateStagedFixture);
    vi.mocked(cancelSettingsUpdate).mockResolvedValue({
      status: "canceled",
      operation_id: "op-7f3a2c",
      message: "Canceled dormant update operation; the update channel is free.",
      holder: null,
    });
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useSettingsGeneralPage(), { wrapper });

    await waitFor(() => expect(result.current.update.data?.operation).toBeTruthy());

    act(() => {
      result.current.updateActions.cancel();
    });

    await waitFor(() => {
      expect(cancelSettingsUpdate).toHaveBeenCalledTimes(1);
      expect(result.current.updateActions.cancelResult).toMatchObject({ status: "canceled" });
    });
  });
});

// Invariant: a manual check replaces the shared update snapshot with daemon truth.
// Owner: Settings mutation/query boundary; canonical suite: use-settings-general-page.
describe("manual update discovery", () => {
  it("Should discard an old manual failure when a later poll discovers an update", async () => {
    vi.mocked(getSettingsUpdate).mockResolvedValue(settingsUpdateStatusFixture);
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useSettingsGeneralPage(), { wrapper });
    await waitFor(() => expect(result.current.update.data).toBeDefined());
    vi.mocked(checkSettingsUpdate).mockRejectedValue(new Error("Connection lost"));
    act(() => result.current.updateActions.check());
    await waitFor(() => expect(result.current.updateActions.checkError).toBe("Connection lost"));

    const recovered = {
      ...settingsUpdateBothAvailableFixture,
      runtime: {
        ...settingsUpdateBothAvailableFixture.runtime,
        checked_at: "2026-10-18T14:18:00Z",
      },
    };
    vi.mocked(getSettingsUpdate).mockResolvedValue(recovered);
    await act(async () => {
      await result.current.update.refetch();
    });
    await waitFor(() =>
      expect(result.current.update.data?.runtime.checked_at).toBe(recovered.runtime.checked_at)
    );
    expect(result.current.updateActions.checkError).toBeNull();
  });

  it("Should refresh through the daemon and publish the result to every update surface", async () => {
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useSettingsGeneralPage(), { wrapper });
    await waitFor(() => expect(result.current.update.data).toBeDefined());
    const checked = {
      ...settingsUpdateBothAvailableFixture,
      runtime: {
        ...settingsUpdateBothAvailableFixture.runtime,
        checked_at: "2026-10-18T14:18:00Z",
      },
    };
    vi.mocked(checkSettingsUpdate).mockResolvedValue(checked);
    act(() => result.current.updateActions.check());
    await waitFor(() =>
      expect(result.current.update.data?.runtime.checked_at).toBe(checked.runtime.checked_at)
    );
    expect(checkSettingsUpdate).toHaveBeenCalledTimes(1);
    expect(result.current.updateActions.checkError).toBeNull();
  });
});
