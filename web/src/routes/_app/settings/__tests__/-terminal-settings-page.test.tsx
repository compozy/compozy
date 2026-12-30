// Suite: Settings › Terminal route page
// Invariant: Terminal settings expose daemon defaults (max_per_workspace=32,
// recording_retention_days=30), reject invalid limits inline with an alert,
// and disable saving while any validation error is present.
// Boundary IN: TerminalSettingsPage, TerminalSettingsSections, and save-bar gating.
// Boundary OUT: general settings transport (use-settings-general-page).
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState, type SetStateAction } from "react";
import { describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";
import {
  terminalAppearanceFixture,
  terminalSettingsFixture,
} from "@/systems/settings/mocks/terminal-settings-fixtures";
import { renderWithTopbar } from "@/test/render-with-topbar";

interface TerminalPageDraft {
  terminal: typeof terminalSettingsFixture;
}

const mocks = vi.hoisted(() => ({
  updateInspection: vi.fn(),
  handleSave: vi.fn(),
  handleReset: vi.fn(),
  handleRetry: vi.fn(),
  handleReloadLatest: vi.fn(),
  handleReapply: vi.fn(),
}));

const initialDraft: TerminalPageDraft = {
  terminal: { ...terminalSettingsFixture, appearance: terminalAppearanceFixture },
};

vi.mock("@/systems/settings/adapters/settings-always-on-api", async () => {
  const { alwaysOnFixture } = await import("@/systems/settings/mocks/always-on-fixtures");
  return {
    getAlwaysOnSettings: vi.fn().mockResolvedValue(alwaysOnFixture),
    updateAlwaysOnSettings: mocks.updateInspection,
  };
});

vi.mock("@/systems/settings/hooks/use-settings-general-page", () => ({
  useSettingsGeneralPage: () => {
    const [draft, setDraft] = useState<TerminalPageDraft>(initialDraft);
    const [resetRevision, setResetRevision] = useState(0);
    const isDirty = JSON.stringify(draft) !== JSON.stringify(initialDraft);
    return {
      isLoading: false,
      error: null,
      envelope: { config: initialDraft },
      draft,
      setDraft: (update: SetStateAction<TerminalPageDraft | null>) => {
        setDraft(previous => {
          const next = typeof update === "function" ? update(previous) : update;
          return next ?? previous;
        });
      },
      isDirty,
      isSaving: false,
      isSaveConflict: false,
      saveError: null,
      warnings: undefined,
      lastAppliedLabel: null,
      restart: {
        isVisible: false,
        isRestartRequired: false,
        operationId: null,
        status: null,
        activeSessionCount: 0,
        trigger: vi.fn(),
        isTriggerPending: false,
        triggerError: null,
        dismiss: vi.fn(),
      },
      resetRevision,
      handleReset: () => {
        mocks.handleReset();
        setDraft(initialDraft);
        setResetRevision(revision => revision + 1);
      },
      handleReloadLatest: mocks.handleReloadLatest,
      handleReapply: mocks.handleReapply,
      handleSave: mocks.handleSave,
      handleRetry: mocks.handleRetry,
    };
  },
}));

import { TerminalSettingsPage } from "../-terminal-settings-page";

describe("TerminalSettingsPage", () => {
  it("Should save a valid inspection pattern with the source revision and no terminal defaults", async () => {
    const user = userEvent.setup();
    mocks.updateInspection.mockResolvedValue({
      section: "always-on",
      applied: true,
      revision: "v2",
      lifecycle: "live",
      next_action: "none",
    });
    renderWithTopbar(
      <UIProvider reducedMotion="never" skipAnimations>
        <TerminalSettingsPage />
      </UIProvider>
    );
    await user.click(await screen.findByRole("button", { name: "Add pattern" }));
    const input = screen.getByRole("textbox", { name: "Pattern 2" });
    const save = screen.getByTestId("settings-page-always-on-inspection-save");
    await user.type(input, "tool arg*");
    expect(save).toBeDisabled();
    expect(mocks.updateInspection).not.toHaveBeenCalled();
    await user.clear(input);
    await user.type(input, "tool *");
    await user.click(save);
    await waitFor(() => expect(mocks.updateInspection).toHaveBeenCalledTimes(1));
    expect(mocks.updateInspection.mock.calls[0][0]).toEqual({
      expected_revision: "v1",
      config: { inspection: [{ argv: ["make", "-n", "*"] }, { argv: ["tool", "*"] }] },
    });
    expect(mocks.handleSave).not.toHaveBeenCalled();
  });

  it("Should block saving an invalid history limit without losing cursor changes", async () => {
    const user = userEvent.setup();
    renderWithTopbar(
      <UIProvider reducedMotion="never" skipAnimations>
        <TerminalSettingsPage />
      </UIProvider>
    );
    await user.selectOptions(screen.getByLabelText("Cursor shape"), "bar");
    const lines = screen.getByLabelText("Scrollback lines");
    await user.clear(lines);
    await user.type(lines, "999");
    expect(screen.getByTestId("settings-page-terminal-save")).toBeDisabled();
    await user.type(lines, "9");
    expect(lines).toHaveValue("9999");
    expect(screen.getByLabelText("Cursor shape")).toHaveValue("bar");
    expect(screen.getByTestId("settings-page-terminal-save")).toBeEnabled();
  });

  it("Should discard an invalid scrollback draft even when the saved value never changed", async () => {
    const user = userEvent.setup();
    renderWithTopbar(
      <UIProvider reducedMotion="never" skipAnimations>
        <TerminalSettingsPage />
      </UIProvider>
    );
    const lines = screen.getByLabelText("Scrollback lines");
    await user.clear(lines);
    await user.type(lines, "50001");
    expect(lines).toHaveValue("50001");
    expect(lines).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByText("Enter a whole number from 1,000 to 50,000.")).toBeVisible();
    expect(screen.getByTestId("settings-page-terminal-save")).toBeDisabled();
    await user.click(screen.getByTestId("settings-page-terminal-reset"));
    expect(lines).toHaveValue("5000");
    expect(lines).not.toHaveAttribute("aria-invalid", "true");
    expect(screen.queryByText("Enter a whole number from 1,000 to 50,000.")).toBeNull();
    await user.selectOptions(screen.getByLabelText("Cursor shape"), "bar");
    expect(screen.getByTestId("settings-page-terminal-save")).toBeEnabled();
  });

  it("Should expose daemon defaults, show an inline alert for an invalid workspace limit, and disable Save", async () => {
    const user = userEvent.setup();
    renderWithTopbar(
      <UIProvider reducedMotion="never" skipAnimations>
        <TerminalSettingsPage />
      </UIProvider>
    );

    expect(screen.getByTestId("settings-terminal-default-shell")).toBeVisible();
    expect(screen.getByTestId("settings-terminal-recording-retention")).toHaveValue("30");

    // Limits live behind the Advanced fold.
    const advanced = screen.getByTestId("settings-page-terminal-advanced");
    await user.click(within(advanced).getByTestId("settings-advanced-toggle"));

    const limit = screen.getByTestId("settings-terminal-max-per-workspace");
    expect(limit).toHaveValue("32");

    await user.clear(limit);
    await user.type(limit, "0");

    const limitRow = screen.getByTestId("settings-terminal-max-per-workspace-row");
    expect(within(limitRow).getByRole("alert")).toHaveTextContent("Value must be 1 or greater.");
    expect(screen.getByTestId("settings-page-terminal-save")).toBeDisabled();

    // Restoring a valid positive limit clears the alert and unlocks Save.
    await user.clear(limit);
    await user.type(limit, "4");
    expect(within(limitRow).queryByRole("alert")).not.toBeInTheDocument();
    expect(screen.getByTestId("settings-page-terminal-save")).toBeEnabled();
  });
});
