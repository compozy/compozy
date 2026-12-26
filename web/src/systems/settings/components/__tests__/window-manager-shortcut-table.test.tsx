// Suite: Settings shortcut table
// Invariant: every registry command is listed and bindable, and every contested claim is
// refused by the daemon, named after the command that holds it, and transferable only by an
// explicit act that leaves the loser visibly unbound.
// Boundary IN: the table, its recorder, its alias cell, and the single write path they share.
// Boundary OUT: HTTP transport, chord grammar (window-manager-shortcuts suite), and the
// daemon's own conflict arbitration (settings package suites).
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import * as os from "@/systems/os";
import {
  parseSettingsWindowManagerSection,
  WindowManagerSettingsError,
  WindowManagerBindingsApplyError,
  windowManagerKeys,
  type WindowManagerSettingsWire,
} from "@/systems/os";

import { settingsReloadAppliedFixture } from "../../mocks/fixtures";
import { useWindowManagerAliasEditor } from "../../hooks/use-window-manager-alias-editor";
import { useWindowManagerBindingMutations } from "../../hooks/use-window-manager-binding-mutations";
import { useGlobalShortcutRecorder } from "../../hooks/use-global-shortcut-recorder";
import { useWindowManagerShortcutRecorder } from "../../hooks/use-window-manager-shortcut-recorder";
import {
  settingsGlobalShortcutRegistrations,
  settingsWindowManagerSectionFixture,
} from "../../mocks/window-manager-fixtures";
import { withCommandReset } from "../../lib/window-manager-shortcut-rows";
import { WindowManagerShortcutTable } from "../layouts/window-manager-shortcut-table";
import { WindowManagerGlobalHotkeys } from "../layouts/window-manager-global-hotkeys";

function sectionFrom(mutate: (wire: WindowManagerSettingsWire) => void = () => {}) {
  const wire = structuredClone(settingsWindowManagerSectionFixture) as WindowManagerSettingsWire;
  mutate(wire);
  return parseSettingsWindowManagerSection(wire);
}

/**
 * The live wiring, not a stand-in: the table, the recorder and the alias editor
 * share one write path, and most of what this suite proves lives in how they
 * react to the daemon's answer on that path.
 */
function ShortcutSurface({
  section = sectionFrom(),
  workspaceId = "workspace:alpha",
}: {
  section?: ReturnType<typeof sectionFrom>;
  workspaceId?: string;
}) {
  const mutations = useWindowManagerBindingMutations(workspaceId, undefined, section.revision);
  const recorder = useWindowManagerShortcutRecorder(section, mutations);
  const globalRecorder = useGlobalShortcutRecorder(section, mutations);
  const aliases = useWindowManagerAliasEditor(
    section,
    mutations,
    commandId => section.commands.find(command => command.id === commandId)?.title ?? commandId
  );
  return (
    <>
      <WindowManagerShortcutTable
        apply={mutations.apply}
        aliases={aliases}
        recorder={recorder}
        section={section}
      />
      <WindowManagerGlobalHotkeys recorder={globalRecorder} section={section} />
    </>
  );
}

/** Render binding editors with an isolated cache and explicit server/scope transitions. */
function renderTable(section?: ReturnType<typeof sectionFrom>) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const tree = (next?: ReturnType<typeof sectionFrom>, workspaceId?: string) => (
    <QueryClientProvider client={client}>
      <ShortcutSurface section={next ?? section} workspaceId={workspaceId} />
    </QueryClientProvider>
  );
  const view = render(tree());
  return {
    ...view,
    client,
    showScope: (workspaceId: string) => view.rerender(tree(undefined, workspaceId)),
    /** Re-renders with the section a later daemon answer would have served. */
    showSection: (next: ReturnType<typeof sectionFrom>) => view.rerender(tree(next)),
  };
}

/** Access the adapter I/O seam used to supply canonical sections and application receipts. */
function updateWindowManagerBindingsMock() {
  return vi.mocked(os.updateWindowManagerBindings);
}

describe("WindowManagerShortcutTable", () => {
  beforeEach(() => {
    vi.spyOn(os, "updateWindowManagerBindings").mockResolvedValue({
      section: sectionFrom(),
      apply: settingsReloadAppliedFixture,
    });
  });

  afterEach(() => {
    vi.restoreAllMocks();
    delete window.compozyShell;
  });

  it("Should mark global hotkeys as desktop-only in the browser [UT-150]", () => {
    renderTable();

    const globalHotkeys = screen.getByTestId("window-manager-global-hotkeys");
    expect(globalHotkeys).toHaveTextContent("Global hotkeys");
    expect(globalHotkeys).toHaveTextContent("desktop only");
    expect(globalHotkeys).toHaveTextContent("requires desktop shell");
    expect(
      within(globalHotkeys).getByRole("button", { name: /Record global hotkey/ })
    ).toBeDisabled();
  });

  it("distinguishes a Wayland portal registration from a confirmed shortcut", () => {
    window.compozyShell = {
      platform: "linux",
      on: vi.fn(() => () => {}),
      globalShortcuts: { sync: vi.fn(async () => []), status: vi.fn(async () => []) },
    };
    renderTable(
      sectionFrom(wire => {
        wire.global_shortcuts = settingsGlobalShortcutRegistrations([
          {
            command_id: "palette.summon.global",
            intended_chord: "meta+shift+Space",
            status: "registered",
            reason: "wayland_portal",
          },
        ]);
      })
    );
    const section = screen.getByTestId("window-manager-global-hotkeys");
    expect(section).toHaveTextContent("Wayland");
    expect(within(section).queryByText("active")).not.toBeInTheDocument();
  });

  it("Should show shell registration truth and the Accessibility deep link [UT-150]", () => {
    window.compozyShell = {
      platform: "darwin",
      on: vi.fn(() => () => {}),
      globalShortcuts: {
        sync: vi.fn(async () => []),
        status: vi.fn(async () => []),
      },
    };
    renderTable(
      sectionFrom(wire => {
        wire.global_shortcuts = settingsGlobalShortcutRegistrations([
          {
            command_id: "palette.summon.global",
            intended_chord: "meta+shift+KeyK",
            active_chord: "meta+shift+Space",
            status: "failed_in_use",
          },
          {
            command_id: "session.new",
            intended_chord: "meta+shift+KeyN",
            status: "failed_permission",
            reason: "Accessibility permission is required.",
            settings_url:
              "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility",
          },
          { command_id: "window.tab.new", intended_chord: "meta+KeyT", status: "registered" },
          {
            command_id: "window.tab.close",
            intended_chord: "meta+KeyW",
            status: "unsupported",
            reason: "The shortcut is not supported by Electron.",
          },
          {
            command_id: "window.tab.next",
            intended_chord: "meta+KeyL",
            status: "unsupported",
            reason: "desktop shell synchronization failed",
          },
        ]);
        wire.global_shortcuts.push({
          command_id: "window.tab.previous",
          intended_chord: "meta+KeyH",
        });
      })
    );

    const globalHotkeys = screen.getByTestId("window-manager-global-hotkeys");
    expect(globalHotkeys).toHaveTextContent("checking");
    expect(globalHotkeys).toHaveTextContent("active");
    expect(globalHotkeys).toHaveTextContent("captured");
    expect(globalHotkeys).toHaveTextContent("unsupported");
    expect(globalHotkeys).toHaveTextContent("The shortcut is not supported by Electron.");
    expect(globalHotkeys).toHaveTextContent("Accessibility permission is required.");
    expect(globalHotkeys).toHaveTextContent("unavailable — in use by another application");
    expect(globalHotkeys).toHaveTextContent("Accessibility permission required");
    expect(
      within(globalHotkeys).getByRole("button", { name: /Open System Settings/ })
    ).toHaveAttribute(
      "href",
      "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"
    );

    const previous = getLocalePreference();
    try {
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(globalHotkeys).toHaveTextContent("verificando");
      expect(globalHotkeys).toHaveTextContent("ativo");
      expect(globalHotkeys).toHaveTextContent("capturado");
      expect(globalHotkeys).toHaveTextContent("sem suporte");
      expect(globalHotkeys).toHaveTextContent(
        "É necessário conceder a permissão de acessibilidade."
      );
      expect(globalHotkeys).toHaveTextContent("O Electron não oferece suporte a este atalho.");
      expect(globalHotkeys).toHaveTextContent("falha ao sincronizar com o aplicativo de desktop");
      expect(globalHotkeys).toHaveTextContent("indisponível — outro aplicativo está usando");
      expect(globalHotkeys).toHaveTextContent("palette.summon.global");
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should write the whole global map when a shell hotkey is recorded [UT-150]", async () => {
    window.compozyShell = {
      platform: "darwin",
      on: vi.fn(() => () => {}),
      globalShortcuts: {
        sync: vi.fn(async () => []),
        status: vi.fn(async () => []),
      },
    };
    const user = userEvent.setup();
    renderTable();

    await user.click(
      within(screen.getByTestId("window-manager-global-hotkeys")).getByRole("button", {
        name: /Record global hotkey for palette\.summon\.global/,
      })
    );
    // While it listens, the name says so in place of the keys.
    expect(
      screen.getByRole("button", { name: /Record global hotkey for .* Press keys…/ })
    ).toBeInTheDocument();
    await user.keyboard("{Meta>}{Shift>}k{/Shift}{/Meta}");

    await waitFor(() => expect(updateWindowManagerBindingsMock()).toHaveBeenCalledTimes(1));
    expect(updateWindowManagerBindingsMock().mock.calls[0]?.[0]).toMatchObject({
      globalShortcuts: { "palette.summon.global": "meta+shift+KeyK" },
      workspaceId: "workspace:alpha",
    });
  });

  it("Should list the whole registry and narrow it by source [UT-148]", async () => {
    const user = userEvent.setup();
    renderTable();

    // Bindable-but-unavailable commands are still someone's to bind: the row
    // exists because the registry carries the command, not because this client
    // can run it right now.
    expect(screen.getByTestId("window-manager-shortcut-session.new")).toBeVisible();
    expect(screen.getByTestId("window-manager-shortcut-ext.notes.capture")).toBeVisible();
    expect(screen.getByTestId("window-manager-shortcut-window.move")).toBeVisible();

    await user.click(screen.getByTestId("shortcut-source-ext.notes"));

    expect(screen.getByTestId("window-manager-shortcut-ext.notes.capture")).toBeVisible();
    expect(screen.queryByTestId("window-manager-shortcut-session.new")).not.toBeInTheDocument();
  });

  it("Should name each recorder with its command and with what its chip shows", async () => {
    const user = userEvent.setup();
    renderTable(
      sectionFrom(wire => {
        wire.effective_shortcuts = {
          ...wire.effective_shortcuts,
          "window.close": ["alt+shift+KeyW"],
        };
      })
    );

    const close = screen.getByTestId("shortcut-recorder-window.close");
    expect(close).toHaveAccessibleName("Close window shortcut ⌥⇧W");
    expect(screen.getByTestId("shortcut-recorder-window.unsplit")).toHaveAccessibleName(
      "Move to new tab shortcut unbound"
    );

    await user.click(close);
    expect(close).toHaveAccessibleName("Close window shortcut Press keys…");
  });

  it("Should send the whole override map when a chord is recorded [UT-148]", async () => {
    const user = userEvent.setup();
    renderTable();

    await user.click(screen.getByTestId("shortcut-recorder-window.close"));
    await user.keyboard("{Meta>}{Shift>}j{/Shift}{/Meta}");

    await waitFor(() => expect(updateWindowManagerBindingsMock()).toHaveBeenCalledTimes(1));
    // The daemon replaces the map wholesale, so the write carries every override
    // in force — not just the one that changed.
    expect(updateWindowManagerBindingsMock().mock.calls[0]?.[0]).toMatchObject({
      workspaceId: "workspace:alpha",
      shortcuts: { "window.close": ["meta+shift+KeyJ"], "window.tab.new": ["meta+Digit3"] },
    });
  });

  it("Should keep printed Z for Undo when two AZERTY alternates are recorded across reloads", async () => {
    const user = userEvent.setup();
    const id = "layout.undo";
    const section = (saved: boolean) => ({
      ...sectionFrom(wire => {
        wire.commands.push({ id, title: "Undo layout", section: "Layout", source: "core" });
        wire.defaults[id] = ["meta+KeyZ"];
        wire.effective_shortcuts[id] = saved ? ["meta+KeyZ", "meta+KeyQ"] : ["meta+KeyZ"];
        if (saved) wire.config.shortcuts[id] = ["layout:meta+KeyZ", "meta+KeyQ"];
      }),
      layoutShortcuts: true,
    });
    const saved = section(true);
    const update = updateWindowManagerBindingsMock();
    update.mockResolvedValueOnce({ section: saved, apply: settingsReloadAppliedFixture });
    const view = renderTable(section(false));
    const alternate = () =>
      within(screen.getByTestId(`window-manager-shortcut-${id}`)).getByRole("button", {
        name: /Add an alternate shortcut/,
      });
    await user.click(alternate());
    fireEvent.keyDown(window, { key: "a", code: "KeyQ", metaKey: true });
    await waitFor(() => expect(update).toHaveBeenCalledTimes(1));
    expect(update.mock.calls[0]?.[0].shortcuts).toEqual(saved.config.shortcuts);
    view.showSection(saved);
    await waitFor(() => expect(alternate()).toBeEnabled());
    await user.click(alternate());
    fireEvent.keyDown(window, { key: "u", code: "KeyU", metaKey: true });
    await waitFor(() => expect(update).toHaveBeenCalledTimes(2));
    expect(update.mock.calls[1]?.[0].shortcuts?.[id]).toEqual([
      "layout:meta+KeyZ",
      "meta+KeyQ",
      "meta+KeyU",
    ]);
  });

  it("Should keep the AZERTY W key for Undo until Reset restores the printed Z", async () => {
    const user = userEvent.setup();
    const id = "layout.undo";
    const section = (saved: boolean) =>
      sectionFrom(wire => {
        wire.commands.push({ id, title: "Undo layout", section: "Layout", source: "core" });
        wire.defaults[id] = ["meta+KeyZ"];
        wire.effective_shortcuts[id] = ["meta+KeyZ"];
        if (saved) wire.config.shortcuts[id] = ["meta+KeyZ"];
      });
    const initial = section(false);
    const saved = section(true);
    const update = updateWindowManagerBindingsMock();
    update.mockResolvedValueOnce({ section: saved, apply: settingsReloadAppliedFixture });
    const view = renderTable(initial);
    expect(screen.getByTestId(`shortcut-reset-${id}`)).toBeDisabled();

    await user.click(screen.getByTestId(`shortcut-recorder-${id}`));
    fireEvent.keyDown(window, { key: "w", code: "KeyZ", metaKey: true });
    await waitFor(() => expect(update).toHaveBeenCalledTimes(1));
    expect(update.mock.calls[0]?.[0].shortcuts).toEqual(saved.config.shortcuts);

    view.showSection(saved);
    const reset = screen.getByTestId(`shortcut-reset-${id}`);
    await waitFor(() => expect(reset).toBeEnabled());
    await user.click(reset);
    await waitFor(() => expect(update).toHaveBeenCalledTimes(2));
    expect(update.mock.calls[1]?.[0].shortcuts).toEqual(initial.config.shortcuts);
  });

  it("Should block a taken chord naming its owner and transfer it only on overwrite [UT-148]", async () => {
    const user = userEvent.setup();
    // `session.new` ships with ⌘N in the fixture registry, so claiming it for
    // the notes command is exactly the daemon refusal the story describes.
    updateWindowManagerBindingsMock().mockRejectedValueOnce(
      new WindowManagerSettingsError(
        "conflict",
        409,
        "shortcut_conflict",
        "session.new",
        "meta+KeyN"
      )
    );
    const afterOverwrite = sectionFrom(wire => {
      wire.config.shortcuts = { ...wire.config.shortcuts, "session.new": [] };
      wire.effective_shortcuts = {
        ...wire.effective_shortcuts,
        "session.new": [],
        "ext.notes.capture": ["meta+KeyN"],
      };
    });
    updateWindowManagerBindingsMock().mockResolvedValueOnce({
      section: afterOverwrite,
      apply: settingsReloadAppliedFixture,
    });
    const view = renderTable();

    await user.click(screen.getByTestId("shortcut-recorder-ext.notes.capture"));
    await user.keyboard("{Meta>}n{/Meta}");

    const conflict = await screen.findByTestId("shortcut-conflict-ext.notes.capture");
    // The owner is named by its title, not by the id the daemon answered with.
    expect(conflict).toHaveTextContent("New session");
    expect(conflict).toHaveTextContent("⌘N is already used by");
    expect(updateWindowManagerBindingsMock()).toHaveBeenCalledTimes(1);
    expect(updateWindowManagerBindingsMock().mock.calls[0]?.[0]).not.toHaveProperty("overwrite");

    await user.click(within(conflict).getByRole("button", { name: "Overwrite" }));

    await waitFor(() => expect(updateWindowManagerBindingsMock()).toHaveBeenCalledTimes(2));
    expect(updateWindowManagerBindingsMock().mock.calls[1]?.[0]).toMatchObject({ overwrite: true });

    // The loser keeps its row and says what it lost.
    view.showSection(afterOverwrite);
    expect(screen.getByTestId("window-manager-shortcut-session.new")).toHaveTextContent("unbound");
  });

  it("Should keep Escape to itself while recording [UT-148]", async () => {
    const user = userEvent.setup();
    // The shell listens for Escape on `document` in the bubble phase and reads
    // it as "leave this surface" (`use-os-shortcuts.ts`). Cancelling a capture
    // must not also cost the operator their place.
    const shellListener = vi.fn();
    document.addEventListener("keydown", shellListener);
    renderTable();

    await user.click(screen.getByTestId("shortcut-recorder-window.close"));
    expect(screen.getByTestId("shortcut-recorder-window.close")).toHaveTextContent("Press keys…");
    shellListener.mockClear();
    await user.keyboard("{Escape}");

    expect(screen.getByTestId("shortcut-recorder-window.close")).not.toHaveTextContent(
      "Press keys…"
    );
    expect(shellListener).not.toHaveBeenCalled();
    expect(updateWindowManagerBindingsMock()).not.toHaveBeenCalled();
    document.removeEventListener("keydown", shellListener);
  });

  it("Should reset one command and every command [UT-148]", async () => {
    const user = userEvent.setup();
    renderTable();

    await user.click(screen.getByTestId("shortcut-reset-window.tab.new"));
    await waitFor(() => expect(updateWindowManagerBindingsMock()).toHaveBeenCalledTimes(1));
    expect(updateWindowManagerBindingsMock().mock.calls[0]?.[0].shortcuts).not.toHaveProperty(
      "window.tab.new"
    );

    await user.click(screen.getByTestId("shortcut-reset-all"));
    await waitFor(() => expect(updateWindowManagerBindingsMock()).toHaveBeenCalledTimes(2));
    expect(updateWindowManagerBindingsMock().mock.calls[1]?.[0].shortcuts).toEqual({});
  });

  it("Should mark a stored binding to a retired action and remove it on reset", async () => {
    const user = userEvent.setup();
    renderTable(
      sectionFrom(wire => {
        wire.config.shortcuts = {
          ...wire.config.shortcuts,
          "window.zoom": ["control+alt+Enter"],
        };
      })
    );

    const row = screen.getByTestId("window-manager-shortcut-window.zoom");
    expect(row).toHaveAttribute("data-state", "retired");
    expect(within(row).getByTestId("shortcut-retired-flag")).toBeInTheDocument();
    expect(screen.getByTestId("shortcut-recorder-window.zoom")).toBeDisabled();
    // A kept command keeps its ordinary row.
    expect(screen.getByTestId("window-manager-shortcut-window.tab.new")).not.toHaveAttribute(
      "data-state",
      "retired"
    );
    expect(screen.queryAllByTestId("shortcut-retired-flag")).toHaveLength(1);

    await user.click(screen.getByTestId("shortcut-reset-window.zoom"));

    await waitFor(() => expect(updateWindowManagerBindingsMock()).toHaveBeenCalledTimes(1));
    const sent = updateWindowManagerBindingsMock().mock.calls[0]?.[0].shortcuts;
    expect(sent).not.toHaveProperty("window.zoom");
    expect(sent).toHaveProperty("window.tab.new");
  });

  it("Should reject an alias holding whitespace without asking the daemon [UT-149]", async () => {
    const user = userEvent.setup();
    renderTable();

    const field = screen.getByTestId("shortcut-alias-session.new");
    await user.type(field, "new session");
    await user.tab();

    expect(screen.getByText("1–32 characters, no whitespace")).toBeVisible();
    expect(field).toHaveAttribute("aria-invalid", "true");
    expect(updateWindowManagerBindingsMock()).not.toHaveBeenCalled();
  });

  it("Should save a valid alias and block one already taken [UT-149]", async () => {
    const user = userEvent.setup();
    renderTable();

    await user.type(screen.getByTestId("shortcut-alias-session.new"), "ns");
    await user.tab();

    await waitFor(() => expect(updateWindowManagerBindingsMock()).toHaveBeenCalledTimes(1));
    expect(updateWindowManagerBindingsMock().mock.calls[0]?.[0].aliases).toMatchObject({
      "session.new": "ns",
    });

    updateWindowManagerBindingsMock().mockRejectedValueOnce(
      new WindowManagerSettingsError("conflict", 409, "alias_conflict", "session.new", null, "ns")
    );
    await user.type(screen.getByTestId("shortcut-alias-window.close"), "ns");
    await user.tab();

    const conflict = await screen.findByTestId("alias-conflict-window.close");
    expect(conflict).toHaveTextContent("ns is already used by New session");
    expect(within(conflict).getByRole("button", { name: "Move alias" })).toBeVisible();
  });

  it("Should surface a diagnostic for an override the daemon could not resolve [UT-148]", () => {
    renderTable(
      sectionFrom(wire => {
        wire.diagnostics = [{ command_id: "ext.gone.command", message: "unknown command id" }];
      })
    );

    expect(screen.getByText(/ext\.gone\.command: unknown command id/)).toBeVisible();
  });

  it("Should keep a sibling member override when resetting one range member [UT-148]", () => {
    const next = withCommandReset(
      {
        "window.tab.jump": ["meta+Digit1..8"],
        "window.tab.jump.3": ["meta+shift+Digit3"],
      },
      "window.tab.jump.1"
    );
    expect(next["window.tab.jump"]).toBeUndefined();
    expect(next["window.tab.jump.1"]).toBeUndefined();
    expect(next["window.tab.jump.3"]).toEqual(["meta+shift+Digit3"]);
    expect(next["window.tab.jump.2"]).toEqual(["meta+Digit2"]);
  });

  it("Should add an alternate onto the effective range-member chord [UT-148]", async () => {
    const user = userEvent.setup();
    renderTable(
      sectionFrom(wire => {
        wire.config.shortcuts = { "window.tab.jump": ["meta+Digit1..8"] };
        wire.effective_shortcuts = {
          ...wire.effective_shortcuts,
          "window.close": ["meta+KeyW"],
        };
      })
    );

    await user.click(
      within(screen.getByTestId("window-manager-shortcut-window.close")).getByRole("button", {
        name: "Add an alternate shortcut for Close window",
      })
    );
    await user.keyboard("{Meta>}{Shift>}w{/Shift}{/Meta}");

    await waitFor(() => expect(updateWindowManagerBindingsMock()).toHaveBeenCalledTimes(1));
    expect(updateWindowManagerBindingsMock().mock.calls[0]?.[0].shortcuts).toMatchObject({
      "window.close": ["meta+KeyW", "meta+shift+KeyW"],
      "window.tab.jump": ["meta+Digit1..8"],
    });
  });

  it("Should render an empty state when no global hotkeys are registered [UT-150]", () => {
    renderTable(
      sectionFrom(wire => {
        wire.global_shortcuts = [];
      })
    );

    expect(screen.getByTestId("window-manager-global-hotkeys")).toHaveTextContent(
      "No global hotkeys"
    );
  });
  it.each([
    ["restart-daemon", "Settings saved. Restart CompozyOS to apply."],
    ["new-session", "Settings saved. New sessions use this config."],
  ] as const)(
    "Should visibly preserve the %s action and warnings after a shortcut edit",
    async (next_action, message) => {
      updateWindowManagerBindingsMock().mockResolvedValueOnce({
        section: sectionFrom(),
        apply: {
          ...settingsReloadAppliedFixture,
          applied: false,
          next_action,
          warnings: ["A shell still needs the new keymap"],
        },
      });
      const user = userEvent.setup();
      renderTable();
      await user.click(screen.getByTestId("shortcut-reset-all"));
      expect(await screen.findByText(message)).toBeVisible();
      expect(screen.getByText("A shell still needs the new keymap")).toBeVisible();
    }
  );

  it.each(["retry", "none"] as const)(
    "Should cache persisted bindings and show %s application failure instead of successful reset",
    async next_action => {
      const saved = sectionFrom(wire => {
        wire.config.shortcuts = {};
      });
      updateWindowManagerBindingsMock().mockRejectedValueOnce(
        new WindowManagerBindingsApplyError({
          section: saved,
          apply: {
            ...settingsReloadAppliedFixture,
            applied: false,
            skipped: false,
            restart_required: false,
            next_action,
            warnings: ["Renderer unavailable"],
          },
        })
      );
      const user = userEvent.setup();
      const { client } = renderTable();
      await user.click(screen.getByTestId("shortcut-reset-all"));
      expect(await screen.findByRole("alert")).toHaveTextContent(
        /Settings saved, but (apply failed|not applied)\./
      );
      expect(screen.getByRole("alert")).toHaveTextContent("Renderer unavailable");
      expect(screen.queryByText("Every shortcut restored to its default.")).not.toBeInTheDocument();
      expect(client.getQueryData(windowManagerKeys.config("workspace:alpha"))).toEqual(saved);
      await user.click(screen.getByTestId("shortcut-reset-all"));
      expect(await screen.findByText("Settings saved and applied.")).toBeVisible();
      expect(updateWindowManagerBindingsMock()).toHaveBeenCalledTimes(2);
    }
  );

  it("Should reconcile a late binding result only into the workspace that submitted it", async () => {
    let finish!: (result: os.WindowManagerBindingsResult) => void;
    updateWindowManagerBindingsMock().mockImplementationOnce(
      () =>
        new Promise(resolve => {
          finish = resolve;
        })
    );
    const user = userEvent.setup();
    const { client, showScope } = renderTable();
    await user.click(screen.getByTestId("shortcut-reset-all"));
    await waitFor(() => expect(updateWindowManagerBindingsMock()).toHaveBeenCalledTimes(1));
    showScope("workspace:beta");
    const saved = sectionFrom(wire => {
      wire.config.shortcuts = {};
    });
    finish({ section: saved, apply: settingsReloadAppliedFixture });
    await waitFor(() =>
      expect(client.getQueryData(windowManagerKeys.config("workspace:alpha"))).toEqual(saved)
    );
    expect(client.getQueryData(windowManagerKeys.config("workspace:beta"))).toBeUndefined();
    expect(screen.queryByText("Settings saved and applied.")).not.toBeInTheDocument();
  });

  it("Should keep the conflict base revision when overwriting after another tab refreshed shortcuts", async () => {
    const initial = sectionFrom(wire => {
      wire.revision = "sha256:rev-1";
    });
    const refreshed = sectionFrom(wire => {
      wire.revision = "sha256:rev-2";
      wire.config.shortcuts = {
        ...wire.config.shortcuts,
        "window.close": ["meta+shift+KeyW"],
      };
    });
    updateWindowManagerBindingsMock().mockRejectedValueOnce(
      new WindowManagerSettingsError(
        "Shortcut conflict",
        409,
        "shortcut_conflict",
        "session.new",
        "meta+KeyN"
      )
    );
    const user = userEvent.setup();
    const view = renderTable(initial);

    await user.click(screen.getByTestId("shortcut-recorder-ext.notes.capture"));
    await user.keyboard("{Meta>}n{/Meta}");

    const conflict = await screen.findByTestId("shortcut-conflict-ext.notes.capture");
    expect(updateWindowManagerBindingsMock()).toHaveBeenCalledTimes(1);
    expect(updateWindowManagerBindingsMock().mock.calls[0]?.[0]).toMatchObject({
      expectedRevision: "sha256:rev-1",
    });

    // Another tab changes an unrelated shortcut and this tab refreshes to rev-2 before Overwrite.
    view.showSection(refreshed);
    await user.click(within(conflict).getByRole("button", { name: "Overwrite" }));

    await waitFor(() => expect(updateWindowManagerBindingsMock()).toHaveBeenCalledTimes(2));
    expect(updateWindowManagerBindingsMock().mock.calls[1]?.[0]).toMatchObject({
      overwrite: true,
      expectedRevision: "sha256:rev-1",
    });
  });
});
