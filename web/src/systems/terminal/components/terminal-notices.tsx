import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import {
  ScissorsLineDashed,
  ShieldAlert,
  TicketX,
  Unplug,
  Users,
  type LucideIcon,
} from "@compozy/ui/icons";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertMeta,
  AlertTitle,
  Button,
  cn,
  MonoId,
} from "@compozy/ui";

import { terminalErrorCopy, terminalGapCopy } from "../lib/terminal-copy";
import { TERMINAL_ENTER_CLASS } from "../lib/terminal-motion";
import type { TerminalGapNotice } from "../stores/terminal-store";
import { TerminalOverlayMark } from "./terminal-connecting-line";

const NOTICE_ICONS: Record<string, LucideIcon> = {
  ticket_expired: TicketX,
  ticket_invalid: TicketX,
  subscriber_limit_reached: Users,
  slow_consumer: Unplug,
  journal_unavailable: ShieldAlert,
};

/** The board's notices carry no headline tier — a bold lead-in over body text. */
const NOTICE_TITLE_CLASS = "text-form-input font-medium";

export interface TerminalStreamNoticeProps {
  code: string;
  message: string;
  /** Present only where retrying is genuinely the remedy. */
  onReconnect?: () => void;
  /**
   * Opens the journal.
   *
   * Offered when the terminal itself is gone (`terminal_not_found`,
   * `terminal_expired`): there is nothing to retry, but everything it ran is
   * still recorded. No other code gets an invented way out.
   */
  onViewJournal?: () => void;
}

/**
 * A stream refusal, stated as a sentence with its machine code beneath.
 *
 * The code stays visible because it is what a person carries into a CLI or an
 * issue; it never becomes the headline. Pinned inside the surface, the notice
 * reads as a bar rather than a floating card.
 */
export function TerminalStreamNotice({
  code,
  message,
  onReconnect,
  onViewJournal,
}: TerminalStreamNoticeProps) {
  const locale = useLocale();

  const copy = terminalErrorCopy(code, message, locale);
  const Icon = NOTICE_ICONS[code];
  // A terminal that no longer exists cannot be reconnected to; its journal is
  // the only thing left to open.
  const gone = code === "terminal_not_found" || code === "terminal_expired";
  // These failures can be repaired by minting a fresh attachment. A full
  // subscriber list cannot: retrying before someone leaves only repeats the
  // same refusal, even when the caller has a reconnect callback available.
  const retryable =
    code === "ticket_expired" ||
    code === "ticket_invalid" ||
    code === "slow_consumer" ||
    code === "attach_timeout";
  const detail =
    code === "subscriber_limit_reached" && message.trim() !== "" ? message : copy.detail;
  // Warning is reserved for the audit-blocked pause. Other refusals are
  // information: the signal grammar must not paint every stream error amber.
  const variant = code === "journal_unavailable" ? "warning" : "default";
  return (
    // A refusal is urgent — the primitive's assertive `role="alert"` stands.
    <Alert
      className={cn("rounded-none", TERMINAL_ENTER_CLASS)}
      data-testid={`terminal-notice-${code}`}
      variant={variant}
    >
      {Icon ? <Icon aria-hidden="true" /> : null}
      <AlertTitle className={NOTICE_TITLE_CLASS}>{copy.title}</AlertTitle>
      {detail ? <AlertDescription>{detail}</AlertDescription> : null}
      <AlertMeta>
        <MonoId size="sm" value={code} />
      </AlertMeta>
      {gone && onViewJournal ? (
        <AlertActions>
          <Button
            data-testid="terminal-notice-view-journal"
            onClick={onViewJournal}
            size="xs"
            type="button"
            variant="secondary"
          >
            {m.terminal_view_journal({}, { locale })}
          </Button>
        </AlertActions>
      ) : retryable && onReconnect ? (
        <AlertActions>
          <Button onClick={onReconnect} size="xs" type="button" variant="secondary">
            {m.terminal_reconnect({}, { locale })}
          </Button>
        </AlertActions>
      ) : null}
    </Alert>
  );
}

/**
 * Output was skipped, and how much.
 *
 * A viewer that fell behind is told of the break while a clean current picture is drawn. It is
 * never a splice that reads as continuous output.
 */
export function TerminalGapSeam({ gap }: { gap: TerminalGapNotice }) {
  const locale = useLocale();

  return (
    <TerminalOverlayMark data-testid="terminal-gap-seam">
      <ScissorsLineDashed aria-hidden="true" className="size-3 shrink-0 text-warning" />
      <span className="min-w-0 wrap-anywhere">{terminalGapCopy(gap.droppedBytes, locale)}</span>
    </TerminalOverlayMark>
  );
}
