import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { statusKeys } from "@/systems/status";
import { statusFixture } from "@/systems/status/mocks";

import { getSettingsUpdate } from "../../adapters/settings-api";
import { settingsKeys } from "../../lib/query-keys";
import {
  settingsUpdateApplyingFixture,
  settingsUpdateStatusFixture,
} from "../../mocks/settings-update-fixture";
import { RuntimeRestartNoticeHost } from "../runtime-restart-notice-host";
import { SettingsRestartNotice } from "../settings-restart-notice";

vi.mock("../../adapters/settings-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/settings-api")>()),
  getSettingsUpdate: vi.fn(),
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

  it("Should show the installed and running versions and warn before restart", async () => {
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
    expect(notice).toHaveTextContent("CompozyOS 1.2.3 is installed. The daemon is running 1.2.2.");
    expect(notice).toHaveTextContent("Restart may interrupt 2 active sessions.");
    const previous = getLocalePreference();
    try {
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(notice).toHaveTextContent("Reiniciar pode interromper 2 sessões ativas.");
      expect(trigger).not.toHaveBeenCalled();
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
    await user.click(screen.getByRole("button", { name: "Restart daemon" }));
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
    expect(screen.queryByRole("button", { name: "Restart daemon" })).toBeNull();

    act(() => {
      queryClient.setQueryData(updateKey, settingsUpdateStatusFixture);
    });
    expect(screen.queryByRole("button", { name: "Restart daemon" })).toBeNull();

    const displaced = { runtime_restart: { replacement_available: true } };
    act(() => {
      queryClient.setQueryData(updateKey, { ...settingsUpdateStatusFixture, ...displaced });
    });
    expect(await screen.findByRole("button", { name: "Restart daemon" })).toBeEnabled();

    act(() => {
      queryClient.setQueryData(updateKey, { ...settingsUpdateApplyingFixture, ...displaced });
    });
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "Restart daemon" })).toBeNull()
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
    expect(await screen.findByRole("button", { name: "Restart daemon" })).toBeEnabled();
    const updateError = new Error("Update status unavailable");
    vi.mocked(getSettingsUpdate).mockRejectedValue(updateError);
    await act(async () => {
      await queryClient.refetchQueries({ queryKey: updateKey });
    });
    expect(queryClient.getQueryState(updateKey)?.error).toBe(updateError);
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "Restart daemon" })).toBeNull()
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
