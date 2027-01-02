import { useLocale } from "@compozy/i18n/react";
import { alwaysOnDraft, alwaysOnPatch, type AlwaysOnPanel } from "../../lib/always-on-settings";
import { alwaysOnFixture } from "../../mocks/always-on-fixtures";
import { AlwaysOnSettingsView } from "../always-on-settings-view";
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it } from "vitest";

import { UIProvider } from "@compozy/ui";

import {
  terminalAppearanceFixture,
  terminalSettingsFixture,
} from "../../mocks/terminal-settings-fixtures";
import { parsePositiveDurationMilliseconds } from "../../lib/terminal-settings-duration";
import { readTerminalSettings } from "../../lib/terminal-settings-projection";
import {
  TerminalSettingsSections,
  type TerminalSettingsConfig,
} from "../terminal-settings-sections";

/**
 * Canonical suite for the `[terminal]` settings projection (part of UT-117).
 *
 * Invariant: every documented key renders with its live value, a per-key refusal
 * is shown against the key it belongs to, and the surface offers no control the
 * runtime does not expose.
 */

function Harness({
  initial = terminalSettingsFixture,
  validationErrors = {},
}: {
  initial?: TerminalSettingsConfig;
  validationErrors?: Record<string, string | null>;
}) {
  const [draft, setDraft] = useState<Partial<TerminalSettingsConfig> | null>(initial);
  const [errors, setErrors] = useState(validationErrors);
  if (draft === null) return null;
  return (
    <UIProvider reducedMotion="never" skipAnimations>
      <TerminalSettingsSections
        draft={draft}
        setDraft={setDraft}
        onValidationError={(key, message) => setErrors(current => ({ ...current, [key]: message }))}
        validationErrors={errors}
      />
    </UIProvider>
  );
}

describe("TerminalSettingsSections", () => {
  it("Should preserve each appearance choice and reject a scrollback limit outside the supported range", async () => {
    const user = userEvent.setup();
    render(
      <Harness initial={{ ...terminalSettingsFixture, appearance: terminalAppearanceFixture }} />
    );
    const lines = screen.getByLabelText("Scrollback lines");
    expect(lines).toHaveValue("5000");
    await user.selectOptions(screen.getByLabelText("Cursor shape"), "underline");
    await user.click(screen.getByLabelText("Blink cursor"));
    const contrast = screen.getByRole("combobox", { name: "Minimum contrast ratio" });
    expect(contrast.id).not.toBe("");
    expect(contrast).toHaveAttribute(
      "aria-labelledby",
      screen.getByText("Minimum contrast ratio").id
    );
    expect(contrast).toHaveAccessibleDescription(
      "Automatic uses 4.5 in light themes and preserves the original colors in dark themes."
    );
    await user.selectOptions(contrast, "4.5");
    await user.clear(lines);
    await user.type(lines, "50001");
    expect(lines).toHaveAttribute("aria-invalid", "true");
    await user.clear(lines);
    await user.type(lines, "1000");
    expect(lines).not.toHaveAttribute("aria-invalid", "true");
    expect(screen.getByLabelText("Cursor shape")).toHaveValue("underline");
    expect(screen.getByLabelText("Blink cursor")).not.toBeChecked();
    expect(screen.getByLabelText("Minimum contrast ratio")).toHaveValue("4.5");
  });

  it("Should commit an entire decimal size and reject suffixes without replacing the last valid byte count", () => {
    const previous = getLocalePreference();
    try {
      setLocalePreference("pt-BR");
      render(<Harness />);
      const field = screen.getByLabelText("Histórico mantido por terminal");
      const row = screen.getByTestId("settings-terminal-scrollback-row");
      fireEvent.change(field, { target: { value: "1,5" } });
      expect(row).toHaveTextContent("1.572.864 bytes");
      for (const value of ["1,5 MB", "1,5,6", "1e12", "1,", "99999999999999999999"]) {
        fireEvent.change(field, { target: { value } });
        expect(field).toHaveAttribute("aria-invalid", "true");
        expect(row).toHaveTextContent("Digite um tamanho em bytes.");
        expect(row).toHaveTextContent("1.572.864 bytes");
      }
      fireEvent.change(field, { target: { value: "2.5" } });
      expect(field).not.toHaveAttribute("aria-invalid", "true");
      expect(row).toHaveTextContent("2.621.440 bytes");
    } finally {
      act(() => setLocalePreference(previous));
    }
  });

  it("Should render each documented key with its live value", () => {
    render(<Harness />);

    expect(screen.getByTestId("settings-terminal-default-shell")).toHaveValue("");
    expect(screen.getByTestId("settings-terminal-shell-integration")).toBeChecked();
    expect(screen.getByTestId("settings-terminal-detached-ttl")).toHaveValue("24h");
    expect(screen.getByTestId("settings-terminal-exit-retention")).toHaveValue("15m");
    expect(screen.getByTestId("settings-terminal-recording")).not.toBeChecked();
    expect(screen.getByTestId("settings-terminal-recording-retention")).toHaveValue("30");
    expect(screen.getByTestId("settings-terminal-max-per-workspace")).toHaveValue("32");
    expect(screen.getByTestId("settings-terminal-max-per-daemon")).toHaveValue("128");
    expect(screen.getByTestId("settings-terminal-max-subscribers")).toHaveValue("16");
    // 1 MiB, shown in the unit a person would read it in.
    expect(screen.getByLabelText("Scrollback kept per terminal")).toHaveValue("1");
    expect(screen.getByLabelText("Scrollback kept per terminal unit")).toHaveValue("MB");
    expect(screen.getByTestId("settings-terminal-recording-retention-row")).toHaveTextContent(
      "days"
    );
  });

  it("Should let the user read boundary help without changing shell integration", async () => {
    const user = userEvent.setup();
    render(<Harness />);

    const toggle = screen.getByTestId("settings-terminal-shell-integration");
    expect(toggle).toHaveAccessibleName("Mark command boundaries");
    const effect = screen.getByText(/agents can tell commands apart in terminal history/i);
    expect(effect).toBeVisible();
    expect(toggle).toHaveAccessibleDescription(
      /agents can tell commands apart in terminal history/i
    );
    expect(screen.queryByText(/shell markers/i)).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "About command boundaries" }));
    const hint = await screen.findByText(/shell markers.*where each command starts and ends/i);
    await user.keyboard("{Escape}");
    await waitFor(() => expect(hint).not.toBeInTheDocument());
    expect(effect).toBeVisible();
    expect(toggle).toBeChecked();
  });

  it("Should never project autonomy policy, which permissions owns", () => {
    const { container } = render(<Harness />);

    // The allowlist and its tiers live with the permissions surfaces; a control
    // here would be a second policy editor for the same decision.
    expect(container.textContent).not.toContain("allowlist");
    expect(container.textContent).not.toContain("Autonomy");
  });

  it("Should show a refusal against the key it belongs to", () => {
    render(
      <Harness validationErrors={{ detached_ttl: "detached_ttl must be a duration like 24h." }} />
    );

    const row = screen.getByTestId("settings-terminal-detached-ttl-row");
    expect(row).toHaveTextContent("detached_ttl must be a duration like 24h.");
    expect(screen.getByTestId("settings-terminal-exit-retention-row")).not.toHaveTextContent(
      "must be a duration"
    );
  });

  it("Should translate a shell validation error and preserve the command while editing", async () => {
    const user = userEvent.setup();
    render(<Harness />);
    const shell = screen.getByTestId("settings-terminal-default-shell");
    await user.type(shell, "relative/bash");
    const row = screen.getByTestId("settings-terminal-default-shell-row");
    expect(row).toHaveTextContent("Enter a command name or an absolute path.");
    const previous = getLocalePreference();
    try {
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(shell).toHaveValue("relative/bash");
      expect(row).toHaveTextContent("Digite o nome de um comando ou um caminho absoluto.");
      await user.clear(shell);
      expect(row).not.toHaveTextContent("caminho absoluto");
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should write an edited value back into the draft", async () => {
    const user = userEvent.setup();
    render(<Harness />);

    const shell = screen.getByTestId("settings-terminal-default-shell");
    await user.type(shell, "/bin/bash");

    expect(shell).toHaveValue("/bin/bash");
  });

  it("Should accept zero as never for idle agent terminals and refuse an empty value", async () => {
    const user = userEvent.setup();
    render(<Harness initial={{ ...terminalSettingsFixture, agent_idle_ttl: "10m0s" }} />);

    const field = screen.getByLabelText("Close idle agent terminals after");
    expect(field).toHaveValue("10m0s");
    await user.clear(field);
    expect(field).toHaveAttribute("aria-invalid", "true");
    await user.type(field, "0s");
    expect(field).toHaveValue("0s");
    expect(field).not.toHaveAttribute("aria-invalid", "true");
  });

  it("Should offer no idle agent setting when the daemon omits the key", () => {
    render(<Harness />);

    expect(screen.getByTestId("settings-terminal-detached-ttl")).toBeVisible();
    expect(screen.queryByTestId("settings-terminal-agent-idle-ttl")).not.toBeInTheDocument();
  });

  it("Should carry a limit change through to the control", async () => {
    const user = userEvent.setup();
    render(<Harness />);

    // Limits sit behind the Advanced fold.
    await user.click(screen.getByTestId("settings-advanced-toggle"));
    const limit = screen.getByTestId("settings-terminal-max-per-workspace");
    await user.clear(limit);
    await user.type(limit, "4");

    expect(limit).toHaveValue("4");
  });
});

/**
 * The projection that decides whether this section renders at all.
 *
 * Invariant: the form is hidden only when the daemon omitted the block. A
 * partial or mistyped key stays on the page and is named on its row.
 */
describe("readTerminalSettings", () => {
  const FULL_BLOCK = { ...terminalSettingsFixture, default_shell: "/bin/zsh" };

  it("Should distinguish legacy responses from a malformed appearance group", () => {
    const current = {
      ...FULL_BLOCK,
      agent_idle_ttl: "0s",
      appearance: terminalAppearanceFixture,
    };
    expect(readTerminalSettings({ terminal: current }).values).toEqual(current);
    const invalid = {
      ...current,
      appearance: { ...terminalAppearanceFixture, cursor_blink: "true" },
    };
    expect(readTerminalSettings({ terminal: invalid }).invalidKeys).toEqual(["appearance"]);
  });

  it("Should keep every value the daemon projected", () => {
    expect(readTerminalSettings({ terminal: FULL_BLOCK })).toEqual({
      status: "ready",
      values: FULL_BLOCK,
      invalidKeys: [],
    });
  });

  it("Should treat an empty default shell as a real answer", () => {
    // Empty is how "use the login shell" is spelled — it is present, so it is
    // a value, not a gap.
    const projected = readTerminalSettings({ terminal: { ...FULL_BLOCK, default_shell: "" } });

    expect(projected.status).toBe("ready");
    expect(projected.values.default_shell).toBe("");
    expect(projected.invalidKeys).toEqual([]);
  });

  it("Should keep the section and name a missing key", () => {
    for (const key of Object.keys(FULL_BLOCK)) {
      const partial = { ...FULL_BLOCK } as Record<string, unknown>;
      delete partial[key];
      const projected = readTerminalSettings({ terminal: partial });

      expect(projected.status).toBe("ready");
      expect(projected.invalidKeys).toEqual([key]);
      expect(projected.values).not.toHaveProperty(key);
    }
  });

  it("Should keep the section and name a value that is not the type the key requires", () => {
    const wrong: Array<[string, unknown]> = [
      ["default_shell", 7],
      ["detached_ttl", null],
      ["exit_retention", 15],
      ["shell_integration", "true"],
      ["recording", 0],
      ["scrollback_bytes", "1048576"],
      ["recording_retention_days", "30"],
      ["max_per_workspace", Number.NaN],
      ["max_per_daemon", Infinity],
      ["max_subscribers", false],
    ];
    for (const [key, value] of wrong) {
      const projected = readTerminalSettings({ terminal: { ...FULL_BLOCK, [key]: value } });
      expect(projected.status).toBe("ready");
      expect(projected.invalidKeys).toEqual([key]);
    }
  });

  it("Should parse every positive duration shape accepted by the form", () => {
    expect(parsePositiveDurationMilliseconds("1h30m")).toBe(5_400_000);
    expect(parsePositiveDurationMilliseconds("1.5s")).toBe(1_500);
    expect(parsePositiveDurationMilliseconds("250ms")).toBe(250);
    expect(parsePositiveDurationMilliseconds("0s")).toBeUndefined();
    expect(parsePositiveDurationMilliseconds("15 minutes")).toBeUndefined();
  });

  it("Should hide the form only when the block is absent", () => {
    expect(readTerminalSettings({}).status).toBe("absent");
    expect(readTerminalSettings({ terminal: {} }).status).toBe("absent");
    expect(readTerminalSettings(null).status).toBe("absent");
  });

  it("Should render named refusals when a key is missing", () => {
    const partial = { ...FULL_BLOCK } as Record<string, unknown>;
    delete partial.scrollback_bytes;
    const projected = readTerminalSettings({ terminal: partial });

    render(
      <UIProvider reducedMotion="never" skipAnimations>
        <TerminalSettingsSections
          draft={projected.values}
          setDraft={() => undefined}
          validationErrors={{
            scrollback_bytes: "scrollback_bytes is missing or invalid",
          }}
        />
      </UIProvider>
    );

    expect(screen.getByTestId("settings-terminal-scrollback-row")).toHaveTextContent(
      "scrollback_bytes is missing or invalid"
    );
    expect(screen.getByTestId("settings-terminal-default-shell")).toHaveValue("/bin/zsh");
  });
});

function AlwaysOnHarness({
  panel,
  config = alwaysOnFixture.config,
}: {
  panel: AlwaysOnPanel;
  config?: Parameters<typeof alwaysOnDraft>[0];
}) {
  const locale = useLocale();
  const [draft, setDraft] = useState(() => alwaysOnDraft(config, locale));
  return (
    <UIProvider reducedMotion="never" skipAnimations>
      <AlwaysOnSettingsView
        panel={panel}
        draft={draft}
        config={config}
        errors={alwaysOnPatch(panel, draft, locale).errors}
        onChange={setDraft}
      />
    </UIProvider>
  );
}

describe("Always-on controls", () => {
  it("Should keep built-ins read-only and reject invalid wildcards before saving", async () => {
    const user = userEvent.setup();
    render(<AlwaysOnHarness panel="inspection" />);
    await user.click(screen.getByRole("button", { name: /Built-in commands/ }));
    expect(screen.getByText("git status")).toBeVisible();
    expect(screen.getAllByRole("textbox")).toHaveLength(1);
    expect(screen.getByRole("textbox", { name: "Pattern 1" })).toHaveValue("make -n *");
    expect(screen.getByText("From config.toml")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Add pattern" }));
    const input = screen.getByRole("textbox", { name: "Pattern 2" });
    fireEvent.change(input, { target: { value: "tool file*" } });
    expect(input).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByRole("alert")).toHaveTextContent("separate argument");
    fireEvent.change(input, { target: { value: 'tool "two words" *' } });
    expect(input).toHaveAttribute("aria-invalid", "false");
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });
  it("Should retain the editable pattern when an identical earlier row is removed", async () => {
    const user = userEvent.setup();
    render(<AlwaysOnHarness panel="inspection" />);
    await user.click(screen.getByRole("button", { name: "Add pattern" }));
    const second = screen.getByRole("textbox", { name: "Pattern 2" });
    await user.type(second, "make -n *");
    await user.click(screen.getByRole("button", { name: "Remove pattern 1" }));
    expect(screen.getByRole("textbox", { name: "Pattern 1" })).toBe(second);
    expect(second).toHaveValue("make -n *");
    expect(screen.queryByText("From config.toml")).toBeNull();
  });
  it("Should keep the file source when an earlier pattern is removed", async () => {
    const user = userEvent.setup();
    const config = {
      ...alwaysOnFixture.config,
      inspection: [{ argv: ["make", "-n", "*"] }, { argv: ["git", "stash", "list"] }],
    };
    render(<AlwaysOnHarness panel="inspection" config={config} />);
    await user.click(screen.getByRole("button", { name: "Remove pattern 1" }));
    expect(screen.getByRole("textbox", { name: "Pattern 1" })).toHaveValue("git stash list");
    expect(screen.getByText("From config.toml")).toBeVisible();
  });
  it("Should keep the edited second reminder when it becomes the first reminder", async () => {
    const user = userEvent.setup();
    render(<AlwaysOnHarness panel="notifications" />);
    const second = screen.getByRole("textbox", { name: "Second reminder" });
    await user.clear(second);
    await user.type(second, "3h");
    await user.click(screen.getByRole("button", { name: "Remove reminder 1" }));
    expect(screen.getByRole("textbox", { name: "First reminder" })).toBe(second);
    expect(second).toHaveValue("3h");
  });
  it("Should translate the settings controls when the locale changes", async () => {
    const user = userEvent.setup();
    const previous = getLocalePreference();
    try {
      render(<AlwaysOnHarness panel="notifications" />);
      const notices = screen.getByRole("switch", { name: "Agent notices" });
      expect(notices).toBeChecked();
      await user.click(notices);
      expect(screen.getByRole("textbox", { name: "Quiet hours" })).toHaveValue("22:00-08:00");
      act(() => setLocalePreference("pt-BR"));
      expect(screen.getByRole("switch", { name: "Avisos dos agentes" })).not.toBeChecked();
      expect(screen.getByRole("textbox", { name: "Horário de silêncio" })).toHaveValue(
        "22:00-08:00"
      );
    } finally {
      act(() => setLocalePreference(previous));
    }
  });
  it("Should show both move limits and keep their values when the language changes", () => {
    const previous = getLocalePreference();
    try {
      render(<AlwaysOnHarness panel="agents" />);
      const size = screen.getByRole("textbox", { name: "Agent move size (MiB)" });
      const timeout = screen.getByRole("textbox", { name: "Time per move step" });
      expect(size).toHaveValue("16");
      expect(timeout).toHaveValue("10m0s");
      fireEvent.change(size, { target: { value: "257" } });
      fireEvent.change(timeout, { target: { value: "59s" } });
      expect(size).toHaveAttribute("aria-invalid", "true");
      expect(timeout).toHaveAttribute("aria-invalid", "true");
      act(() => setLocalePreference("pt-BR"));
      expect(
        screen.getByRole("textbox", { name: "Tamanho da transferência do agente (MiB)" })
      ).toHaveValue("257");
      expect(screen.getByRole("textbox", { name: "Tempo por etapa da transferência" })).toHaveValue(
        "59s"
      );
    } finally {
      act(() => setLocalePreference(previous));
    }
  });
  it("Should preserve exact bytes and accept both move limits", () => {
    const draft = alwaysOnDraft(
      { ...alwaysOnFixture.config, move_max_payload_bytes: 1048577 },
      "pt-BR"
    );
    expect(alwaysOnPatch("agents", draft, "pt-BR").config.move_max_payload_bytes).toBe(1048577);
    for (const [size, timeout] of [
      ["1", "1m"],
      ["256", "15m"],
    ] as const) {
      const patch = alwaysOnPatch(
        "agents",
        { ...draft, moveSize: size, moveTimeout: timeout },
        "pt-BR"
      );
      expect(patch.errors).toEqual({});
      expect(patch.config.move_max_payload_bytes).toBe(Number(size) * 1024 * 1024);
      expect(patch.config.move_phase_timeout).toBe(timeout);
    }
    const legacy = alwaysOnPatch(
      "agents",
      { ...draft, moveSize: undefined, moveTimeout: undefined },
      "pt-BR"
    );
    expect(legacy.config).not.toHaveProperty("move_max_payload_bytes");
    expect(legacy.config).not.toHaveProperty("move_phase_timeout");
  });
  it("Should set a daily notice limit for each agent and accept zero", async () => {
    const user = userEvent.setup();
    render(<AlwaysOnHarness panel="agents" />);
    const input = screen.getByRole("textbox", { name: "Daily notices per agent" });
    expect(input).toHaveValue("6");
    await user.clear(input);
    await user.type(input, "0");
    expect(input).toHaveValue("0");
    const draft = alwaysOnDraft(alwaysOnFixture.config, "en");
    for (const notices of ["0", "50"]) {
      const patch = alwaysOnPatch("agents", { ...draft, notices }, "en");
      expect(patch.errors).toEqual({});
      expect(patch.config.notices_per_day).toBe(Number(notices));
    }
    for (const notices of ["", "-1", "51", "1.2"]) {
      expect(alwaysOnPatch("agents", { ...draft, notices }, "pt-BR").errors.notices).toBe(
        "Digite um número inteiro de 0 a 50."
      );
    }
  });
  it("Should turn off only the memory step that uses a model", async () => {
    const user = userEvent.setup();
    render(<AlwaysOnHarness panel="agents" />);
    const tidy = screen.getByRole("switch", { name: "Join similar memory notes" });
    expect(tidy).toBeChecked();
    await user.click(tidy);
    expect(tidy).not.toBeChecked();
    expect(screen.getByRole("switch", { name: "Routine suggestions" })).toBeChecked();

    const draft = alwaysOnDraft({ ...alwaysOnFixture.config, memory_tidy: false }, "en");
    expect(alwaysOnPatch("agents", draft, "en").config).toMatchObject({
      memory_tidy: false,
      routine_suggestions: true,
    });
  });
  it("Should preserve argument boundaries and never submit the built-in commands", () => {
    const config = alwaysOnFixture.config;
    const draft = alwaysOnDraft(
      { ...config, inspection: [{ argv: ["tool", "two words", "*"] }] },
      "en"
    );
    expect(alwaysOnPatch("inspection", draft, "en")).toEqual({
      config: { inspection: [{ argv: ["tool", "two words", "*"] }] },
      errors: {},
    });
    for (const pattern of ["", "*", "/bin/tool -v", "tool *suffix", 'tool "unfinished']) {
      expect(
        alwaysOnPatch(
          "inspection",
          { ...draft, patterns: [{ id: "invalid", value: pattern }] },
          "en"
        ).errors["pattern-0"]
      ).toBeTruthy();
    }
  });
  it("Should validate reminder order, quiet hours and monthly limits before save", () => {
    const draft = alwaysOnDraft(alwaysOnFixture.config, "en");
    expect(
      Object.keys(
        alwaysOnPatch(
          "notifications",
          {
            ...draft,
            delays: [
              { id: "first", value: "2h" },
              { id: "second", value: "10m" },
            ],
            quiet: "24:00-09:00",
          },
          "en"
        ).errors
      )
    ).toEqual(["delay-1", "quiet"]);
    expect(
      alwaysOnPatch("notifications", { ...draft, delays: [], quiet: "", phoneNotices: false }, "en")
        .config
    ).toEqual({ reminder_delays: [], quiet_hours: "", notices: false });
    expect(
      Object.keys(
        alwaysOnPatch("agents", { ...draft, tokens: "-2", usd: "-1", expiry: "0s" }, "en").errors
      )
    ).toEqual(["tokens", "usd", "expiry"]);
    for (const members of ["", "0", "17", "2.5"]) {
      expect(Object.keys(alwaysOnPatch("agents", { ...draft, members }, "en").errors)).toEqual([
        "members",
      ]);
    }
    expect(
      alwaysOnPatch("agents", { ...draft, usd: "1,25" }, "pt-BR").config.monthly_usd_limit
    ).toBe(1.25);
    const localized = alwaysOnDraft(
      { ...alwaysOnFixture.config, monthly_usd_limit: 1.25 },
      "pt-BR"
    );
    expect(localized.usd).toBe("1,25");
    expect(alwaysOnPatch("agents", localized, "pt-BR").errors).toEqual({});
    expect(alwaysOnPatch("agents", localized, "pt-BR").config.monthly_usd_limit).toBe(1.25);
    expect(alwaysOnPatch("agents", { ...draft, usd: "1.000" }, "pt-BR").errors.usd).toBeTruthy();
    expect(alwaysOnPatch("agents", { ...draft, usd: "1,25" }, "en").errors.usd).toBeTruthy();
    expect(alwaysOnPatch("agents", { ...draft, usd: "1.2,5" }, "pt-BR").errors.usd).toBeTruthy();
    expect(alwaysOnPatch("agents", { ...draft, tokens: "0", usd: "0" }, "en").config).toEqual({
      monthly_token_limit: 0,
      monthly_usd_limit: 0,
      hold_timeout: "72h0m0s",
      delivery_check: true,
      routine_suggestions: true,
      memory_tidy: true,
      notices_per_day: 6,
      move_max_payload_bytes: 16 * 1024 * 1024,
      move_phase_timeout: "10m0s",
      swarm_enabled: true,
      swarm_max_live_members: 4,
    });
  });
});
