import * as m from "@compozy/i18n/messages/transcript_cards";
import type { PermissionRequest } from "@compozy/client-core";
import { useLocale } from "@compozy/i18n/react";
import { StateGlyph, Time } from "@compozy/ui";

import { terminalWaitingLead } from "../lib/permission-receipt-copy";

export interface PermissionWaitingLineProps {
  permission: PermissionRequest;
  /** ISO timestamp from the permission event, when the daemon published one. */
  askedAt?: string;
}

/**
 * Honest still-waiting line in the transcript while the composer dock holds
 * the decision. Elapsed time comes from `<Time>` — never `Date.now()` in render.
 */
export function PermissionWaitingLine({ permission, askedAt }: PermissionWaitingLineProps) {
  const locale = useLocale();

  const lead = terminalWaitingLead(permission);
  if (!lead) return null;
  return (
    <p
      className="flex min-h-transcript-row min-w-0 items-center gap-transcript-inline-gap px-1 py-0.5 text-transcript-body text-subtle"
      data-testid="permission-waiting-line"
      role="status"
    >
      <StateGlyph size="sm" state="attention" />
      <span className="min-w-0 truncate">
        {m.transcript_cards_waiting_for_your_approval_to({}, { locale })} {lead.verb}
        {lead.command ? (
          <>
            {" "}
            <code className="font-mono text-muted-foreground">{lead.command}</code>
          </>
        ) : null}
        {askedAt ? (
          <>
            {" "}
            {m.transcript_cards_asked_2({}, { locale })}{" "}
            <Time className="text-subtle" iso={askedAt} />
          </>
        ) : null}
      </span>
    </p>
  );
}
