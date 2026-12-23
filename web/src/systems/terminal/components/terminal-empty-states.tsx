import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Moon, RotateCcw, TerminalSquare } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Button, Empty } from "@compozy/ui";

import { useWindowAutofocus } from "../hooks/use-terminal-autofocus";

export interface TerminalEmptyStateProps {
  /** The window has the focus, so Enter opens a terminal at once. */
  focused?: boolean;
  onOpenTerminal?: () => void;
}

function TerminalEmptyFrame({ children }: { children: ReactNode }) {
  return (
    <div className="flex min-h-0 flex-1 items-center justify-center px-6 py-10">{children}</div>
  );
}

/**
 * A project with no terminals.
 *
 * Reached where opening one is not this window's call — aggregate reads and
 * isolated hosts — or after the cap dialog was dismissed. One sentence, one
 * button, and the key that presses it.
 */
export function TerminalEmptyState({ focused = false, onOpenTerminal }: TerminalEmptyStateProps) {
  const locale = useLocale();
  const openRef = useWindowAutofocus<HTMLButtonElement>(focused);

  return (
    <TerminalEmptyFrame>
      <Empty
        action={
          onOpenTerminal ? (
            <Button
              data-testid="terminal-empty-open"
              kbd="⏎"
              onClick={onOpenTerminal}
              ref={openRef}
              type="button"
              variant="primary"
            >
              {m.terminal_open_a_terminal({}, { locale })}
            </Button>
          ) : undefined
        }
        data-testid="terminal-empty"
        icon={TerminalSquare}
        title={m.terminal_none_open({}, { locale })}
      />
    </TerminalEmptyFrame>
  );
}

export interface TerminalExpiredStateProps {
  onOpenTerminal?: () => void;
  onViewJournal?: () => void;
  /**
   * How long it went unwatched, already phrased — `[terminal].detached_ttl`.
   *
   * Configurable, so it is passed in rather than assumed. Without it the state
   * says what happened and leaves out the duration, which is better than
   * printing a default this installation may not be using.
   */
  idleFor?: string;
}

function terminalHistoryActions(
  {
    onOpenTerminal,
    onViewJournal,
  }: Pick<TerminalExpiredStateProps, "onOpenTerminal" | "onViewJournal">,
  locale: Locale
): ReactNode | undefined {
  if (!onOpenTerminal && !onViewJournal) return undefined;
  return (
    <>
      {onOpenTerminal ? (
        <Button onClick={onOpenTerminal} size="sm" type="button" variant="secondary">
          {m.terminal_open_a_new_terminal({}, { locale })}
        </Button>
      ) : null}
      {onViewJournal ? (
        <Button onClick={onViewJournal} size="sm" type="button" variant="ghost">
          {m.terminal_view_journal({}, { locale })}
        </Button>
      ) : null}
    </>
  );
}

/** Reclaimed after an idle period. The journal outlives the terminal. */
export function TerminalExpiredState({
  idleFor,
  onOpenTerminal,
  onViewJournal,
}: TerminalExpiredStateProps) {
  const locale = useLocale();

  return (
    <TerminalEmptyFrame>
      <Empty
        action={terminalHistoryActions({ onOpenTerminal, onViewJournal }, locale)}
        cause={m.terminal_terminal_expired_410_reclaimed_value_without_viewers(
          { value: idleFor ? m.terminal_after_idlefor({ idleFor }, { locale }) : "" },
          { locale }
        )}
        data-testid="terminal-expired"
        icon={Moon}
        title={m.terminal_this_terminal_was_cleaned_up({}, { locale })}
      />
    </TerminalEmptyFrame>
  );
}

/**
 * Gone — closed, expired, or never at this address.
 *
 * Distinct from a program's own exit: no exit code is shown, because none
 * exists. The copy does not invent a restart the daemon did not report.
 */
export function TerminalNotFoundState({
  onOpenTerminal,
  onViewJournal,
}: {
  onOpenTerminal?: () => void;
  onViewJournal?: () => void;
}) {
  const locale = useLocale();

  return (
    <TerminalEmptyFrame>
      <Empty
        action={terminalHistoryActions({ onOpenTerminal, onViewJournal }, locale)}
        cause="terminal_not_found"
        data-testid="terminal-not-found"
        icon={RotateCcw}
        title={m.terminal_this_terminal_isnt_here({}, { locale })}
      />
    </TerminalEmptyFrame>
  );
}
