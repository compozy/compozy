import { type Locale, getLocale } from "@compozy/i18n";
import { paletteSectionLabel } from "./palette-section-label";
import * as m from "@compozy/i18n/messages/shell_commands";
import type { OsPaletteDomainRow } from "../hooks/use-os-palette-domain-search";
import type {
  OsPaletteSessionResult,
  OsPaletteTabResult,
  OsPaletteWorktreeResult,
} from "../hooks/use-os-palette-entities";
import type { PaletteRegistry, ResolvedPaletteCommand } from "./cmd-palette-types";
import { paletteSessionRowValue } from "./palette-session-row-value";
import { normalizeRankingText } from "./ranking/normalize";

/**
 * What the action panel offers for one selected row (`_uiux.md` S7, US-014).
 *
 * Actions are descriptors carrying an intent, never closures: the model stays a
 * pure function of the row and the registry, and the surface that renders it
 * decides how an intent runs. That is what lets view rows and grid tiles inherit
 * this panel unchanged (ADR-004) instead of growing a second action vocabulary.
 */

export function paletteMetaSection(locale: Locale = getLocale()) {
  return m.shell_commands_command({}, { locale });
}
export function palettePanelEmptyCopy(locale: Locale = getLocale()) {
  return m.shell_commands_no_actions_match({}, { locale });
}

export type PaletteRowActionIntent =
  | { readonly kind: "run-command"; readonly commandId: string }
  | { readonly kind: "pin"; readonly commandId: string; readonly pinned: boolean }
  | { readonly kind: "open-shortcut-settings"; readonly commandId: string }
  | { readonly kind: "land-session"; readonly session: OsPaletteSessionResult }
  | { readonly kind: "go-to-tab"; readonly windowId: string }
  | { readonly kind: "close-tab"; readonly windowId: string }
  | { readonly kind: "scope-worktree"; readonly entry: OsPaletteWorktreeResult }
  | { readonly kind: "remove-worktree"; readonly entry: OsPaletteWorktreeResult }
  | { readonly kind: "open-domain-row"; readonly row: OsPaletteDomainRow };

export interface PaletteRowAction {
  /** Stable within the row; also the panel's cmdk value. */
  readonly id: string;
  readonly title: string;
  /** Lucide token resolved through `cmdPaletteIconRegistry`. */
  readonly icon: string;
  readonly section: string;
  /** Marked ↩ in the panel and run by ⏎ with the panel closed (US-014.AC-2). */
  readonly primary: boolean;
  readonly destructive: boolean;
  /** Formatted chord labels from the daemon keymap; never a TS literal (BR-6). */
  readonly chords: readonly string[];
  /** The same chords unformatted, for the capture-phase matcher (US-014.EC-3). */
  readonly bindings: readonly string[];
  readonly intent: PaletteRowActionIntent;
}

export interface PaletteRowActionSection {
  readonly title: string;
  readonly actions: readonly PaletteRowAction[];
}

export interface PaletteRowActionModel {
  /** The row's cmdk value — the panel closes when it leaves the list (US-014.EC-1). */
  readonly key: string;
  readonly title: string;
  readonly available: boolean;
  /** Verbatim runtime reason; empty when available (BR-8). */
  readonly reason: string;
  readonly sections: readonly PaletteRowActionSection[];
}

export type PaletteRowSubject =
  | { readonly kind: "command"; readonly command: ResolvedPaletteCommand }
  | { readonly kind: "session"; readonly session: OsPaletteSessionResult }
  | { readonly kind: "tab"; readonly tab: OsPaletteTabResult }
  | { readonly kind: "worktree"; readonly entry: OsPaletteWorktreeResult }
  | { readonly kind: "domain"; readonly row: OsPaletteDomainRow };

export interface PaletteRowActionInput {
  readonly subject: PaletteRowSubject;
  readonly registry: PaletteRegistry;
  /** Pinned command ids from the rank-signal snapshot; drives Pin vs Unpin. */
  readonly pins: readonly string[];
}

/**
 * The settings destination that owns binding and alias editing. Resolving it
 * through the registry rather than a hardcoded route keeps the deep-link honest:
 * when the daemon cannot serve it, the action is simply absent instead of
 * pointing at a page this client may not be able to open.
 */
const SHORTCUT_SETTINGS_COMMAND_ID = "settings.shortcuts";

/** Display labels and raw chords always come from the same registry entry. */
function keysFor(
  registry: PaletteRegistry,
  commandId: string
): { chords: readonly string[]; bindings: readonly string[] } {
  const command = registry.byId.get(commandId);
  return { chords: command?.chords ?? [], bindings: command?.bindings ?? [] };
}

function metaActions(
  command: ResolvedPaletteCommand,
  registry: PaletteRegistry,
  pins: readonly string[],
  locale: Locale = getLocale()
): readonly PaletteRowAction[] {
  const pinned = pins.includes(command.id);
  const actions: PaletteRowAction[] = [
    {
      id: "meta.pin",
      title: pinned ? m.shell_commands_unpin({}, { locale }) : m.shell_commands_pin({}, { locale }),
      icon: pinned ? "pin-off" : "pin",
      section: paletteMetaSection(locale),
      primary: false,
      destructive: false,
      chords: [],
      bindings: [],
      intent: { kind: "pin", commandId: command.id, pinned: !pinned },
    },
  ];
  // Alias and shortcut mutations live on the settings surface. These actions
  // deep-link there rather than mutating the keymap from the palette row.
  if (registry.byId.has(SHORTCUT_SETTINGS_COMMAND_ID)) {
    actions.push(
      {
        id: "meta.alias",
        title: m.shell_commands_set_alias({}, { locale }),
        icon: "text-cursor-input",
        section: paletteMetaSection(locale),
        primary: false,
        destructive: false,
        chords: [],
        bindings: [],
        intent: { kind: "open-shortcut-settings", commandId: command.id },
      },
      {
        id: "meta.shortcut",
        title: m.shell_commands_set_shortcut({}, { locale }),
        icon: "keyboard",
        section: paletteMetaSection(locale),
        primary: false,
        destructive: false,
        chords: [],
        bindings: [],
        intent: { kind: "open-shortcut-settings", commandId: command.id },
      }
    );
  }
  return actions;
}

function commandModel(
  command: ResolvedPaletteCommand,
  registry: PaletteRegistry,
  pins: readonly string[],
  locale: Locale = getLocale()
): PaletteRowActionModel {
  const sections: PaletteRowActionSection[] = [];
  // An unavailable command lists meta-actions and its reason only — nothing that
  // would fire against a target the runtime already refused (US-014.EC-2).
  if (command.available) {
    const group = command.section.trim() || m.shell_commands_command({}, { locale });
    const section = command.source === "core" ? paletteSectionLabel(group) : group;
    sections.push({
      title: section,
      actions: [
        {
          id: "primary.run",
          title: command.title,
          icon: command.icon,
          section,
          primary: true,
          destructive: command.destructive,
          chords: command.chords,
          bindings: command.bindings,
          intent: { kind: "run-command", commandId: command.id },
        },
      ],
    });
  }
  sections.push({
    title: paletteMetaSection(locale),
    actions: metaActions(command, registry, pins, locale),
  });
  return {
    key: command.id,
    title: command.title,
    available: command.available,
    reason: command.available ? "" : command.reason,
    sections,
  };
}

function sessionModel(
  session: OsPaletteSessionResult,
  locale: Locale = getLocale()
): PaletteRowActionModel {
  return {
    key: paletteSessionRowValue(session),
    title: session.title,
    available: !session.busy,
    reason: session.busy ? m.shell_commands_loading_sessions_2({}, { locale }) : "",
    sections: [
      {
        title: m.shell_commands_session({}, { locale }),
        actions: [
          {
            id: "session.land",
            title: m.shell_commands_land_session({}, { locale }),
            icon: "square-terminal",
            section: m.shell_commands_session({}, { locale }),
            primary: true,
            destructive: false,
            chords: [],
            bindings: [],
            intent: { kind: "land-session", session },
          },
        ],
      },
    ],
  };
}

function tabModel(
  tab: OsPaletteTabResult,
  registry: PaletteRegistry,
  locale: Locale = getLocale()
): PaletteRowActionModel {
  const closeKeys = keysFor(registry, "window.close");
  return {
    key: `tab:${tab.windowId}`,
    title: tab.label,
    available: true,
    reason: "",
    sections: [
      {
        title: m.shell_commands_tab({}, { locale }),
        actions: [
          {
            id: "tab.go",
            title: m.shell_commands_go_to_tab({}, { locale }),
            icon: "arrow-right",
            section: m.shell_commands_tab({}, { locale }),
            primary: true,
            destructive: false,
            chords: [],
            bindings: [],
            intent: { kind: "go-to-tab", windowId: tab.windowId },
          },
          {
            id: "tab.close",
            title: m.shell_commands_close_tab({}, { locale }),
            icon: "x-square",
            section: m.shell_commands_tab({}, { locale }),
            primary: false,
            destructive: false,
            // Closing a tab is reopenable, so it borrows the window-close chord
            // rather than the destructive treatment reserved for real loss.
            chords: closeKeys.chords,
            bindings: closeKeys.bindings,
            intent: { kind: "close-tab", windowId: tab.windowId },
          },
        ],
      },
    ],
  };
}

function worktreeModel(
  entry: OsPaletteWorktreeResult,
  locale: Locale = getLocale()
): PaletteRowActionModel {
  const actions: PaletteRowAction[] = [
    {
      id: "worktree.scope",
      title: m.shell_commands_scope_to_worktree({}, { locale }),
      icon: "folder",
      section: m.shell_commands_worktree({}, { locale }),
      primary: true,
      destructive: false,
      chords: [],
      bindings: [],
      intent: { kind: "scope-worktree", entry },
    },
  ];
  // Adopted records and discovered checkouts are both removable; a discovered
  // row is removed by its Git path through the batch confirmation.
  if (entry.worktree !== null || entry.discovered) {
    actions.push({
      id: "worktree.remove",
      title: m.shell_commands_remove_worktree({}, { locale }),
      icon: "trash-2",
      section: m.shell_commands_worktree({}, { locale }),
      primary: false,
      destructive: true,
      chords: [],
      bindings: [],
      intent: { kind: "remove-worktree", entry },
    });
  }
  return {
    key: `worktree:${entry.key}`,
    title: entry.name,
    available: true,
    reason: "",
    sections: [{ title: m.shell_commands_worktree({}, { locale }), actions }],
  };
}

function domainModel(row: OsPaletteDomainRow, locale: Locale = getLocale()): PaletteRowActionModel {
  return {
    key: row.key,
    title: row.label,
    available: true,
    reason: "",
    sections: [
      {
        title: m.shell_commands_open({}, { locale }),
        actions: [
          {
            id: "domain.open",
            title: row.worktreeSelection
              ? m.shell_commands_scope_to({ label: row.label }, { locale })
              : m.shell_commands_open_2({ label: row.label }, { locale }),
            icon: "arrow-right",
            section: m.shell_commands_open({}, { locale }),
            primary: true,
            destructive: false,
            chords: [],
            bindings: [],
            intent: { kind: "open-domain-row", row },
          },
        ],
      },
    ],
  };
}

/**
 * Builds the panel model for one row.
 *
 * Meta-actions (Pin/Unpin, Set alias…, Set shortcut…) belong to command rows,
 * which are the only rows carrying a registry id to pin, alias or bind
 * (US-014.AC-3, ADR-001). Entity rows carry their domain actions instead —
 * rendering the meta trio there would be three controls that cannot work.
 */
export function paletteRowActions(
  { subject, registry, pins }: PaletteRowActionInput,
  locale: Locale = getLocale()
): PaletteRowActionModel {
  switch (subject.kind) {
    case "command":
      return commandModel(subject.command, registry, pins, locale);
    case "session":
      return sessionModel(subject.session, locale);
    case "tab":
      return tabModel(subject.tab, registry, locale);
    case "worktree":
      return worktreeModel(subject.entry, locale);
    case "domain":
      return domainModel(subject.row, locale);
  }
}

function matches(action: PaletteRowAction, needle: string): boolean {
  return (
    normalizeRankingText(action.title).text.includes(needle) ||
    normalizeRankingText(action.section).text.includes(needle)
  );
}

/**
 * Narrows the panel as the operator types. A section whose rows all drop out
 * collapses with them, and a query matching nothing leaves the panel open and
 * empty rather than inventing a fallback action (artboard 02).
 */
export function filterRowActions(
  sections: readonly PaletteRowActionSection[],
  query: string
): readonly PaletteRowActionSection[] {
  const needle = normalizeRankingText(query).text;
  if (needle === "") return sections;
  const filtered: PaletteRowActionSection[] = [];
  for (const section of sections) {
    const actions = section.actions.filter(action => matches(action, needle));
    if (actions.length > 0) filtered.push({ title: section.title, actions });
  }
  return filtered;
}

/** Flattened reading order — what ⏎ and the capture-phase chord matcher see. */
export function flattenRowActions(
  sections: readonly PaletteRowActionSection[]
): readonly PaletteRowAction[] {
  return sections.flatMap(section => section.actions);
}

/** The action ⏎ runs with the panel closed (US-014.AC-2). */
export function primaryRowAction(model: PaletteRowActionModel): PaletteRowAction | null {
  return flattenRowActions(model.sections).find(action => action.primary) ?? null;
}

export interface PaletteRowSources {
  readonly commands: readonly ResolvedPaletteCommand[];
  readonly sessions: readonly OsPaletteSessionResult[];
  /** Sessions where a message has the text. */
  readonly messages: readonly OsPaletteSessionResult[];
  readonly tabs: readonly OsPaletteTabResult[];
  readonly worktrees: readonly OsPaletteWorktreeResult[];
  readonly domainRows: readonly OsPaletteDomainRow[];
  /** The focused session's link row: a plain command row with no action panel. */
  readonly linkRows: readonly string[];
}

/**
 * Turns the highlighted cmdk value back into the thing it stands for.
 *
 * The palette's selection is a string because that is what the list needs; the
 * action panel needs the row itself. Resolving here — against the same lists the
 * rows were rendered from — is what keeps the panel from ever describing a row
 * that is no longer on screen.
 */
export function resolvePaletteRowSubject(
  sources: PaletteRowSources,
  value: string
): PaletteRowSubject | null {
  const command = sources.commands.find(entry => entry.id === value);
  if (command !== undefined) return { kind: "command", command };
  const session = [...sources.sessions, ...sources.messages].find(
    entry => paletteSessionRowValue(entry) === value
  );
  if (session !== undefined) return { kind: "session", session };
  const tab = sources.tabs.find(entry => `tab:${entry.windowId}` === value);
  if (tab !== undefined) return { kind: "tab", tab };
  const worktree = sources.worktrees.find(entry => `worktree:${entry.key}` === value);
  if (worktree !== undefined) return { kind: "worktree", entry: worktree };
  const row = sources.domainRows.find(entry => entry.key === value);
  if (row !== undefined) return { kind: "domain", row };
  return null;
}
