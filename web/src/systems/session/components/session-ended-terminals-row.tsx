import * as m from "@compozy/i18n/messages/session_work";
import * as terminalMessages from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Button, Spinner, useRelativeTick } from "@compozy/ui";
import { SquareTerminal } from "@compozy/ui/icons";

import { terminalRunAgainLabel } from "@/systems/terminal/parts";

import { endedTerminalsNotice, type SessionEndedTerminal } from "../lib/session-ended-terminals";
import { SessionNoticeRow } from "./session-notice-row";

export interface SessionEndedTerminalsRowProps {
  /** The last to end first. */
  terminals: readonly SessionEndedTerminal[];
  /** The agent worked after the terminals ended, so it has the note about them. */
  agentKnows: boolean;
  /** The one terminal starts again. */
  starting?: boolean;
  onOpen?: (terminal: SessionEndedTerminal) => void;
  /** Absent when the command cannot run again. */
  onRunAgain?: (terminal: SessionEndedTerminal) => void;
  /** Opens the list, where each of several terminals has its own actions. */
  onShowAll?: () => void;
}

/** The end of the conversation says which terminals a restart ended, in one row. */
export function SessionEndedTerminalsRow({
  terminals,
  agentKnows,
  starting = false,
  onOpen,
  onRunAgain,
  onShowAll,
}: SessionEndedTerminalsRowProps) {
  const locale = useLocale();
  const [first] = terminals;
  const nowMs = useRelativeTick(first?.ended.at ?? "");
  const notice = endedTerminalsNotice(terminals, { agentKnows, nowMs, locale });
  if (!first || !notice) return null;
  const single = terminals.length === 1;
  return (
    <div data-testid="session-ended-terminals">
      <SessionNoticeRow
        icon={<SquareTerminal className="text-subtle" />}
        reason={notice.reason}
        title={notice.title}
      >
        {single && onOpen ? (
          <Button onClick={() => onOpen(first)} size="sm" type="button" variant="ghost">
            {m.session_work_terminal_open_output({}, { locale })}
          </Button>
        ) : null}
        {single && onRunAgain ? (
          <Button
            disabled={starting}
            // The focus stays on the button while the request runs.
            focusableWhenDisabled
            onClick={() => onRunAgain(first)}
            size="sm"
            type="button"
            variant="neutral"
          >
            {starting ? (
              <>
                <Spinner aria-hidden="true" />
                {terminalMessages.terminal_starting_again({}, { locale })}
              </>
            ) : (
              terminalRunAgainLabel(first.ended, locale)
            )}
          </Button>
        ) : null}
        {!single && onShowAll ? (
          <Button onClick={onShowAll} size="sm" type="button" variant="neutral">
            {m.session_work_terminal_show_all({}, { locale })}
          </Button>
        ) : null}
      </SessionNoticeRow>
    </div>
  );
}
