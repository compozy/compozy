import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { Kbd } from "@compozy/ui";

import { cn } from "@/lib/utils";

import { OsShortcutChords } from "./os-shortcut-chords";

interface HintProps {
  keys: string;
  /** The keys are a " / "-joined chord label: one cap per chord. */
  chords?: boolean;
  className?: string;
  children: ReactNode;
}

function Hint({ keys, chords, className, children }: HintProps) {
  return (
    <span className={cn("flex min-w-0 items-center gap-1.5 wrap-anywhere", className)}>
      {chords === true ? <OsShortcutChords label={keys} /> : <Kbd>{keys}</Kbd>}
      {children}
    </span>
  );
}

export interface OsPaletteFooterProps {
  /** What ⏎ does at this level. */
  enterHint: string;
  /** What ⌫ does on an empty query. Omitted at the root, where it does nothing. */
  backHint?: string;
  /** True when the active view renders filter controls ⇥ can reach. */
  hasFilters?: boolean;
  /**
   * The effective chord that opens the selected row's actions. It arrives as a
   * formatted label from the daemon keymap — the footer never spells a chord
   * itself (BR-6) — and is omitted when nothing is selected to act on.
   */
  actionsChord?: string;
  /** What → does at the end of the text, in a view that can step through one result. */
  nextHint?: string;
  className?: string;
}

/**
 * The palette's keyboard contract, stated where it is used.
 *
 * Nested views add keys the flat palette never had — ⌫ steps back out, and ⇥
 * reaches a view's filters — so the surface says so rather than leaving the
 * operator to discover that backspace does something other than delete. Each
 * hint is rendered only where it is true.
 */
export function OsPaletteFooter({
  enterHint,
  backHint,
  hasFilters,
  actionsChord,
  nextHint,
  className,
}: OsPaletteFooterProps) {
  const locale = useLocale();
  return (
    <div
      data-testid="os-palette-footer"
      className={cn(
        "flex flex-wrap items-center gap-x-3 gap-y-1.5 sm:gap-x-5 border-t border-line-soft px-4 py-2 text-eyebrow text-subtle",
        className
      )}
    >
      <Hint keys="↑↓">{m.shell_move({}, { locale })}</Hint>
      <Hint keys="⏎">{enterHint}</Hint>
      {nextHint === undefined ? null : (
        <Hint keys="→" className="max-sm:hidden">
          {nextHint}
        </Hint>
      )}
      {actionsChord === undefined ? null : (
        <Hint chords keys={actionsChord}>
          {m.shell_actions({}, { locale })}
        </Hint>
      )}
      {hasFilters === true ? <Hint keys="⇥">{m.shell_filters({}, { locale })}</Hint> : null}
      {backHint === undefined ? null : <Hint keys="⌫">{backHint}</Hint>}
      <Hint keys="esc" className="ms-auto">
        {m.shell_close_3({}, { locale })}
      </Hint>
    </div>
  );
}
