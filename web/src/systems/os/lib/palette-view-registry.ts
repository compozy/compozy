import { type Locale } from "@compozy/i18n";
import * as shell from "@compozy/i18n/messages/shell";
import * as m from "@compozy/i18n/messages/shell_commands";
import { paletteSectionLabel } from "./palette-section-label";
/**
 * The command palette's built-in view renderers (ADR-003).
 *
 * A view is a scoped, list-shaped level the root palette can push. The generic
 * shell owns the input, the keyboard contract, selection, the empty state and
 * the footer, so a view supplies only data — that is what keeps the mechanism
 * generic instead of one view's shape hardened into the palette.
 *
 * View *membership* is the daemon's: the registry serves a `view` action per
 * available view and the palette offers exactly those. This module owns only
 * the render side, so an id the daemon serves without a renderer here resolves
 * to null and degrades honestly rather than crashing (BR-2).
 */
import type { ReactNode } from "react";

import { Blocks, GitBranch, UsersRound } from "@compozy/ui/icons";

import { OS_APP_DESCRIPTORS, type OsAppDescriptor } from "./app-catalog";

/** Open id space: the daemon (and, from P6, extensions) name the views. */
export type PaletteViewId = string;

/** First segment of an `ext.<name>` source or `ext.<name>.*` view/command id. */
export function parseExtensionName(id: string): string | null {
  return /^ext\.([^.]+)(?:\.|$)/.exec(id)?.[1] ?? null;
}

export interface PaletteViewDefinition {
  readonly id: PaletteViewId;
  /** Breadcrumb crumb and root entry label. */
  readonly title: string;
  readonly icon: OsAppDescriptor["icon"];
  /** Replaces the root placeholder while this view is the active level. */
  readonly placeholder: string;
  /** What ⏎ does here, rendered in the footer hint. */
  readonly enterHint: string;
  /** Dialog description for assistive technology. */
  readonly description: string;
  /** Query adapter title for built-in list views; sessions owns a dedicated controller. */
  readonly domainTitle?: string;
  /** The view has a large frame of one size, with its field in the head. */
  readonly wide?: boolean;
}

const PALETTE_VIEWS: Readonly<Record<string, (locale: Locale) => PaletteViewDefinition>> = {
  sessions: locale => ({
    id: "sessions",
    title: m.shell_commands_sessions({}, { locale }),
    icon: OS_APP_DESCRIPTORS.session.icon,
    placeholder: shell.shell_search_titles_and_messages({}, { locale }),
    enterHint: shell.shell_open({}, { locale }),
    description: m.shell_commands_filter_sessions_by_state_and_open_one({}, { locale }),
    wide: true,
  }),
  worktrees: locale => domainView("worktrees", "Worktrees", GitBranch, locale),
  loops: locale => domainView("loops", "Loops", OS_APP_DESCRIPTORS.loops.icon, locale),
  automations: locale =>
    domainView("automations", "Automations", OS_APP_DESCRIPTORS.automations.icon, locale),
  agents: locale => domainView("agents", "Agents", OS_APP_DESCRIPTORS.agents.icon, locale),
  vault: locale => domainView("vault", "Vault", OS_APP_DESCRIPTORS.vault.icon, locale),
  marketplace: locale =>
    domainView("marketplace", "Marketplace", OS_APP_DESCRIPTORS.marketplace.icon, locale),
  extensions: locale => domainView("extensions", "Extensions", Blocks, locale),
  // Profiles owns a dedicated controller rather than the generic domain search:
  // its rows are identities with switch semantics, not catalog entries to open.
  profiles: locale => ({
    id: "profiles",
    title: m.shell_commands_profiles({}, { locale }),
    icon: UsersRound,
    placeholder: m.shell_commands_switch_profile({}, { locale }),
    enterHint: m.shell_commands_switch({}, { locale }),
    description: m.shell_commands_switch_create_and_manage_profiles({}, { locale }),
  }),
};

function domainView(
  id: string,
  title: string,
  icon: OsAppDescriptor["icon"],
  locale: Locale
): PaletteViewDefinition {
  const localizedTitle = paletteSectionLabel(title, locale);
  const lowerTitle = localizedTitle.toLocaleLowerCase(locale);
  return {
    id,
    title: localizedTitle,
    icon,
    placeholder: m.shell_commands_search({ lowerTitle }, { locale }),
    enterHint: m.shell_commands_open_3({}, { locale }),
    description: m.shell_commands_search_and_open({ lowerTitle }, { locale }),
    domainTitle: title,
  };
}

/** Null for a view id this client has no renderer for — the caller degrades. */
export function paletteViewDefinition(
  id: PaletteViewId,
  locale: Locale
): PaletteViewDefinition | null {
  return Object.hasOwn(PALETTE_VIEWS, id) ? (PALETTE_VIEWS[id]?.(locale) ?? null) : null;
}

/** One activatable result. `value` is the row's stable identity, not a search string. */
export interface PaletteViewRow {
  readonly value: string;
  readonly testId: string;
  readonly node: ReactNode;
  readonly disabled?: boolean;
  /** True when the row body has a title plus a sub-line. */
  readonly twoLine?: boolean;
  /** The heading over this row and its neighbours with the same one. A wide view draws it. */
  readonly group?: string;
  /** One line in the results of a wide view, such as a value to pick. */
  readonly oneLine?: boolean;
  onSelect(): void;
}

export interface PaletteViewContent {
  readonly kind?: "list" | "detail" | "form" | "grid";
  readonly rows: readonly PaletteViewRow[];
  /** Kind-specific body rendered in place of list rows. */
  readonly body?: ReactNode;
  /** Selection-driven detail that stays beside the list without owning focus. */
  readonly aside?: ReactNode;
  onSelectionChange?(value: string): void;
  /** Filters, bands and other chrome rendered between the input and the results. */
  readonly header: ReactNode | null;
  /** The header has filter chips, so ⇥ goes from the field to one. */
  readonly hasFilters?: boolean;
  /** A grid draws its tiles in `body`, so it says here that one can be selected. */
  readonly hasTiles?: boolean;
  /** Shown in place of the results when `rows` is empty — names why. */
  readonly empty: ReactNode;
  /**
   * `empty` stands for rows on their way, so a wide view keeps its columns and the footer keeps the
   * keys of a result.
   */
  readonly awaitingRows?: boolean;
  /**
   * The line above the footer, outside the scroll area of a wide view: what its answer lacks.
   */
  readonly notice?: ReactNode;
  /** The number of results after a search settles, for a screen reader. */
  readonly resultCount?: number | null;
  /** The search has more results than the count, or it did not read everything. */
  readonly resultsTruncated?: boolean;
  /**
   * Trailing truth about the list itself — what the view matched but did not
   * render, or which sources failed. Never a control, never selectable.
   */
  readonly note: ReactNode | null;
  /** What ⌫ does on an empty query: the view's own reset, else "back". */
  readonly backHint: string;
  /**
   * Changes whenever the view itself re-scoped the list (a filter, a breadth).
   * The shell keeps the keyboard selection across every other change, so this
   * is what separates "the operator narrowed the list" — land on the first
   * result — from "the catalog moved underneath them" — stay put.
   */
  readonly resetKey: string;
  /**
   * The rows load in parts and their first one is the offer, so the highlight stays on the first
   * row until the operator moves it.
   */
  readonly startsAtFirst?: boolean;
  /**
   * Runs before the stack pops. Returning `true` means the view consumed the
   * keystroke (it had a filter to clear); `false` pops one level.
   */
  onEmptyQueryBackspace(): boolean;
}

/** The move and open keys act on something: a result that can run, or one that is on its way. */
export function paletteViewHasTargets(
  content: Pick<PaletteViewContent, "rows" | "hasTiles" | "awaitingRows">
): boolean {
  return (
    content.awaitingRows === true ||
    content.hasTiles === true ||
    content.rows.some(row => row.disabled !== true)
  );
}

export interface PaletteViewControllerInput {
  readonly query: string;
  /** Closes the whole palette — call it when a row activates. */
  onDismiss(): void;
}
