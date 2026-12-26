// Suite: window-manager shortcut grammar
// Invariant: the chord layer normalizes arrays/ranges exactly once, binds only
// the actions its caller supplies against daemon-fed chords, and reports every
// expanded collision before Settings can save it.
// Owning layer: OS chord grammar. The command inventory itself is the daemon's
// and reaches this layer as a parameter (cmd-palette registry suites own it).
// Boundary OUT: recorder state, React rendering, and transport parsing.
import { describe, expect, it } from "vitest";

import {
  chordFromKeyboardEvent,
  coveringShortcutFamily,
  deriveShortcutCheatsheet,
  parseShortcutChord,
  primaryShortcutModifier,
  resolveWindowManagerActions,
  shortcutBindingProblem,
  shortcutKeyGlyphs,
  shortcutMatches,
  shortcutAriaKeys,
  shortcutLabel,
  SHORTCUT_RANGE_FAMILIES,
  type ShortcutActionDefinition,
  type ShortcutMap,
} from "../window-manager-shortcuts";
import {
  effectiveShortcutMap,
  expandShortcutOverrides,
  findShortcutConflicts,
} from "../window-manager-shortcut-overrides";
import { effectiveWindowManagerConfig } from "../window-manager-config";
import type { WindowManagerConfig } from "../window-manager-types";

function coreAction(
  action: Omit<ShortcutActionDefinition, "source" | "alias">
): ShortcutActionDefinition {
  return { source: "core", alias: null, ...action };
}

/** The catalog the daemon would project; this layer only ever receives it. */
const ACTIONS: readonly ShortcutActionDefinition[] = [
  coreAction({ id: "window.close", label: "Close window", section: "Window" }),
  coreAction({ id: "window.tile.left", label: "Move window to the left edge", section: "Layout" }),
  coreAction({ id: "window.focus.up", label: "Focus up", section: "Window" }),
  coreAction({ id: "window.focus.down", label: "Focus down", section: "Window" }),
  coreAction({ id: "sidebar.toggle", label: "Toggle sidebar", section: "Shell" }),
  ...Array.from({ length: 9 }, (_, index) =>
    coreAction({
      id: `desktop.switch.${index + 1}`,
      label: `Switch to desktop ${index + 1}`,
      section: "Desktops",
    })
  ),
  ...Array.from({ length: 8 }, (_, index) =>
    coreAction({
      id: `window.tab.jump.${index + 1}`,
      label: `Go to tab ${index + 1}`,
      section: "Tabs",
    })
  ),
  coreAction({ id: "layout.arrange.grid", label: "Arrange in grid", section: "Layout" }),
  {
    id: "ext.notes.capture",
    label: "Capture note",
    section: "Notes",
    source: "ext.notes",
    alias: "cap",
  },
];

const DEFAULTS: ShortcutMap = {
  "window.close": ["meta+KeyW"],
  "window.tile.left": ["control+alt+ArrowLeft"],
  "window.focus.up": ["control+ArrowUp"],
  "window.focus.down": ["control+ArrowDown"],
  "sidebar.toggle": ["meta+KeyB"],
  "desktop.switch.1": ["control+Digit1"],
  "desktop.switch.2": ["control+Digit2"],
  "window.tab.jump.1": ["meta+Digit1"],
  "window.tab.jump.2": ["meta+Digit2"],
  "layout.arrange.grid": [],
};

function press(init: KeyboardEventInit & { code: string }): KeyboardEvent {
  return new KeyboardEvent("keydown", { key: init.code, ...init });
}

describe("chord grammar [UT-062]", () => {
  it("Should canonicalize keyboard input and share one glyph helper", () => {
    const chord = press({
      code: "KeyB",
      altKey: true,
      ctrlKey: true,
      metaKey: true,
      shiftKey: true,
    });
    expect(chordFromKeyboardEvent(chord)).toBe("meta+control+alt+shift+KeyB");
    expect(shortcutKeyGlyphs("meta+control+alt+shift+KeyB")).toEqual(["⌘", "⌃", "⌥", "⇧", "B"]);
    expect(shortcutLabel("control+alt+ArrowLeft")).toBe("⌃⌥←");
  });

  it("Should label every named key code with the key it types, never its code name", () => {
    const cases: Array<[string, string]> = [
      ["meta+Slash", "⌘/"],
      ["shift+Backslash", "⇧\\"],
      ["meta+Comma", "⌘,"],
      ["meta+Period", "⌘."],
      ["meta+BracketLeft", "⌘["],
      ["meta+BracketRight", "⌘]"],
      ["meta+Quote", "⌘'"],
      ["meta+Semicolon", "⌘;"],
      ["meta+Minus", "⌘-"],
      ["meta+Equal", "⌘="],
      ["meta+Backquote", "⌘`"],
      ["meta+Home", "⌘↖"],
      ["meta+End", "⌘↘"],
      ["meta+PageUp", "⌘⇞"],
      ["meta+PageDown", "⌘⇟"],
    ];
    for (const [chord, label] of cases) expect(shortcutLabel(chord)).toBe(label);
    expect(shortcutAriaKeys("meta+Slash")).toBe("Meta+/");
  });

  it("Should reject bare, modifier-only, and unsupported keys", () => {
    expect(chordFromKeyboardEvent(press({ code: "KeyB" }))).toBe(null);
    expect(chordFromKeyboardEvent(press({ code: "ShiftLeft", key: "Shift", shiftKey: true }))).toBe(
      null
    );
    expect(chordFromKeyboardEvent(press({ code: "F13", ctrlKey: true }))).toBe(null);
  });

  it("Should validate arrays, empty disables, and indexed ranges", () => {
    expect(shortcutBindingProblem("window.focus.up", ["control+ArrowUp", "alt+KeyK"])).toBeNull();
    expect(shortcutBindingProblem("window.focus.up", [])).toBeNull();
    expect(shortcutBindingProblem("window.focus.up", [""])).toBeNull();
    expect(
      shortcutBindingProblem("desktop.switch", ["control+Digit1..9", "meta+Digit1..9"])
    ).toBeNull();
    expect(shortcutBindingProblem("window.tab.jump", ["control+Digit1..9"])).toContain(
      "1 through 8"
    );
    expect(shortcutBindingProblem("window.close", ["control+Digit1..8"])).toContain("indexed");
  });

  it("Should render portable primary chords and compact range glyphs", () => {
    expect(shortcutLabel("meta+shift+KeyP", "control")).toBe("⌃⇧P");
    expect(shortcutLabel("control+Digit1..9")).toBe("⌃1–9");
  });

  it("Should project chords into aria-keyshortcuts syntax with the portable primary", () => {
    expect(shortcutAriaKeys("meta+KeyK")).toBe("Meta+K");
    expect(shortcutAriaKeys("meta+KeyK", "control")).toBe("Control+K");
    expect(shortcutAriaKeys("meta+control+shift+BracketLeft", "control")).toBe(
      "Meta+Control+Shift+["
    );
    expect(shortcutAriaKeys("alt+Digit3")).toBe("Alt+3");
    expect(shortcutAriaKeys("KeyK")).toBe("");
  });

  it("Should expand range alternates and replace the whole touched family", () => {
    const effective = effectiveShortcutMap(DEFAULTS, {
      "desktop.switch": ["alt+Digit1..2", "meta+control+Digit1..2"],
    });
    expect(effective["desktop.switch.1"]).toEqual(["alt+Digit1", "meta+control+Digit1"]);
    expect(effective["desktop.switch.2"]).toEqual(["alt+Digit2", "meta+control+Digit2"]);
    expect(effective["desktop.switch.3"]).toBeUndefined();
  });
});

describe("effective conflicts", () => {
  it("Should report no collision for the daemon defaults", () => {
    expect(
      findShortcutConflicts({}, DEFAULTS).filter(conflict => conflict.kind === "blocked")
    ).toEqual([]);
  });

  it("Should block duplicates across overrides and defaults after expansion", () => {
    const duplicateOverrides = findShortcutConflicts(
      {
        "window.focus.up": ["meta+shift+KeyP"],
        "window.focus.down": ["meta+shift+KeyP"],
      },
      DEFAULTS
    );
    expect(duplicateOverrides.find(conflict => conflict.kind === "blocked")).toMatchObject({
      chord: "meta+shift+KeyP",
      kind: "blocked",
    });

    const defaultCollision = findShortcutConflicts(
      { "window.close": ["control+alt+ArrowLeft"] },
      DEFAULTS
    );
    expect(defaultCollision).toContainEqual({
      chord: "control+alt+ArrowLeft",
      kind: "blocked",
      actionIds: ["window.close", "window.tile.left"],
    });
  });

  it("Should name focused-surface shadowing without blocking the map", () => {
    expect(findShortcutConflicts({}, DEFAULTS)).toContainEqual({
      chord: "meta+KeyB",
      kind: "shadowed",
      actionIds: ["sidebar.toggle"],
      winner: { label: "Bold", surface: "composer" },
    });
  });
});

describe("override-wins resolution", () => {
  it("Should let an override keep a chord a default also names, and still report the claim", () => {
    const overrides = { "window.close": ["meta+KeyW", "control+ArrowUp"] };
    const effective = effectiveShortcutMap(DEFAULTS, overrides);

    expect(effective["window.close"]).toEqual(["meta+KeyW", "control+ArrowUp"]);
    expect(effective["window.focus.up"]).toEqual([]);
    expect(effective["window.focus.down"]).toEqual(["control+ArrowDown"]);
    expect(findShortcutConflicts(overrides, DEFAULTS)).toContainEqual({
      chord: "control+ArrowUp",
      kind: "blocked",
      actionIds: ["window.close", "window.focus.up"],
    });
  });

  it("Should resolve workspace overrides from the defaults so a displaced default comes back", () => {
    const globalOverrides = { "window.close": ["control+ArrowUp"] };
    const global = {
      shortcuts: globalOverrides,
      globalShortcuts: {},
      shortcutDefaults: DEFAULTS,
      effectiveShortcuts: {
        ...effectiveShortcutMap(DEFAULTS, globalOverrides),
        "ext.notes.capture": ["alt+shift+KeyN"],
      },
    } as unknown as WindowManagerConfig;

    const scoped = effectiveWindowManagerConfig(global, {
      shortcuts: { "window.close": ["alt+KeyW"] },
    }).effectiveShortcuts;

    expect(scoped["window.close"]).toEqual(["alt+KeyW"]);
    expect(scoped["window.focus.up"]).toEqual(["control+ArrowUp"]);
    expect(scoped["ext.notes.capture"]).toEqual(["alt+shift+KeyN"]);
    expect(effectiveWindowManagerConfig(global, {}).effectiveShortcuts).toBe(
      global.effectiveShortcuts
    );
  });

  it("Should let a retired binding claim nothing, like the daemon", () => {
    const global = {
      shortcuts: { "window.minimize": ["control+ArrowUp"] },
      globalShortcuts: {},
      shortcutDefaults: DEFAULTS,
      effectiveShortcuts: DEFAULTS,
    } as unknown as WindowManagerConfig;

    const scoped = effectiveWindowManagerConfig(global, { shortcuts: {} }).effectiveShortcuts;

    expect(scoped["window.focus.up"]).toEqual(["control+ArrowUp"]);
    expect(
      findShortcutConflicts(global.shortcuts, DEFAULTS).filter(
        conflict => conflict.chord === "control+ArrowUp"
      )
    ).toEqual([]);
  });

  it("Should let an explicit range member win its slot whatever order the config stored", () => {
    const memberFirst = {
      "desktop.switch.1": ["alt+Digit1"],
      "desktop.switch": ["meta+Digit1..2"],
    };
    const familyFirst = {
      "desktop.switch": ["meta+Digit1..2"],
      "desktop.switch.1": ["alt+Digit1"],
    };

    for (const overrides of [memberFirst, familyFirst]) {
      expect(expandShortcutOverrides(overrides)).toEqual({
        "desktop.switch.1": ["alt+Digit1"],
        "desktop.switch.2": ["meta+Digit2"],
      });
    }
  });
});

describe("daemon-fed registry", () => {
  it("Should bind no chord when the daemon keymap is empty [IT-015 parity]", () => {
    // The chord layer holds no defaults of its own: with an empty effective
    // keymap every action resolves unbound, whatever the catalog says.
    expect(
      resolveWindowManagerActions({}, ACTIONS).every(action => action.chords.length === 0)
    ).toBe(true);
  });

  it("Should name the indexed family that covers a member when that family is overridden", () => {
    const overrides: ShortcutMap = { "window.tab.jump": ["control+alt+Digit1..8"] };
    expect(coveringShortcutFamily("window.tab.jump.3", overrides)).toBe("window.tab.jump");
    expect(coveringShortcutFamily("desktop.switch.2", overrides)).toBeNull();
    expect(SHORTCUT_RANGE_FAMILIES.map(family => family.action)).toEqual([
      "desktop.switch",
      "window.tab.jump",
    ]);
  });

  it("Should surface arrays once and collapse numeric families in the cheatsheet [UT-075]", () => {
    const effective = effectiveShortcutMap(DEFAULTS, {
      "window.focus.up": ["control+ArrowUp", "alt+KeyK"],
      "window.tab.jump": ["control+alt+Digit1..2"],
    });
    const rows = deriveShortcutCheatsheet(
      effective,
      {
        "window.focus.up": ["control+ArrowUp", "alt+KeyK"],
        "window.tab.jump": ["control+alt+Digit1..2"],
      },
      ACTIONS
    );
    expect(rows.filter(row => row.id === "window.focus.up")).toEqual([
      expect.objectContaining({ bindings: ["control+ArrowUp", "alt+KeyK"], overridden: true }),
    ]);
    expect(rows.filter(row => row.id === "window.tab.jump")).toHaveLength(1);
    expect(rows.some(row => row.id.startsWith("window.tab.jump."))).toBe(false);
  });

  it("Should collapse an aggregate registry command with its indexed family into one row", () => {
    const catalog = [
      coreAction({
        id: "desktop.switch",
        label: "Switch desktop",
        section: "Desktops",
      }),
      ...ACTIONS,
    ];

    const rows = deriveShortcutCheatsheet(DEFAULTS, {}, catalog);

    expect(rows.filter(row => row.id === "desktop.switch")).toHaveLength(1);
    expect(new Set(rows.map(row => row.id)).size).toBe(rows.length);
  });

  it("Should preserve caller-supplied extension source and alias", () => {
    const effective = effectiveShortcutMap(DEFAULTS, {
      "ext.notes.capture": ["alt+shift+KeyN"],
    });
    const resolved = resolveWindowManagerActions(effective, ACTIONS);
    expect(resolved.find(action => action.id === "ext.notes.capture")).toEqual(
      expect.objectContaining({
        id: "ext.notes.capture",
        source: "ext.notes",
        alias: "cap",
        shortcutLabels: ["⌥⇧N"],
      })
    );
    expect(
      deriveShortcutCheatsheet(
        effective,
        { "ext.notes.capture": ["alt+shift+KeyN"] },
        ACTIONS
      ).find(row => row.id === "ext.notes.capture")
    ).toEqual(
      expect.objectContaining({
        source: "ext.notes",
        alias: "cap",
        bindings: ["alt+shift+KeyN"],
        overridden: true,
      })
    );
  });

  it("Should report a collision that includes an unhydrated action id", () => {
    expect(findShortcutConflicts({ "ext.unknown.open": ["meta+KeyW"] }, DEFAULTS)).toContainEqual({
      chord: "meta+KeyW",
      kind: "blocked",
      actionIds: ["window.close", "ext.unknown.open"],
    });
  });
});

describe("shortcutMatches", () => {
  it.each([
    ["KeyW", "z", "KeyZ"],
    ["KeyZ", "W", "KeyW"],
    ["BracketRight", "[", "BracketLeft"],
    ["Backslash", "]", "BracketRight"],
    ["BracketRight", "{", "BracketLeft"],
    ["Backslash", "}", "BracketRight"],
    ["KeyW", "ц", "KeyW"],
  ])(
    "Should keep a saved %s physical and dispatch default character %s as %s",
    (code, key, logical) => {
      const event = press({ code, key, metaKey: true });
      const binding = parseShortcutChord(`meta+${logical}`);
      if (!binding) throw new Error("The layout binding must parse.");
      const recorded = chordFromKeyboardEvent(event);
      expect(recorded).toBe(`meta+${code}`);
      if (!recorded) throw new Error("The recorder must return a chord.");
      const saved = parseShortcutChord(recorded, true);
      if (!saved) throw new Error("The saved binding must parse.");
      expect(shortcutMatches(event, saved)).toBe(true);
      expect(shortcutMatches(event, binding)).toBe(true);
      if (code !== logical) {
        const physical = parseShortcutChord(`meta+${code}`);
        if (!physical) throw new Error("The physical binding must parse.");
        expect(shortcutMatches(event, physical)).toBe(false);
        expect(shortcutMatches(press({ code: logical, key, metaKey: true }), saved)).toBe(false);
      }
    }
  );

  it("Should keep Option symbols and non-Latin shortcuts on their physical codes", () => {
    const option = parseShortcutChord("alt+KeyL");
    const undo = parseShortcutChord("meta+KeyZ");
    if (!option || !undo) throw new Error("Both shortcut definitions must parse.");
    expect(shortcutMatches(press({ code: "KeyL", key: "ł", altKey: true }), option)).toBe(true);
    expect(shortcutMatches(press({ code: "KeyZ", key: "я", metaKey: true }), undo)).toBe(true);
  });

  it.each(["@", "Dead"])("Should leave the non-bracket character %s alone", key => {
    const event = press({ code: "BracketLeft", key, metaKey: true });
    expect(chordFromKeyboardEvent(event)).toBeNull();
  });
  it("Should map portable primary chords while preserving explicit control", () => {
    const primary = parseShortcutChord("meta+KeyT");
    const physicalControl = parseShortcutChord("control+KeyT");
    if (!primary || !physicalControl) throw new Error("test chords must parse");
    const commandT = press({ code: "KeyT", metaKey: true });
    const controlT = press({ code: "KeyT", ctrlKey: true });
    expect(primaryShortcutModifier("MacIntel")).toBe("meta");
    expect(primaryShortcutModifier("Linux x86_64")).toBe("control");
    expect(shortcutMatches(commandT, primary, "meta")).toBe(true);
    expect(shortcutMatches(controlT, primary, "control")).toBe(true);
    expect(shortcutMatches(commandT, physicalControl, "meta")).toBe(false);
    expect(shortcutMatches(controlT, physicalControl, "meta")).toBe(true);
  });
});
