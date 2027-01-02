import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { statusFixture } from "@/systems/status/mocks";

vi.mock("@/systems/status/adapters/daemon-api", () => ({
  fetchStatus: vi.fn(async () => statusFixture),
}));

vi.mock("@tanstack/react-router", () => ({
  useMatchRoute: () => () => false,
}));

vi.mock("@/systems/settings/adapters/settings-api", () => ({
  getSettingsRestartStatus: vi.fn(),
  listSettingsApplyRecords: vi.fn().mockResolvedValue({ entries: [] }),
  getSettingsAutomation: vi.fn(),
  updateSettingsAutomation: vi.fn(),
  triggerSettingsRestart: vi.fn(),
  SettingsApiError: class SettingsApiError extends Error {
    status = 500;
  },
}));

import {
  getSettingsAutomation,
  updateSettingsAutomation,
} from "@/systems/settings/adapters/settings-api";
import { resetSettingsRestartStore } from "@/systems/settings/stores/use-settings-restart-store";
import type { SettingsAutomationSection } from "@/systems/settings";
import { useSettingsAutomationPage } from "../use-settings-automation-page";

const automationEnvelope: SettingsAutomationSection = {
  section: "automation",
  scope: "user",
  available_scopes: ["user"],
  config: {
    enabled: true,
    timezone: "UTC",
    max_concurrent_jobs: 4,
    default_fire_limit: { max: 5, window: "1m" },
    prechecks_enabled: true,
    prechecks_timeout: "30s",
    prechecks_max_concurrent: 4,
    prechecks_min_interval: "1m0s",
    prechecks_failure_threshold: 3,
  },
  runtime: {
    available: true,
    running: true,
    scheduler_running: true,
    job_enabled: 2,
    job_total: 3,
    trigger_enabled: 1,
    trigger_total: 2,
  },
  links: [{ label: "automation", path: "/automation" }],
};

function createWrapper() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });

  const wrapper = ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);

  return { queryClient, wrapper };
}

beforeEach(() => {
  vi.clearAllMocks();
  resetSettingsRestartStore();
  vi.mocked(getSettingsAutomation).mockResolvedValue(automationEnvelope);
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("useSettingsAutomationPage", () => {
  it("marks the page dirty when the draft diverges and resets on discard", async () => {
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useSettingsAutomationPage(), { wrapper });

    await waitFor(() => {
      expect(result.current.envelope).toBeTruthy();
      expect(result.current.draft).toEqual(automationEnvelope.config);
    });

    act(() => {
      result.current.setDraft({ ...automationEnvelope.config, max_concurrent_jobs: 16 });
    });
    expect(result.current.isDirty).toBe(true);

    act(() => {
      result.current.handleReset();
    });
    expect(result.current.isDirty).toBe(false);
  });

  // #2126: the daemon omits timezone_inherited when false, and choosing a zone in the picker adds
  // the key in another position; a draft equal in value to the server copy must not stay dirty.
  it("Should treat an omitted timezone_inherited and key order as unchanged", async () => {
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useSettingsAutomationPage(), { wrapper });

    await waitFor(() => expect(result.current.draft).toBeTruthy());

    act(() => {
      result.current.setDraft(current =>
        current ? { ...current, timezone: "UTC", timezone_inherited: false } : current
      );
    });
    expect(result.current.isDirty).toBe(false);

    act(() => {
      result.current.setDraft(current =>
        current ? { ...current, timezone_inherited: true } : current
      );
    });
    expect(result.current.isDirty).toBe(true);
  });

  it("Should compare the limits of the checks by value, not by the text of a duration", async () => {
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useSettingsAutomationPage(), { wrapper });

    await waitFor(() => expect(result.current.draft).toBeTruthy());

    act(() => {
      result.current.setDraft({ ...automationEnvelope.config, prechecks_min_interval: "60s" });
    });
    expect(result.current.isDirty).toBe(false);

    for (const change of [
      { prechecks_enabled: false },
      { prechecks_timeout: "60s" },
      { prechecks_max_concurrent: 5 },
      { prechecks_min_interval: "300s" },
      { prechecks_failure_threshold: 4 },
    ]) {
      act(() => {
        result.current.setDraft({ ...automationEnvelope.config, ...change });
      });
      expect(result.current.isDirty).toBe(true);
    }
  });

  it("save persists draft via the mutation and stores the restart-required applied label", async () => {
    // A time limit that matches no preset of the page stays as the daemon wrote it.
    const config = { ...automationEnvelope.config, prechecks_timeout: "1m30s" };
    vi.mocked(getSettingsAutomation).mockResolvedValue({ ...automationEnvelope, config });
    vi.mocked(updateSettingsAutomation).mockResolvedValue({
      section: "automation",
      scope: "user",
      applied: true,
      active_config_hash: "sha256:test-active",
      active_generation: 1,
      apply_record_id: "cfg_apply_test",
      lifecycle: "live",
      next_action: "none",
      restart_required: true,
      write_target: "global-config",
    });

    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useSettingsAutomationPage(), { wrapper });

    await waitFor(() => expect(result.current.draft).toBeTruthy());

    act(() => {
      result.current.setDraft({ ...config, timezone: "America/Sao_Paulo" });
      result.current.handleSave();
    });

    await waitFor(() => {
      expect(result.current.lastAppliedLabel).toContain("restart required");
    });
    expect(updateSettingsAutomation).toHaveBeenCalledWith({
      config: { ...config, timezone: "America/Sao_Paulo" },
    });
  });

  it("Should send expected_revision, detect 409 settings_stale, and reapply with latest revision", async () => {
    vi.mocked(getSettingsAutomation)
      .mockResolvedValueOnce({ ...automationEnvelope, revision: "sha256:rev-1" })
      .mockResolvedValueOnce({
        ...automationEnvelope,
        revision: "sha256:rev-2",
        config: { ...automationEnvelope.config, timezone: "Europe/London" },
      })
      .mockResolvedValue({
        ...automationEnvelope,
        revision: "sha256:rev-3",
        config: { ...automationEnvelope.config, timezone: "Europe/London" },
      });

    const staleError = Object.assign(
      new Error("Settings changed since you last loaded this section."),
      {
        status: 409,
        code: "settings_stale",
        currentRevision: "sha256:rev-2",
      }
    );
    vi.mocked(updateSettingsAutomation).mockRejectedValueOnce(staleError).mockResolvedValueOnce({
      section: "automation",
      scope: "user",
      revision: "sha256:rev-4",
      applied: true,
      active_config_hash: "sha256:test-active",
      active_generation: 2,
      apply_record_id: "cfg_apply_test_2",
      lifecycle: "live",
      next_action: "none",
      restart_required: false,
      write_target: "global-config",
    });

    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useSettingsAutomationPage(), { wrapper });

    await waitFor(() => expect(result.current.envelope?.revision).toBe("sha256:rev-1"));

    act(() => {
      result.current.setDraft({ ...automationEnvelope.config, max_concurrent_jobs: 9 });
    });
    act(() => {
      result.current.handleSave();
    });

    await waitFor(() => expect(result.current.isSaveConflict).toBe(true));
    expect(updateSettingsAutomation).toHaveBeenNthCalledWith(1, {
      config: { ...automationEnvelope.config, max_concurrent_jobs: 9 },
      expected_revision: "sha256:rev-1",
    });

    act(() => {
      result.current.handleReapply();
    });

    await waitFor(() => expect(result.current.isSaveConflict).toBe(false));
    expect(updateSettingsAutomation).toHaveBeenNthCalledWith(2, {
      config: { ...automationEnvelope.config, max_concurrent_jobs: 9 },
      expected_revision: "sha256:rev-3",
    });
  });

  it("Should preserve newer edits made while a save is pending and advance their base revision", async () => {
    vi.mocked(getSettingsAutomation).mockResolvedValue({
      ...automationEnvelope,
      revision: "sha256:rev-1",
    });
    let resolveFirstSave!: (value: Awaited<ReturnType<typeof updateSettingsAutomation>>) => void;
    vi.mocked(updateSettingsAutomation)
      .mockImplementationOnce(
        () =>
          new Promise(resolve => {
            resolveFirstSave = resolve;
          })
      )
      .mockResolvedValueOnce({
        section: "automation",
        scope: "user",
        revision: "sha256:rev-3",
        applied: true,
        active_config_hash: "sha256:test-active",
        active_generation: 2,
        apply_record_id: "cfg_apply_test_2",
        lifecycle: "live",
        next_action: "none",
        restart_required: false,
        write_target: "global-config",
      });

    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useSettingsAutomationPage(), { wrapper });
    await waitFor(() => expect(result.current.envelope?.revision).toBe("sha256:rev-1"));

    act(() => {
      result.current.setDraft({ ...automationEnvelope.config, max_concurrent_jobs: 9 });
    });
    act(() => {
      result.current.handleSave();
    });
    await waitFor(() => expect(result.current.isSaving).toBe(true));

    // Edit another control while the first save is still in flight.
    act(() => {
      result.current.setDraft(current => (current ? { ...current, enabled: false } : current));
    });

    await act(async () => {
      resolveFirstSave({
        section: "automation",
        scope: "user",
        revision: "sha256:rev-2",
        applied: true,
        active_config_hash: "sha256:test-active",
        active_generation: 1,
        apply_record_id: "cfg_apply_test_1",
        lifecycle: "live",
        next_action: "none",
        restart_required: false,
        write_target: "global-config",
      });
    });

    await waitFor(() => expect(result.current.isSaving).toBe(false));
    expect(result.current.draft?.enabled).toBe(false);
    expect(result.current.draft?.max_concurrent_jobs).toBe(9);

    // Subsequent save must submit the newer draft with the returned rev-2 revision.
    act(() => {
      result.current.handleSave();
    });
    await waitFor(() => expect(updateSettingsAutomation).toHaveBeenCalledTimes(2));
    expect(updateSettingsAutomation).toHaveBeenNthCalledWith(2, {
      config: { ...automationEnvelope.config, max_concurrent_jobs: 9, enabled: false },
      expected_revision: "sha256:rev-2",
    });
  });

  it("Should fall back to conflict currentRevision when Reapply refetch fails", async () => {
    vi.mocked(getSettingsAutomation).mockResolvedValue({
      ...automationEnvelope,
      revision: "sha256:rev-1",
    });

    const staleError = Object.assign(
      new Error("Settings changed since you last loaded this section."),
      {
        status: 409,
        code: "settings_stale",
        currentRevision: "sha256:rev-2",
      }
    );
    vi.mocked(updateSettingsAutomation).mockRejectedValueOnce(staleError).mockResolvedValueOnce({
      section: "automation",
      scope: "user",
      revision: "sha256:rev-3",
      applied: true,
      active_config_hash: "sha256:test-active",
      active_generation: 2,
      apply_record_id: "cfg_apply_test_2",
      lifecycle: "live",
      next_action: "none",
      restart_required: false,
      write_target: "global-config",
    });

    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useSettingsAutomationPage(), { wrapper });
    await waitFor(() => expect(result.current.envelope?.revision).toBe("sha256:rev-1"));

    act(() => {
      result.current.setDraft({ ...automationEnvelope.config, max_concurrent_jobs: 7 });
    });
    act(() => {
      result.current.handleSave();
    });
    await waitFor(() => expect(result.current.isSaveConflict).toBe(true));

    // Reject the Reapply refetch with a non-retried status so Query keeps cached rev-1 on error.
    vi.mocked(getSettingsAutomation).mockRejectedValue(
      Object.assign(new Error("transient refetch failure"), { status: 403 })
    );

    act(() => {
      result.current.handleReapply();
    });
    await waitFor(() => expect(updateSettingsAutomation).toHaveBeenCalledTimes(2));
    expect(updateSettingsAutomation).toHaveBeenNthCalledWith(2, {
      config: { ...automationEnvelope.config, max_concurrent_jobs: 7 },
      expected_revision: "sha256:rev-2",
    });
  });

  it("Should keep the initial base revision when a background refetch updates the envelope before Save", async () => {
    vi.mocked(getSettingsAutomation)
      .mockResolvedValueOnce({ ...automationEnvelope, revision: "sha256:rev-1" })
      .mockResolvedValueOnce({
        ...automationEnvelope,
        revision: "sha256:rev-2",
        config: { ...automationEnvelope.config, max_concurrent_jobs: 8 },
      });

    vi.mocked(updateSettingsAutomation).mockResolvedValueOnce({
      section: "automation",
      scope: "user",
      revision: "sha256:rev-3",
      applied: true,
      active_config_hash: "sha256:test-active",
      active_generation: 3,
      apply_record_id: "cfg_apply_test_3",
      lifecycle: "live",
      next_action: "none",
      restart_required: false,
      write_target: "global-config",
    });

    const { queryClient, wrapper } = createWrapper();
    const { result } = renderHook(() => useSettingsAutomationPage(), { wrapper });

    await waitFor(() => expect(result.current.envelope?.revision).toBe("sha256:rev-1"));

    // First edit captures rev-1 as the draft's base revision.
    act(() => {
      result.current.setDraft({
        ...automationEnvelope.config,
        default_fire_limit: { max: 12, window: "1m" },
      });
    });

    // Background refetch brings rev-2 into Query cache before Save.
    await act(async () => {
      await queryClient.refetchQueries();
    });
    await waitFor(() => expect(result.current.envelope?.revision).toBe("sha256:rev-2"));

    // Save must still submit rev-1 so the server detects the concurrent edit instead of overwriting rev-2.
    act(() => {
      result.current.handleSave();
    });
    await waitFor(() => expect(updateSettingsAutomation).toHaveBeenCalledTimes(1));
    expect(updateSettingsAutomation).toHaveBeenCalledWith({
      config: {
        ...automationEnvelope.config,
        default_fire_limit: { max: 12, window: "1m" },
      },
      expected_revision: "sha256:rev-1",
    });
  });

  it("Should not auto-save edits made while a Reapply refetch is pending", async () => {
    vi.mocked(getSettingsAutomation).mockResolvedValue({
      ...automationEnvelope,
      revision: "sha256:rev-1",
    });

    const staleError = Object.assign(
      new Error("Settings changed since you last loaded this section."),
      {
        status: 409,
        code: "settings_stale",
        currentRevision: "sha256:rev-2",
      }
    );
    vi.mocked(updateSettingsAutomation).mockRejectedValueOnce(staleError);

    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useSettingsAutomationPage(), { wrapper });
    await waitFor(() => expect(result.current.envelope?.revision).toBe("sha256:rev-1"));

    act(() => {
      result.current.setDraft({ ...automationEnvelope.config, max_concurrent_jobs: 9 });
    });
    act(() => {
      result.current.handleSave();
    });
    await waitFor(() => expect(result.current.isSaveConflict).toBe(true));

    // Hold the Reapply refetch open while the operator edits another value.
    let resolveRefetch!: (value: SettingsAutomationSection) => void;
    vi.mocked(getSettingsAutomation).mockImplementationOnce(
      () =>
        new Promise<SettingsAutomationSection>(resolve => {
          resolveRefetch = resolve;
        })
    );

    // Start Reapply, then edit a field before its refetch resolves.
    act(() => {
      result.current.handleReapply();
    });
    act(() => {
      result.current.setDraft({ ...automationEnvelope.config, max_concurrent_jobs: 12 });
    });

    await act(async () => {
      resolveRefetch({
        ...automationEnvelope,
        revision: "sha256:rev-2",
        config: { ...automationEnvelope.config, timezone: "Europe/London" },
      });
    });
    await waitFor(() => expect(result.current.envelope?.revision).toBe("sha256:rev-2"));

    expect(updateSettingsAutomation).toHaveBeenCalledTimes(1);
    expect(result.current.draft?.max_concurrent_jobs).toBe(12);
  });
});
