// Suite: Settings › Automation route composition.
// Invariant: the Manage group links to the one Automations window with combined counts, and
// the engine/limit fields keep their config keys under the plain automation labels.
// The timezone picker searches IANA choices, preserves unmatched input, uses the daemon host zone,
// and clears an override so schedules inherit the CompozyOS time zone.
// The "Check first" step has one switch on the page and its limits in the advanced group. A daemon
// that does not send these keys shows no row for them.
// Owning layer: Settings Automation route page. Boundary OUT: the settings page model (owned
// by use-settings-automation-page.test.tsx) and the router.
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState, type AnchorHTMLAttributes, type PropsWithChildren } from "react";
import { describe, expect, it, vi } from "vitest";

import type { SettingsAutomationSection } from "@/systems/settings";

const envelope: SettingsAutomationSection = {
  section: "automation",
  scope: "user",
  available_scopes: ["user"],
  config: {
    enabled: true,
    timezone: "UTC",
    timezone_inherited: false,
    max_concurrent_jobs: 4,
    default_fire_limit: { max: 5, window: "1m" },
    prechecks_enabled: true,
    prechecks_timeout: "30s",
    prechecks_max_concurrent: 4,
    prechecks_min_interval: "1m0s",
    prechecks_failure_threshold: 3,
  },
  runtime: {
    host_timezone: "America/Sao_Paulo",
    inherited_timezone: "Europe/Paris",
    available: false,
    running: false,
    scheduler_running: false,
    job_enabled: 3,
    job_total: 4,
    trigger_enabled: 3,
    trigger_total: 3,
  },
  links: [],
};

vi.mock("@/systems/settings/components/always-on-settings", () => ({
  AlwaysOnAgentSettings: () => null,
}));

vi.mock("@tanstack/react-router", () => ({
  Link: ({ to, children, ...props }: AnchorHTMLAttributes<HTMLAnchorElement> & { to: string }) => (
    <a href={to} {...props}>
      {children}
    </a>
  ),
}));

vi.mock("@/systems/settings/hooks/use-settings-automation-page", () => ({
  useSettingsAutomationPage: () => {
    const [draft, setDraft] = useState(envelope.config);
    return {
      envelope,
      draft,
      setDraft,
      restart: { isVisible: false },
      isLoading: false,
      error: null,
      isDirty: false,
      isSaving: false,
      saveError: null,
      warnings: [],
      lastAppliedLabel: null,
      handleSave: vi.fn(),
      handleReset: vi.fn(),
      handleRetry: vi.fn(),
    };
  },
}));

vi.mock("@/systems/settings", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/settings")>()),
  SettingsPageFrame: ({ children }: PropsWithChildren) => <main>{children}</main>,
  SettingsSaveBar: () => null,
  useSettingsSaveBarState: () => ({ kind: "clean" }),
  useSettingsTopbar: vi.fn(),
}));

import { AutomationSettingsPage } from "../-automation-settings-page";

describe("AutomationSettingsPage", () => {
  it("Should search IANA zones and explain a mismatch with the daemon host", async () => {
    const user = userEvent.setup();
    render(<AutomationSettingsPage />);
    expect(
      screen.getByText("Schedules use UTC. The machine running CompozyOS uses America/Sao_Paulo.")
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Schedule time zone UTC" }));
    await user.type(screen.getByRole("combobox", { name: "Search time zones" }), "Tokyo");
    await user.click(await screen.findByRole("option", { name: "Asia/Tokyo" }));
    expect(
      screen.getByRole("button", { name: "Schedule time zone Asia/Tokyo" })
    ).toBeInTheDocument();
    await user.click(
      screen.getByRole("button", { name: "Use this machine’s time zone (America/Sao_Paulo)" })
    );
    // The shortcut has no use for the zone it just set, so it goes away and the field has the focus.
    expect(
      screen.getByRole("button", { name: "Schedule time zone America/Sao_Paulo" })
    ).toHaveFocus();
    expect(screen.queryByRole("button", { name: /^Use this machine/ })).not.toBeInTheDocument();
    expect(screen.queryByText(/Schedules use/)).not.toBeInTheDocument();
  });

  it("Should clear the override so schedules inherit the CompozyOS time zone", async () => {
    const user = userEvent.setup();
    render(<AutomationSettingsPage />);
    await user.click(screen.getByRole("button", { name: "Schedule time zone UTC" }));
    await user.click(
      await screen.findByRole("option", { name: "Use your CompozyOS time zone (Europe/Paris)" })
    );
    expect(
      screen.getByRole("button", { name: "Schedule time zone Europe/Paris (inherited)" })
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        "Schedules use your CompozyOS time zone, Europe/Paris. Change it in General."
      )
    ).toBeInTheDocument();
    // Picking the inherited zone itself keeps inheriting instead of creating an override.
    await user.click(
      screen.getByRole("button", { name: "Schedule time zone Europe/Paris (inherited)" })
    );
    await user.type(screen.getByRole("combobox", { name: "Search time zones" }), "Paris");
    await user.click(await screen.findByRole("option", { name: "Europe/Paris" }));
    expect(
      screen.getByRole("button", { name: "Schedule time zone Europe/Paris (inherited)" })
    ).toBeInTheDocument();
  });

  it("Should offer no machine-zone shortcut while schedules inherit that zone", async () => {
    const user = userEvent.setup();
    const { runtime } = envelope;
    envelope.runtime = { ...runtime, inherited_timezone: "America/Sao_Paulo" };
    try {
      render(<AutomationSettingsPage />);
      expect(screen.getByRole("button", { name: /^Use this machine/ })).toBeInTheDocument();
      await user.click(screen.getByRole("button", { name: "Schedule time zone UTC" }));
      await user.click(
        await screen.findByRole("option", {
          name: "Use your CompozyOS time zone (America/Sao_Paulo)",
        })
      );
      expect(
        screen.getByRole("button", { name: "Schedule time zone America/Sao_Paulo (inherited)" })
      ).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: /^Use this machine/ })).not.toBeInTheDocument();
    } finally {
      envelope.runtime = runtime;
    }
  });

  it.each(["Invalid/Zone", "+03:00"])(
    "Should preserve the zone for non-IANA search %s",
    async search => {
      const user = userEvent.setup();
      render(<AutomationSettingsPage />);
      await user.click(screen.getByRole("button", { name: "Schedule time zone UTC" }));
      await user.type(screen.getByRole("combobox", { name: "Search time zones" }), search);
      expect(await screen.findByText("No time zones found.")).toBeInTheDocument();
      await user.keyboard("{Escape}");
      expect(screen.getByRole("button", { name: "Schedule time zone UTC" })).toBeInTheDocument();
    }
  );

  it("Should select a valid fixed-offset IANA zone missing from the browser list", async () => {
    const user = userEvent.setup();
    render(<AutomationSettingsPage />);
    await user.click(screen.getByRole("button", { name: "Schedule time zone UTC" }));
    await user.type(screen.getByRole("combobox", { name: "Search time zones" }), "Etc/GMT+3");
    await user.click(await screen.findByRole("option", { name: "Etc/GMT+3" }));
    expect(
      screen.getByRole("button", { name: "Schedule time zone Etc/GMT+3" })
    ).toBeInTheDocument();
  });

  it("Should link one Automations row with combined counts and plain labels [UT-113]", async () => {
    const user = userEvent.setup();
    render(<AutomationSettingsPage />);

    const manage = screen.getByTestId("settings-page-automation-operational-links");
    const row = screen.getByTestId("settings-page-automation-link-automations");
    expect(manage.querySelectorAll("a")).toHaveLength(1);
    expect(row).toHaveAttribute("href", "/automations");
    expect(row).toHaveTextContent("Automations");
    expect(row).toHaveTextContent("7 automations, 6 on · 4 scheduled, 3 on events");

    expect(screen.getByTestId("settings-page-automation-runtime-unavailable")).toHaveTextContent(
      "Turn on Run automation and restart CompozyOS. Your automations wait until then."
    );
    await user.click(screen.getByRole("button", { name: "About schedule time zone" }));
    expect(await screen.findByText("Scheduled automations use this time zone")).toBeInTheDocument();

    await user.click(screen.getByText("Advanced — limits"));
    expect(screen.getByTestId("settings-page-automation-max-concurrent")).toHaveTextContent(
      "Scheduled automations at once"
    );
    await user.click(screen.getByRole("button", { name: "About scheduled automations at once" }));
    expect(
      await screen.findByText("How many scheduled automations can run at the same time")
    ).toBeInTheDocument();
    expect(screen.getByText("automation.max_concurrent_jobs")).toBeInTheDocument();

    expect(screen.getByTestId("settings-page-automation-fire-limit-max")).toHaveTextContent(
      "Default run limit"
    );
    await user.click(screen.getByRole("button", { name: "About default run limit" }));
    expect(
      await screen.findByText("How often a new automation can start work")
    ).toBeInTheDocument();
    expect(screen.getByText("automation.default_fire_limit")).toBeInTheDocument();
  });

  it("Should say what stops without checks, and keep their limits in the advanced group", async () => {
    const user = userEvent.setup();
    render(<AutomationSettingsPage />);

    const enabled = screen.getByRole("switch", { name: "Use the “Check first” step" });
    expect(enabled).toHaveAccessibleDescription(/do not start on their schedule/);
    await user.click(enabled);
    expect(enabled).not.toBeChecked();

    await user.click(screen.getByText("Advanced — limits"));
    const interval = screen.getByRole("combobox", { name: "Shortest time between checks" });
    expect(interval).toHaveDisplayValue("1 minute");
    await user.selectOptions(interval, "5 minutes");
    expect(interval).toHaveDisplayValue("5 minutes");
    expect(screen.getByRole("combobox", { name: "Time limit for a check" })).toHaveDisplayValue(
      "30 seconds"
    );

    const atOnce = screen.getByRole("textbox", { name: "Checks at once" });
    expect(atOnce).toHaveAccessibleDescription(/after CompozyOS restarts/);
    await user.clear(atOnce);
    await user.type(atOnce, "33");
    expect(screen.getByText("Value must be 32 or less.")).toBeInTheDocument();
    const failures = screen.getByRole("textbox", { name: "Failures before a notice" });
    await user.clear(failures);
    await user.type(failures, "0");
    expect(screen.getByText("Value must be 1 or greater.")).toBeInTheDocument();
  });

  it("Should offer the whole range of a check and keep a time limit that is not a preset", async () => {
    const user = userEvent.setup();
    const { config } = envelope;
    envelope.config = { ...config, prechecks_timeout: "1m30s" };
    try {
      render(<AutomationSettingsPage />);
      await user.click(screen.getByText("Advanced — limits"));
      const timeout = screen.getByRole("combobox", { name: "Time limit for a check" });
      expect(timeout).toHaveDisplayValue("90 seconds");
      await user.selectOptions(
        screen.getByRole("combobox", { name: "Shortest time between checks" }),
        "5 minutes"
      );
      expect(timeout).toHaveDisplayValue("90 seconds");
      for (const limit of ["1 second", "5 minutes"]) {
        await user.selectOptions(timeout, limit);
        expect(timeout).toHaveDisplayValue(limit);
      }
    } finally {
      envelope.config = config;
    }
  });

  it("Should show no row for checks when the daemon sends no value", async () => {
    const user = userEvent.setup();
    const { config } = envelope;
    envelope.config = {
      enabled: true,
      timezone: "UTC",
      max_concurrent_jobs: 4,
      default_fire_limit: { max: 5, window: "1m" },
    };
    try {
      render(<AutomationSettingsPage />);
      await user.click(screen.getByText("Advanced — limits"));
      expect(screen.getByTestId("settings-page-automation-max-concurrent")).toBeInTheDocument();
      expect(screen.queryByTestId(/^settings-page-automation-checks-/)).toBeNull();
    } finally {
      envelope.config = config;
    }
  });
});
