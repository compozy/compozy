import { type Locale, getLocale } from "@compozy/i18n";
import { shortcutKeyCode } from "@compozy/i18n/keyboard-layout";
import * as m from "@compozy/i18n/messages/shell_commands";
/**
 * Chord grammar: parsing, labelling, matching and conflict detection.
 *
 * This module knows how chords are written and compared, and nothing about
 * which commands exist — that inventory is the daemon's, projected through the
 * registry. Callers pass the action list in, which is what let the TS mirror of
 * the keymap be deleted (ADR-006).
 */
type ShortcutModifier = "meta" | "control" | "alt" | "shift";

/** A bindable command as the chord layer needs to see it. */
export interface ShortcutActionDefinition {
  id: string;
  label: string;
  section: string;
  /** `core` or `ext.<name>` — what the cheatsheet groups by. */
  source: string;
  /** Operator-typed keyword, rendered as "Title (alias)" (US-023.AC-1). */
  alias: string | null;
}
export type PrimaryShortcutModifier = "meta" | "control";
export type ShortcutBinding = readonly string[];
export type ShortcutMap = Readonly<Record<string, ShortcutBinding>>;

export interface ParsedShortcutChord {
  /** Saved overrides use the physical code recorded by the shortcut editor. */
  physical?: boolean;
  modifiers: ReadonlySet<ShortcutModifier>;
  code: string;
  canonical: string;
}

export interface ResolvedWindowManagerAction extends ShortcutActionDefinition {
  chords: readonly ParsedShortcutChord[];
  shortcutLabels: readonly string[];
}

export interface ShortcutCheatsheetRow {
  id: string;
  actionIds: readonly string[];
  label: string;
  section: string;
  source: string;
  alias: string | null;
  bindings: ShortcutBinding;
  overridden: boolean;
}

export type ShortcutConflictKind = "blocked" | "shadowed";

export interface ShortcutConflict {
  chord: string;
  kind: ShortcutConflictKind;
  actionIds: readonly string[];
  winner?: { label: string; surface: string };
}

export interface ShortcutRangeFamily {
  readonly action: "desktop.switch" | "window.tab.jump";
  readonly max: 8 | 9;
}

/** Indexed families the keymap expands. Settings reset/override indicators must use this list. */
export const SHORTCUT_RANGE_FAMILIES: readonly ShortcutRangeFamily[] = [
  { action: "desktop.switch", max: 9 },
  { action: "window.tab.jump", max: 8 },
];

function indexedShortcutFamily(commandId: string): ShortcutRangeFamily | null {
  for (const family of SHORTCUT_RANGE_FAMILIES) {
    const prefix = `${family.action}.`;
    if (!commandId.startsWith(prefix)) continue;
    const slotText = commandId.slice(prefix.length);
    if (!/^\d+$/.test(slotText)) continue;
    const slot = Number(slotText);
    if (Number.isInteger(slot) && slot >= 1 && slot <= family.max) return family;
  }
  return null;
}

export function coveringShortcutFamily(
  commandId: string,
  overrides: ShortcutMap
): ShortcutRangeFamily["action"] | null {
  return (
    SHORTCUT_RANGE_FAMILIES.find(
      family => commandId.startsWith(`${family.action}.`) && overrides[family.action] !== undefined
    )?.action ?? null
  );
}

const MODIFIER_ORDER = ["meta", "control", "alt", "shift"] as const;
const MODIFIER_KEYS = new Set(["Meta", "Control", "Alt", "Shift"]);
const KEY_CODE_PATTERN =
  /^(?:Key[A-Z]|Digit[0-9]|Arrow(?:Left|Right|Up|Down)|Bracket(?:Left|Right)|Comma|Period|Slash|Semicolon|Quote|Backquote|Minus|Equal|Backslash|Enter|Space|Tab|Escape|Backspace|Delete|Home|End|PageUp|PageDown|F(?:[1-9]|1[0-2]))$/;
export const SURFACE_LOCAL_CHORDS = new Map([
  [
    "meta+KeyB",
    {
      label: (locale: Locale) => m.shell_commands_bold({}, { locale }),
      surface: "composer",
    },
  ],
]);

/** Punctuation codes print as the character they type, in labels and in `aria-keyshortcuts`. */
const PUNCTUATION_KEYS: Readonly<Record<string, string>> = {
  BracketLeft: "[",
  BracketRight: "]",
  Comma: ",",
  Period: ".",
  Slash: "/",
  Semicolon: ";",
  Quote: "'",
  Backquote: "`",
  Minus: "-",
  Equal: "=",
  Backslash: "\\",
};

/** Every non-letter, non-digit code has a glyph, so no raw `KeyboardEvent.code` name reaches a label. */
const CODE_GLYPHS: Readonly<Record<string, string>> = {
  ...PUNCTUATION_KEYS,
  ArrowLeft: "←",
  ArrowRight: "→",
  ArrowUp: "↑",
  ArrowDown: "↓",
  Space: "␣",
  Enter: "⏎",
  Escape: "⎋",
  Backspace: "⌫",
  Delete: "⌦",
  Tab: "⇥",
  Home: "↖",
  End: "↘",
  PageUp: "⇞",
  PageDown: "⇟",
};

export const LAYOUT_SHORTCUT_PREFIX = "layout:";

export function shortcutCode(value: string): string {
  return value.startsWith(LAYOUT_SHORTCUT_PREFIX)
    ? value.slice(LAYOUT_SHORTCUT_PREFIX.length)
    : value;
}

export function parseShortcutChord(value: string, physical = false): ParsedShortcutChord | null {
  const tokens = value.split("+").map(token => token.trim());
  if (tokens.length < 2 || tokens.some(token => token === "")) return null;
  const code = tokens.at(-1) ?? "";
  if (!KEY_CODE_PATTERN.test(code)) return null;
  const rawModifiers = tokens.slice(0, -1).map(token => token.toLowerCase());
  if (
    new Set(rawModifiers).size !== rawModifiers.length ||
    rawModifiers.some(modifier => !MODIFIER_ORDER.includes(modifier as ShortcutModifier))
  ) {
    return null;
  }
  const modifiers = new Set(rawModifiers as ShortcutModifier[]);
  if (modifiers.size === 0) return null;
  const ordered = MODIFIER_ORDER.filter(modifier => modifiers.has(modifier));
  return {
    modifiers,
    code,
    canonical: [...ordered, code].join("+"),
    ...(physical ? { physical } : {}),
  };
}

/** Only a recorded override owns the key position. The default still follows the layout. */
export function physicalShortcutCodes(binding: ShortcutBinding): ReadonlySet<string> {
  return new Set(binding.flatMap(raw => parseShortcutChord(raw)?.canonical ?? []));
}

export function shortcutKeyGlyphs(
  chord: ParsedShortcutChord | string,
  primaryModifier: PrimaryShortcutModifier = "meta"
): readonly string[] {
  const range = typeof chord === "string" ? parseShortcutRange(chord) : null;
  const parsed =
    typeof chord === "string"
      ? parseShortcutChord(range ? `${range.prefix}${range.start}` : chord)
      : chord;
  if (parsed === null) return [];
  const modifierLabels: Record<ShortcutModifier, string> = {
    meta: "⌘",
    control: "⌃",
    alt: "⌥",
    shift: "⇧",
  };
  const portablePrimary = parsed.modifiers.has("meta") && !parsed.modifiers.has("control");
  const labels: string[] = [];
  for (const modifier of MODIFIER_ORDER) {
    if (!parsed.modifiers.has(modifier)) continue;
    labels.push(
      modifier === "meta" && portablePrimary && primaryModifier === "control"
        ? modifierLabels.control
        : modifierLabels[modifier]
    );
  }
  const code = range
    ? `${range.start}–${range.end}`
    : (CODE_GLYPHS[parsed.code] ?? parsed.code.replace(/^Key/, "").replace(/^Digit/, ""));
  return [...labels, code];
}

export function shortcutLabel(
  chord: ParsedShortcutChord | string,
  primaryModifier: PrimaryShortcutModifier = "meta"
): string {
  return shortcutKeyGlyphs(chord, primaryModifier).join("");
}

const ARIA_MODIFIER_NAMES: Record<ShortcutModifier, string> = {
  meta: "Meta",
  control: "Control",
  alt: "Alt",
  shift: "Shift",
};

/**
 * The chord in `aria-keyshortcuts` syntax (e.g. `Meta+K`), with the same
 * portable-primary mapping the glyph label uses. Empty when the chord is invalid.
 */
export function shortcutAriaKeys(
  chord: string,
  primaryModifier: PrimaryShortcutModifier = "meta"
): string {
  const parsed = parseShortcutChord(chord);
  if (parsed === null) return "";
  const portablePrimary = parsed.modifiers.has("meta") && !parsed.modifiers.has("control");
  const modifiers: string[] = [];
  for (const modifier of MODIFIER_ORDER) {
    if (!parsed.modifiers.has(modifier)) continue;
    modifiers.push(
      modifier === "meta" && portablePrimary && primaryModifier === "control"
        ? ARIA_MODIFIER_NAMES.control
        : ARIA_MODIFIER_NAMES[modifier]
    );
  }
  const key =
    PUNCTUATION_KEYS[parsed.code] ?? parsed.code.replace(/^Key/, "").replace(/^Digit/, "");
  return [...modifiers, key].join("+");
}

/**
 * Whether an override may name this id. The known-id set is supplied by the
 * caller from the registry — the id space is open (core plus `ext.*`), so no
 * closed list in TypeScript can answer this any more.
 */
export function isShortcutOverrideActionId(value: string, knownIds: ReadonlySet<string>): boolean {
  return knownIds.has(value) || SHORTCUT_RANGE_FAMILIES.some(family => family.action === value);
}

/**
 * Chord-grammar problems only. Id membership is deliberately not checked here:
 * the bindable id space is open (core plus `ext.*`), so only a caller holding
 * the registry can judge it — see `isShortcutOverrideActionId`.
 */
export function shortcutBindingProblem(
  actionId: string,
  binding: ShortcutBinding,
  locale: Locale = getLocale(),
  stored = false
): string | null {
  if (binding.length === 0 || (binding.length === 1 && binding[0]?.trim() === "")) return null;
  const family = SHORTCUT_RANGE_FAMILIES.find(candidate => candidate.action === actionId);
  for (const member of binding) {
    if (member.trim() === "")
      return m.shell_commands_empty_array_members_are_not_shortcuts_use_an({}, { locale });
    const range = parseShortcutRange(member);
    if (family) {
      if (range === null || range.start < 1 || range.end > family.max || range.start > range.end) {
        return m.shell_commands_requires_matching_digit_ranges_from_1_through(
          {
            actionId,
            max: family.max,
          },
          { locale }
        );
      }
      continue;
    }
    if (range !== null)
      return m.shell_commands_range_bindings_are_valid_only_for_indexed_shortcut({}, { locale });
    if (parseShortcutChord(stored ? shortcutCode(member) : member) === null) {
      return m.shell_commands_shortcut_must_contain_modifiers_plus_one_keyboard_event(
        {},
        { locale }
      );
    }
  }
  if (family) {
    const ranges = binding.map(member => parseShortcutRange(member));
    const first = ranges[0];
    if (first && ranges.some(range => range?.start !== first.start || range.end !== first.end)) {
      return m.shell_commands_range_alternates_must_cover_the_same_members({}, { locale });
    }
  }
  return null;
}

export function parseShortcutRange(
  value: string
): { prefix: string; start: number; end: number } | null {
  const match = value.trim().match(/^(.*Digit)([1-9])\.\.([1-9])$/);
  if (!match) return null;
  const [, prefix = "", startRaw = "", endRaw = ""] = match;
  const probe = parseShortcutChord(`${prefix}${startRaw}`);
  if (probe === null) return null;
  return { prefix: probe.canonical.slice(0, -1), start: Number(startRaw), end: Number(endRaw) };
}

export function parseEffectiveChords(bindings: ShortcutBinding): ParsedShortcutChord[] {
  return bindings.flatMap(raw => {
    const parsed = parseShortcutChord(raw);
    return parsed ? [parsed] : [];
  });
}

/** Binds each supplied action to its effective chords. The action list is the caller's. */
export function resolveWindowManagerActions(
  effective: ShortcutMap,
  actions: readonly ShortcutActionDefinition[],
  primaryModifier: PrimaryShortcutModifier = "meta"
): readonly ResolvedWindowManagerAction[] {
  return actions.map(action => {
    const chords = parseEffectiveChords(effective[action.id] ?? []);
    return {
      ...action,
      chords,
      shortcutLabels: chords.map(chord => shortcutLabel(chord, primaryModifier)),
    };
  });
}

export function shortcutActionLabel(
  effective: ShortcutMap | undefined,
  actionId: string,
  platform: string
): string | null {
  const bindings = effective?.[actionId] ?? [];
  if (bindings.length === 0) return null;
  const primaryModifier = primaryShortcutModifier(platform);
  const labels = bindings.flatMap(binding => {
    const label = shortcutLabel(binding, primaryModifier);
    return label ? [label] : [];
  });
  return labels.length > 0 ? labels.join(" / ") : null;
}

/** Collapses indexed families while keeping each effective chord visible once. */
export function deriveShortcutCheatsheet(
  effective: ShortcutMap,
  overrides: ShortcutMap,
  actionDefinitions: readonly ShortcutActionDefinition[],
  locale: Locale = getLocale()
): readonly ShortcutCheatsheetRow[] {
  const actions = resolveWindowManagerActions(effective, actionDefinitions);
  const indexedFamilies = new Set<string>(
    actions.flatMap(action => {
      const family = indexedShortcutFamily(action.id);
      return family === null ? [] : [family.action];
    })
  );
  const rows: ShortcutCheatsheetRow[] = [];
  for (const action of actions) {
    const family = indexedShortcutFamily(action.id);
    if (family === null && indexedFamilies.has(action.id)) {
      continue;
    }
    if (family) {
      if (!action.id.endsWith(".1")) continue;
      const actionIds = Array.from(
        { length: family.max },
        (_, index) => `${family.action}.${index + 1}`
      );
      rows.push({
        id: family.action,
        actionIds,
        label:
          family.action === "window.tab.jump"
            ? m.shell_commands_jump_to_tab({}, { locale })
            : m.shell_commands_switch_to_desktop({}, { locale }),
        section: action.section,
        source: action.source,
        alias: null,
        bindings: compactIndexedBindings(actionIds, effective),
        overridden:
          overrides[family.action] !== undefined ||
          actionIds.some(id => overrides[id] !== undefined),
      });
      continue;
    }
    rows.push({
      id: action.id,
      actionIds: [action.id],
      label: action.label,
      section: action.section,
      source: action.source,
      alias: action.alias,
      bindings: action.chords.map(chord => chord.canonical),
      overridden: overrides[action.id] !== undefined,
    });
  }
  return rows;
}

function compactIndexedBindings(
  actionIds: readonly string[],
  effective: ShortcutMap
): ShortcutBinding {
  const maxAlternates = Math.max(0, ...actionIds.map(id => effective[id]?.length ?? 0));
  const compact: string[] = [];
  const seen = new Set<string>();
  const append = (binding: string) => {
    if (seen.has(binding)) return;
    seen.add(binding);
    compact.push(binding);
  };
  for (let alternate = 0; alternate < maxAlternates; alternate += 1) {
    const bindings = actionIds.map(id => effective[id]?.[alternate]);
    const parsed = bindings.map(binding => (binding ? parseShortcutChord(binding) : null));
    const first = parsed[0];
    const uniformRange =
      first !== null &&
      parsed.every((chord, index) => {
        if (chord === null || chord.code !== `Digit${index + 1}`) return false;
        return [...chord.modifiers].sort().join("+") === [...first.modifiers].sort().join("+");
      });
    if (uniformRange) {
      append(`${first.canonical.slice(0, -1)}1..${actionIds.length}`);
      continue;
    }
    for (const binding of bindings) {
      if (binding) append(binding);
    }
  }
  return compact;
}

export function chordFromKeyboardEvent(event: KeyboardEvent): string | null {
  if (MODIFIER_KEYS.has(event.key)) return null;
  // The saved format predates layout-aware defaults. Keep its physical key across upgrades.
  const code = event.code;
  if (!KEY_CODE_PATTERN.test(code) || !shortcutKeyCode(code, event.key, event.altKey)) return null;
  const held: ShortcutModifier[] = [];
  if (event.metaKey) held.push("meta");
  if (event.ctrlKey) held.push("control");
  if (event.altKey) held.push("alt");
  if (event.shiftKey) held.push("shift");
  if (held.length === 0) return null;
  const ordered = MODIFIER_ORDER.filter(modifier => held.includes(modifier));
  return [...ordered, code].join("+");
}

/** `meta` is Command on Apple and the portable primary modifier elsewhere. */
export function primaryShortcutModifier(platform: string): PrimaryShortcutModifier {
  if (platform.trim() === "") return "meta";
  return /^(?:Mac|iPhone|iPad|iPod)/i.test(platform) ? "meta" : "control";
}

export function shortcutMatches(
  event: KeyboardEvent,
  chord: ParsedShortcutChord,
  primaryModifier: PrimaryShortcutModifier = "meta"
): boolean {
  const portablePrimary = chord.modifiers.has("meta") && !chord.modifiers.has("control");
  const expectsMeta = portablePrimary ? primaryModifier === "meta" : chord.modifiers.has("meta");
  const expectsControl = portablePrimary
    ? primaryModifier === "control"
    : chord.modifiers.has("control");
  return (
    (chord.physical ? event.code : shortcutKeyCode(event.code, event.key, event.altKey)) ===
      chord.code &&
    event.metaKey === expectsMeta &&
    event.ctrlKey === expectsControl &&
    event.altKey === chord.modifiers.has("alt") &&
    event.shiftKey === chord.modifiers.has("shift")
  );
}
