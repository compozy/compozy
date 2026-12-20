import { type Locale, getLocale } from "@compozy/i18n";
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
}

export const PALETTE_VIEWS: Readonly<Record<string, PaletteViewDefinition>> = {
  sessions: {
    id: "sessions",
    get title() {
      return m.shell_commands_sessions();
    },
    icon: OS_APP_DESCRIPTORS.session.icon,
    get placeholder() {
      return m.shell_commands_search_sessions();
    },
    get enterHint() {
      return m.shell_commands_open_session();
    },
    get description() {
      return m.shell_commands_filter_sessions_by_state_and_open_one();
    },
  },
  worktrees: domainView("worktrees", "Worktrees", GitBranch),
  loops: domainView("loops", "Loops", OS_APP_DESCRIPTORS.loops.icon),
  automations: domainView("automations", "Automations", OS_APP_DESCRIPTORS.automations.icon),
  agents: domainView("agents", "Agents", OS_APP_DESCRIPTORS.agents.icon),
  vault: domainView("vault", "Vault", OS_APP_DESCRIPTORS.vault.icon),
  marketplace: domainView("marketplace", "Marketplace", OS_APP_DESCRIPTORS.marketplace.icon),
  extensions: domainView("extensions", "Extensions", Blocks),
  // Profiles owns a dedicated controller rather than the generic domain search:
  // its rows are identities with switch semantics, not catalog entries to open.
  profiles: {
    id: "profiles",
    get title() {
      return m.shell_commands_profiles();
    },
    icon: UsersRound,
    get placeholder() {
      return m.shell_commands_switch_profile();
    },
    get enterHint() {
      return m.shell_commands_switch();
    },
    get description() {
      return m.shell_commands_switch_create_and_manage_profiles();
    },
  },
};

function domainView(
  id: string,
  title: string,
  icon: OsAppDescriptor["icon"],
  locale: Locale = getLocale()
): PaletteViewDefinition {
  return {
    id,
    get title() {
      return paletteSectionLabel(title);
    },
    icon,
    get placeholder() {
      const lowerTitle = this.title.toLocaleLowerCase();
      return m.shell_commands_search({ lowerTitle }, { locale });
    },
    get enterHint() {
      return m.shell_commands_open_3({}, { locale });
    },
    get description() {
      const lowerTitle = this.title.toLocaleLowerCase();
      return m.shell_commands_search_and_open({ lowerTitle }, { locale });
    },
    domainTitle: title,
  };
}

/** Null for a view id this client has no renderer for — the caller degrades. */
export function paletteViewDefinition(id: PaletteViewId): PaletteViewDefinition | null {
  return PALETTE_VIEWS[id] ?? null;
}

/** One activatable result. `value` is the row's stable identity, not a search string. */
export interface PaletteViewRow {
  readonly value: string;
  readonly testId: string;
  readonly node: ReactNode;
  readonly disabled?: boolean;
  /** True when the row body has a title plus a sub-line. */
  readonly twoLine?: boolean;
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
  /** Filter chrome rendered between the input and the results. */
  readonly header: ReactNode | null;
  /** Shown in place of the results when `rows` is empty — names why. */
  readonly empty: ReactNode;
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
   * Runs before the stack pops. Returning `true` means the view consumed the
   * keystroke (it had a filter to clear); `false` pops one level.
   */
  onEmptyQueryBackspace(): boolean;
}

export interface PaletteViewControllerInput {
  readonly query: string;
  /** Closes the whole palette — call it when a row activates. */
  onDismiss(): void;
}
