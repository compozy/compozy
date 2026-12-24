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
import type { TeamReceipt, TeamReceiptState } from "../../../lib/team-run/types";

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
};

/** The failed states come first, because they need the operator. */
const ORDER: readonly TeamReceiptState[] = [
  "not_delivered",
  "not_notified",
  "not_confirmed",
  "waiting_for_resume",
  "waiting",
  "read",
];

/** The reasons of the program are codes. A person reads them as words. */
function causesOf(receipts: readonly TeamReceipt[]): readonly string[] {
  return [...new Set(receipts.flatMap(({ cause }) => (cause ? [cause.replaceAll("_", " ")] : [])))];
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
  const causes = causesOf(receipts);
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
