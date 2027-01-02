import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { fetchStatus, statusKeys } from "@/systems/status";
import { statusFixture } from "@/systems/status/mocks";

import { getSettingsRestartStatus, getSettingsUpdate } from "../../adapters/settings-api";
import { settingsKeys } from "../../lib/query-keys";
import type { RestartScheduleState } from "../../lib/restart-schedule-query";
import { scheduledRestartFixture } from "../../mocks/restart-fixtures";
import {
  settingsUpdateApplyingFixture,
  settingsUpdateStatusFixture,
} from "../../mocks/settings-update-fixture";
import { restartDialogStore } from "../../stores/restart-dialog-store";
import { settingsRestartStore } from "../../stores/settings-restart-store";
import { resetSettingsRestartStore } from "../../stores/use-settings-restart-store";
import { RuntimeRestartNoticeHost } from "../runtime-restart-notice-host";
import { SettingsRestartNotice } from "../settings-restart-notice";

vi.mock("../../adapters/settings-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/settings-api")>()),
  getSettingsRestartStatus: vi.fn(),
  getSettingsUpdate: vi.fn(),
  listSettingsApplyRecords: vi.fn(async () => ({ entries: [] })),
}));

vi.mock("../../adapters/restart-schedule-api", () => ({
  getOpenScheduledRestart: vi.fn(async () => null),
}));

vi.mock("@/systems/status/adapters/daemon-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/status/adapters/daemon-api")>()),
  fetchStatus: vi.fn(),
}));

describe("SettingsRestartNotice", () => {
  it("Should expose restart-request progress through the action contract", () => {
    render(
      <SettingsRestartNotice
        restart={{
          activeSessionCount: 0,
          dismiss: vi.fn(),
          isRestartRequired: true,
          isTriggerPending: true,
          isVisible: true,
          operationId: null,
          status: null,
          trigger: vi.fn(),
        }}
        slug="general"
      />
    );

    const trigger = screen.getByTestId("settings-page-general-restart-trigger");
    expect(trigger).toBeDisabled();
    expect(trigger).toHaveAttribute("aria-busy", "true");
    expect(trigger).toHaveTextContent("Starting…");
    expect(screen.queryByTestId("settings-page-general-restart-dismiss")).toBeNull();
  });

  it("Should show the installed and running versions without a session count", async () => {
    const { default: userEvent } = await import("@testing-library/user-event");
    const user = userEvent.setup();
    const trigger = vi.fn();
    render(
      <SettingsRestartNotice
        restart={{
          activeSessionCount: 2,
          dismiss: vi.fn(),
          isRestartRequired: true,
          isTriggerPending: false,
          isVisible: true,
          operationId: null,
          status: null,
          trigger,
        }}
        runtime={{
          installed_version: "1.2.3",
          runningVersion: "1.2.2",
          replacement_available: true,
        }}
        slug="runtime"
      />
    );

    const notice = screen.getByRole("status");
    expect(notice).toHaveTextContent(
      "CompozyOS 1.2.3 is installed. Version 1.2.2 is still running."
    );
    expect(notice).not.toHaveTextContent("active session");
    const previous = getLocalePreference();
    try {
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(notice).toHaveTextContent("É necessário reiniciar");
      expect(trigger).not.toHaveBeenCalled();
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
    await user.click(screen.getByRole("button", { name: "Restart CompozyOS" }));
    expect(trigger).toHaveBeenCalledOnce();
  });

  it("Should show restart progress ahead of an older trigger error", () => {
    render(
      <SettingsRestartNotice
        restart={{
          activeSessionCount: 2,
          dismiss: vi.fn(),
          isRestartRequired: true,
          isTriggerPending: false,
          isVisible: true,
          operationId: "restart-live",
          status: "stopping",
          trigger: vi.fn(),
          triggerError: new Error("Previous restart failed"),
        }}
        runtime={{ replacement_available: true }}
        slug="runtime"
      />
    );

    expect(screen.getByRole("status")).toHaveTextContent("Restarting…");
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
  });

  it("Should offer a restart only for a displaced executable outside an active update", async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retryDelay: 0 } } });
    const updateKey = settingsKeys.updateStatus();
    vi.mocked(getSettingsUpdate).mockImplementation(() => new Promise(() => {}));
    queryClient.setQueryData(statusKeys.current(), statusFixture);
    queryClient.setQueryData(settingsKeys.applyRecords({ limit: 1 }), { entries: [] });
    render(
      <QueryClientProvider client={queryClient}>
        <RuntimeRestartNoticeHost />
      </QueryClientProvider>
    );
    expect(screen.queryByRole("button", { name: "Restart CompozyOS" })).toBeNull();

    act(() => {
      queryClient.setQueryData(updateKey, settingsUpdateStatusFixture);
    });
    expect(screen.queryByRole("button", { name: "Restart CompozyOS" })).toBeNull();

    const displaced = { runtime_restart: { replacement_available: true } };
    act(() => {
      queryClient.setQueryData(updateKey, { ...settingsUpdateStatusFixture, ...displaced });
    });
    expect(await screen.findByRole("button", { name: "Restart CompozyOS" })).toBeEnabled();

    act(() => {
      queryClient.setQueryData(updateKey, { ...settingsUpdateApplyingFixture, ...displaced });
    });
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "Restart CompozyOS" })).toBeNull()
    );

    const active = settingsUpdateApplyingFixture.operation;
    if (!active) throw new Error("The applying fixture needs an active update operation");
    act(() => {
      queryClient.setQueryData(updateKey, {
        ...settingsUpdateApplyingFixture,
        ...displaced,
        operation: { ...active, phase: "restarting", holder: null },
      });
    });
    expect(await screen.findByRole("button", { name: "Restart CompozyOS" })).toBeEnabled();
    const updateError = new Error("Update status unavailable");
    vi.mocked(getSettingsUpdate).mockRejectedValue(updateError);
    await act(async () => {
      await queryClient.refetchQueries({ queryKey: updateKey });
    });
    expect(queryClient.getQueryState(updateKey)?.error).toBe(updateError);
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "Restart CompozyOS" })).toBeNull()
    );
  });

  it("Should watch for a displaced executable every 10 s without the full status read", async () => {
    vi.useFakeTimers();
    try {
      const queryClient = new QueryClient();
      vi.mocked(getSettingsUpdate).mockReset().mockResolvedValue(settingsUpdateStatusFixture);
      const { unmount } = render(
        <QueryClientProvider client={queryClient}>
          <RuntimeRestartNoticeHost />
        </QueryClientProvider>
      );
      await act(() => vi.advanceTimersByTimeAsync(0));
      expect(getSettingsUpdate).toHaveBeenCalledTimes(1);
      await act(() => vi.advanceTimersByTimeAsync(10_000));
      expect(getSettingsUpdate).toHaveBeenCalledTimes(2);
      expect(queryClient.getQueryCache().find({ queryKey: statusKeys.current() })).toBeUndefined();
      unmount();
    } finally {
      vi.useRealTimers();
    }
  });

  it("Should open the restart dialog, and leave while a scheduled restart waits", async () => {
    const { default: userEvent } = await import("@testing-library/user-event");
    const user = userEvent.setup();
    const queryClient = new QueryClient();
    vi.mocked(fetchStatus).mockResolvedValue(statusFixture);
    queryClient.setQueryData(settingsKeys.applyRecords({ limit: 1 }), { entries: [] });
    queryClient.setQueryData(settingsKeys.updateStatus(), {
      ...settingsUpdateStatusFixture,
      runtime_restart: { replacement_available: true },
    });
    render(
      <QueryClientProvider client={queryClient}>
        <RuntimeRestartNoticeHost />
      </QueryClientProvider>
    );
    await user.click(await screen.findByRole("button", { name: "Restart CompozyOS" }));
    expect(restartDialogStore.getSnapshot().context).toMatchObject({
      open: true,
      action: "restart",
    });
    restartDialogStore.trigger.restartDialogReset();

    act(() => {
      queryClient.setQueriesData<RestartScheduleState>(
        { queryKey: settingsKeys.forComputer().restartScheduleRoot() },
        { supported: true, schedule: scheduledRestartFixture }
      );
    });
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "Restart CompozyOS" })).toBeNull()
    );
  });

  it("Should not ask for a second restart after the first one succeeds", async () => {
    const queryClient = new QueryClient();
    const operation = {
      operation_id: "restart-done",
      status: "stopping" as const,
      old_pid: 1000,
      old_socket_path: "/tmp/compozy.sock",
      old_started_at: "2026-04-17T10:00:00Z",
      active_session_count: 0,
      started_at: "2026-04-17T10:05:00Z",
      updated_at: "2026-04-17T10:05:01Z",
    };
    vi.mocked(getSettingsRestartStatus).mockResolvedValue(operation);
    vi.mocked(getSettingsUpdate).mockReset().mockResolvedValue(settingsUpdateStatusFixture);
    vi.mocked(fetchStatus).mockResolvedValue(statusFixture);
    queryClient.setQueryData(statusKeys.current(), statusFixture);
    queryClient.setQueryData(settingsKeys.applyRecords({ limit: 1 }), { entries: [] });
    queryClient.setQueryData(settingsKeys.updateStatus(), {
      ...settingsUpdateStatusFixture,
      runtime_restart: { replacement_available: true },
    });
    settingsRestartStore.trigger.restartOperationStarted({ operationId: operation.operation_id });
    try {
      render(
        <QueryClientProvider client={queryClient}>
          <RuntimeRestartNoticeHost />
        </QueryClientProvider>
      );
      const statusKey = settingsKeys.restartStatus(operation.operation_id);
      await waitFor(() => expect(queryClient.getQueryData(statusKey)).toEqual(operation));
      expect(screen.getByRole("status")).toHaveTextContent("Restarting…");
      expect(getSettingsUpdate).not.toHaveBeenCalled();

      const ready = { ...operation, status: "ready" as const };
      vi.mocked(getSettingsRestartStatus).mockResolvedValue(ready);
      act(() => {
        queryClient.setQueryData(statusKey, ready);
      });
      // The poll runs every 10 s, so only the end of the operation can clear the notice in time.
      await waitFor(() => expect(getSettingsUpdate).toHaveBeenCalledTimes(1));
      await waitFor(() => expect(screen.queryByRole("status")).toBeNull());
      expect(screen.queryByRole("button", { name: "Restart CompozyOS" })).toBeNull();
    } finally {
      resetSettingsRestartStore();
    }
  });
});

// Invariant: a failed restart shows the daemon reason and active-session warning
// while retaining an operable retry action. Owner: SettingsRestartNotice component.
it("Should retain the failure reason, active-session warning, and working retry control", async () => {
  const { default: userEvent } = await import("@testing-library/user-event");
  const user = userEvent.setup();
  const trigger = vi.fn();
  render(
    <SettingsRestartNotice
      restart={{
        activeSessionCount: 2,
        dismiss: vi.fn(),
        failureReason: "browser restart fault injection",
        isRestartRequired: true,
        isTriggerPending: false,
        isVisible: true,
        operationId: "op-settings-failed",
        status: "failed",
        trigger,
      }}
      slug="general"
    />
  );

  const notice = screen.getByTestId("settings-page-general-restart-notice");
  expect(notice).toHaveTextContent("Restart failed");
  expect(notice).toHaveTextContent("browser restart fault injection");
  expect(notice).toHaveTextContent("2 active sessions");
  const retry = screen.getByRole("button", { name: "Try again" });
  expect(retry).toBeEnabled();
  await user.click(retry);
  expect(trigger).toHaveBeenCalledOnce();
});
