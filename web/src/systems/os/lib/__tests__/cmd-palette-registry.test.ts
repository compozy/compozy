// Suite: cmd-palette registry projection
// Invariant: one projection turns the daemon's structural catalog plus this
// client's context into what every surface renders — chords formatted from the
// daemon keymap (never a TypeScript literal), hidden commands omitted, disabled
// commands kept with their verbatim reason, and one entry per id.
// Boundary IN: the projection's assembly and chord formatting.
// Boundary OUT: predicate semantics (availability suite), hydration, dispatch.
import { describe, expect, it } from "vitest";

import { SETTINGS_SECTIONS, findSettingsSection } from "@/systems/settings/lib/sections";
import { commandMatchesQuery } from "../cmd-palette-sections";
import { eligiblePaletteKeyBinding, paletteKeyBindings } from "../cmd-palette-keymap";
import { browserDesktopKeymap } from "../browser-shell-key";
import { buildPaletteRegistry, EMPTY_PALETTE_REGISTRY } from "../cmd-palette-registry";
import type { CmdPaletteStructuralCatalog } from "../cmd-palette-types";

function catalog(
  commands: readonly Partial<CmdPaletteStructuralCatalog["commands"][number]>[]
): CmdPaletteStructuralCatalog {
  return {
    catalogRevision: "sha256:test",
    sources: [{ source: "core", status: "healthy" }],
    commands: commands.map(command => ({
      id: "window.close",
      title: "Close window",
      section: "Window",
      icon: "x-square",
      source: "core",
      bindings: [],
      alias: null,
      destructive: false,
      availability_exempt: false,
      arguments: [],
      action: { kind: "client_op", op: "window.close" },
      execution: { retry_safe: false, single_flight: true },
      ...command,
    })) as CmdPaletteStructuralCatalog["commands"],
  };
}

const context = {
  "window.focused": true,
  "window.floating": false,
  "window.stacked": false,
  "desktop.windowCount": 1,
  "scope.global": false,
  "shell.desktop": false,
  "session.focused.state": "",
  "workspace.trusted": true,
} as const;

const base = { context, daemonReachable: true, stale: false, platform: "MacIntel" };

describe("cmd-palette registry projection", () => {
  it("Should keep a saved physical shortcut ahead of a moved default without taking native Undo", () => {
    const commands = catalog([
      { id: "layout.undo", bindings: ["meta+KeyZ"] },
      { id: "window.close", bindings: ["meta+KeyW"] },
    ]);
    const registry = buildPaletteRegistry({
      ...base,
      catalog: commands,
      shortcutOverrides: { "window.close": ["meta+KeyW"] },
    });
    const bindings = paletteKeyBindings(registry);
    const azerty = new KeyboardEvent("keydown", { code: "KeyW", key: "z", metaKey: true });
    const moved = new KeyboardEvent("keydown", { code: "KeyZ", key: "w", metaKey: true });
    expect(eligiblePaletteKeyBinding(azerty, bindings, "meta", "none")?.commandId).toBe(
      "window.close"
    );
    expect(eligiblePaletteKeyBinding(azerty, bindings, "meta", "text")).toBeNull();
    expect(eligiblePaletteKeyBinding(azerty, bindings, "meta", "page")).toBeNull();
    expect(eligiblePaletteKeyBinding(moved, bindings, "meta", "none")).toBeNull();
    expect(browserDesktopKeymap(bindings, "meta")).toContainEqual(
      expect.objectContaining({ code: "KeyW", physical: true })
    );

    const defaults = paletteKeyBindings(buildPaletteRegistry({ ...base, catalog: commands }));
    expect(eligiblePaletteKeyBinding(azerty, defaults, "meta", "none")?.commandId).toBe(
      "layout.undo"
    );
    expect(eligiblePaletteKeyBinding(moved, defaults, "meta", "none")?.commandId).toBe(
      "window.close"
    );
  });

  it("Should keep the printed Undo key when a physical alternate was saved on AZERTY", () => {
    const id = "layout.undo";
    const registry = buildPaletteRegistry({
      ...base,
      catalog: catalog([{ id, bindings: ["meta+KeyZ", "meta+KeyQ"] }]),
      shortcutOverrides: { [id]: ["layout:meta+KeyZ", "meta+KeyQ"] },
    });
    const bindings = paletteKeyBindings(registry);
    const run = (code: string, key: string) =>
      eligiblePaletteKeyBinding(
        new KeyboardEvent("keydown", { code, key, metaKey: true }),
        bindings,
        "meta",
        "none"
      )?.commandId;
    expect(run("KeyW", "z")).toBe(id);
    expect(run("KeyZ", "w")).toBeUndefined();
    expect(run("KeyQ", "a")).toBe(id);
    expect(run("KeyA", "q")).toBeUndefined();
  });

  it("Should keep physical keyboard matching local to the command that saved it", () => {
    const registry = buildPaletteRegistry({
      ...base,
      catalog: catalog([
        { id: "layout.undo", bindings: ["meta+KeyZ"] },
        { id: "ext.notes.capture", bindings: ["meta+KeyZ"] },
      ]),
      shortcutOverrides: { "ext.notes.capture": ["meta+KeyZ"] },
    });
    const bindings = paletteKeyBindings(registry);
    const printedZ = new KeyboardEvent("keydown", { code: "KeyW", key: "z", metaKey: true });
    const printedW = new KeyboardEvent("keydown", { code: "KeyZ", key: "w", metaKey: true });
    expect(eligiblePaletteKeyBinding(printedZ, bindings, "meta", "none")?.commandId).toBe(
      "layout.undo"
    );
    expect(eligiblePaletteKeyBinding(printedW, bindings, "meta", "none")?.commandId).toBe(
      "ext.notes.capture"
    );
  });

  it("Should localize core commands and preserve English search, aliases and extension metadata", () => {
    const raw = catalog([
      { alias: "my-close" },
      { id: "ext.notes.close", source: "ext.notes", title: "Close window" },
      { id: "window.tab.jump.4", title: "Go to tab 4" },
      {
        id: "profile.delete",
        title: "Delete profile",
        arguments: [{ name: "profile", type: "text", required: true, placeholder: "Profile name" }],
        confirmation: { title: "Delete profile?", confirm: "Delete" },
      },
    ]);
    const pt = buildPaletteRegistry({ ...base, catalog: raw, locale: "pt-BR" });
    const close = pt.byId.get("window.close");
    if (!close) throw new Error("The registry must include window.close.");
    expect(close).toMatchObject({ title: "Fechar janela", alias: "my-close", section: "Window" });
    expect(commandMatchesQuery(close, "Fechar janela")).toBe(true);
    expect(commandMatchesQuery(close, "Close window")).toBe(true);
    expect(pt.byId.get("ext.notes.close")?.title).toBe("Close window");
    expect(pt.byId.get("window.tab.jump.4")?.title).toBe("Ir para a aba 4");
    expect(pt.byId.get("profile.delete")).toMatchObject({
      arguments: [{ name: "profile", placeholder: "Nome do perfil" }],
      confirmation: { title: "Excluir perfil?", confirm: "Excluir" },
    });
    const en = buildPaletteRegistry({ ...base, catalog: raw, locale: "en" });
    expect(en.byId.get("window.close")?.title).toBe("Close window");
    expect(en.byId.get("profile.delete")?.arguments[0]?.placeholder).toBe("Profile name");
  });

  it("Should use every translated Settings page name and retain English search terms", () => {
    const english = SETTINGS_SECTIONS;
    const raw = catalog(
      english.map(({ slug, label }) => ({
        id: `settings.${slug}`,
        title: `Settings → ${label}`,
        section: "Settings",
      }))
    );
    const registry = buildPaletteRegistry({ ...base, catalog: raw, locale: "pt-BR" });
    for (const { slug, label: englishLabel } of english) {
      const label = findSettingsSection(slug, "pt-BR")?.label;
      const command = registry.byId.get(`settings.${slug}`);
      expect(command?.title).toBe(`Configurações → ${label}`);
      expect(command?.keywords).toContain(`Settings → ${englishLabel}`);
    }
  });

  it("Should format every chord from the daemon keymap", () => {
    const registry = buildPaletteRegistry({
      ...base,
      catalog: catalog([{ bindings: ["meta+KeyW", "control+shift+KeyW"] }]),
    });
    expect(registry.byId.get("window.close")?.chords).toEqual(["⌘W", "⌃⇧W"]);
  });

  it("Should follow the platform's primary modifier rather than hardcoding ⌘", () => {
    const registry = buildPaletteRegistry({
      ...base,
      platform: "Linux x86_64",
      catalog: catalog([{ bindings: ["meta+KeyW"] }]),
    });
    expect(registry.byId.get("window.close")?.chords).toEqual(["⌃W"]);
  });

  it("Should leave an unbound command without a chord instead of inventing one", () => {
    const registry = buildPaletteRegistry({ ...base, catalog: catalog([{}]) });
    expect(registry.byId.get("window.close")?.chords).toEqual([]);
  });

  it("Should omit hidden commands and keep disabled ones with their reason", () => {
    const registry = buildPaletteRegistry({
      ...base,
      catalog: catalog([
        {
          id: "window.move",
          when: [{ key: "shell.desktop", value: true, reason: "requires an attached shell" }],
        },
        {
          id: "layout.arrange.two-up",
          title: "Arrange two-up",
          when: [
            {
              key: "desktop.windowCount",
              operator: "greater_than_or_equal",
              value: 2,
              reason: "needs two windows on this desktop",
            },
          ],
        },
      ]),
    });
    expect(registry.byId.has("window.move")).toBe(false);
    expect(registry.byId.get("layout.arrange.two-up")).toMatchObject({
      available: false,
      reason: "needs two windows on this desktop",
    });
    expect(registry.commands).toHaveLength(1);
  });

  it("Should report an unhydrated catalog as empty rather than guessing", () => {
    const registry = buildPaletteRegistry({ ...base, catalog: null, stale: true });
    expect(registry.commands).toEqual(EMPTY_PALETTE_REGISTRY.commands);
    expect(registry.stale).toBe(true);
    expect(registry.daemonReachable).toBe(true);
  });

  it("Should keep the Go menu entry and expose one set of Browser commands per surface", () => {
    const commands = catalog([
      { id: "app.open.browser", action: { kind: "navigate", app: "browser" } },
      { id: "browser.open", action: { kind: "navigate", app: "browser" } },
      {
        id: "browser.new_tab",
        action: { kind: "navigate", app: "browser", args: { pathname: "/browser" } },
      },
      {
        id: "browser.journal",
        action: { kind: "navigate", app: "browser", args: { pathname: "/browser/journal" } },
      },
      {
        id: "browser.clear_profile",
        action: { kind: "navigate", app: "settings", args: { pathname: "/settings/browser" } },
      },
      { id: "browser.annotate", action: { kind: "client_op", op: "browser.annotate" } },
      {
        id: "browser.toggle_devtools",
        action: { kind: "client_op", op: "browser.toggle_devtools" },
      },
    ]);
    const idle = buildPaletteRegistry({ ...base, catalog: commands });
    expect(idle.byId.get("app.open.browser")?.available).toBe(true);
    expect(idle.commands.map(command => command.id)).toEqual([
      "browser.open",
      "browser.new_tab",
      "browser.journal",
      "browser.clear_profile",
    ]);
    const web = buildPaletteRegistry({ ...base, catalog: commands, browserTab: true });
    expect(web.byId.has("browser.annotate")).toBe(true);
    expect(web.byId.has("browser.toggle_devtools")).toBe(false);
    const desktop = buildPaletteRegistry({
      ...base,
      catalog: commands,
      browserTab: true,
      desktopBrowserTab: true,
    });
    expect(desktop.byId.has("browser.toggle_devtools")).toBe(true);
  });

  it("Should expose the Profiles view and the stable profile.* actions (UT-096)", () => {
    // Membership is the daemon's; this asserts the projection keeps the ids and
    // routes them by kind — switch is a client op, every mutation navigates to
    // the canonical lifecycle flow rather than executing here.
    const registry = buildPaletteRegistry({
      ...base,
      catalog: catalog([
        {
          id: "palette.view.profiles",
          title: "Profiles",
          section: "Views",
          action: { kind: "view", view: "profiles" },
        },
        {
          id: "profile.use",
          title: "Use profile",
          section: "Profiles",
          action: { kind: "client_op", op: "profile.use" },
        },
        {
          id: "profile.archive",
          title: "Archive profile",
          section: "Profiles",
          action: {
            kind: "navigate",
            app: "settings",
            args: { pathname: "/settings/profiles", flow: "archive" },
          },
        },
      ]),
    });
    expect(registry.byId.get("palette.view.profiles")).toMatchObject({
      available: true,
      action: { kind: "view", view: "profiles" },
    });
    expect(registry.byId.get("profile.use")).toMatchObject({
      available: true,
      action: { kind: "client_op", op: "profile.use" },
    });
    expect(registry.byId.get("profile.archive")?.action).toMatchObject({
      kind: "navigate",
      app: "settings",
      args: { pathname: "/settings/profiles", flow: "archive" },
    });
  });

  it("Should keep an unavailable profile row with its verbatim reason (UT-096)", () => {
    const registry = buildPaletteRegistry({
      ...base,
      catalog: catalog([
        {
          id: "profile.use",
          title: "Use profile",
          section: "Profiles",
          action: { kind: "client_op", op: "profile.use" },
          when: [
            {
              key: "profile.available",
              operator: "equals",
              value: true,
              reason: "needs setup",
            },
          ],
        },
      ]),
    });
    expect(registry.byId.get("profile.use")).toMatchObject({
      available: false,
      reason: "needs setup",
    });
  });
});
