import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_conversation";
import { useLocale } from "@compozy/i18n/react";
import { cn } from "@compozy/ui";
import {
  BellOff,
  CheckCheck,
  CircleHelp,
  Clock,
  OctagonX,
  PauseCircle,
  type LucideIcon,
} from "@compozy/ui/icons";

import { formatTeamList } from "../../../lib/team-run/format";
import type { TeamReceipt, TeamReceiptState } from "../../../lib/team-run/conversation-types";

interface ReceiptLook {
  icon: LucideIcon;
  className?: string;
  /** The message did not reach the member. */
  failed?: boolean;
  text: typeof m.swarm_conversation_receipt_read;
}

const LOOK: Record<TeamReceiptState, ReceiptLook> = {
  read: {
    icon: CheckCheck,
    className: "text-brand-strong",
    text: m.swarm_conversation_receipt_read,
  },
  waiting: { icon: Clock, text: m.swarm_conversation_receipt_waiting },
  waiting_for_resume: {
    icon: PauseCircle,
    text: m.swarm_conversation_receipt_waiting_for_resume,
  },
  not_notified: {
    icon: BellOff,
    failed: true,
    text: m.swarm_conversation_receipt_not_notified,
  },
  not_confirmed: { icon: CircleHelp, text: m.swarm_conversation_receipt_not_confirmed },
  not_delivered: {
    icon: OctagonX,
    failed: true,
    text: m.swarm_conversation_receipt_not_delivered,
  },
  unknown: { icon: CircleHelp, text: m.swarm_conversation_receipt_unknown },
};

/** The failed states come first, because they need the operator. */
const ORDER: readonly TeamReceiptState[] = [
  "not_delivered",
  "not_notified",
  "not_confirmed",
  "unknown",
  "waiting_for_resume",
  "waiting",
  "read",
];

type CauseText = typeof m.swarm_conversation_cause_refused;

/** The reasons of the host that a person can act on. */
const CAUSE = new Map<string, CauseText>([
  ["stopped", m.swarm_conversation_cause_stopped],
  ["session_not_active", m.swarm_conversation_cause_not_active],
  ["session_archive_requires_stopped", m.swarm_conversation_cause_not_active],
  ["message_rate_limited", m.swarm_conversation_cause_too_many],
  ["message_hop_limit", m.swarm_conversation_cause_too_many],
]);

/** One reason for each different text. A code of the host is never a text for a person. */
function causesOf(receipts: readonly TeamReceipt[], locale: Locale): readonly string[] {
  const texts = receipts.flatMap(({ cause }) => {
    if (!cause) return [];
    // A sentence of the program is already for a person.
    if (cause.includes(" ")) return [cause];
    return [(CAUSE.get(cause) ?? m.swarm_conversation_cause_refused)({}, { locale })];
  });
  return [...new Set(texts)];
}

function ReceiptLine({
  state,
  receipts,
  locale,
}: {
  state: TeamReceiptState;
  receipts: readonly TeamReceipt[];
  locale: Locale;
}) {
  const { icon: Icon, className, failed = false, text } = LOOK[state];
  const members = formatTeamList(
    receipts.map(receipt => receipt.member),
    locale
  );
  const causes = causesOf(receipts, locale);
  return (
    <li
      className={cn(
        "flex items-start gap-1.5 text-meta",
        failed ? "text-destructive" : "text-muted-foreground"
      )}
      data-receipt={state}
    >
      <Icon aria-hidden="true" className={cn("mt-px size-3.5 shrink-0", className)} />
      <span className="min-w-0 wrap-anywhere">
        {text({ members }, { locale })}
        {causes.length > 0 ? (
          <span className="block text-muted-foreground">
            {m.swarm_conversation_receipt_cause({ cause: causes.join(", ") }, { locale })}
          </span>
        ) : null}
      </span>
    </li>
  );
}

/** Who read a message of the operator. Each recipient has its own state. */
export function MessageReceipts({ receipts }: { receipts: readonly TeamReceipt[] }) {
  const locale = useLocale();
  if (receipts.length === 0) return null;
  return (
    <ul className="m-0 flex list-none flex-col gap-1 p-0" data-testid="team-message-receipts">
      {ORDER.map(state => {
        const items = receipts.filter(receipt => receipt.state === state);
        return items.length > 0 ? (
          <ReceiptLine key={state} locale={locale} receipts={items} state={state} />
        ) : null;
      })}
    </ul>
  );
}
