import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { DropdownMenuItem, Spinner, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { CheckCheck } from "@compozy/ui/icons";

import { useMarkSessionSeenAction } from "../hooks/use-mark-session-seen";
import { ENDED_EARLY_ATTENTION, sessionAttentionReason } from "../lib/session-attention-reason";
import { sessionBadgeOf } from "../lib/session-badge";
import type { SessionPayload } from "../types";

/**
 * The session header's Mark as seen: shown only while the daemon reports a
 * Needs you the operator can clear, so a pending answer is never hidden here.
 */
export function SessionMarkSeenAction({ session }: { session: SessionPayload }) {
  const locale = useLocale();

  const { pending, onMarkSeen } = useMarkSessionSeenAction();
  if (!session.attention_dismissible) return null;
  const reason =
    session.attention === ENDED_EARLY_ATTENTION
      ? sessionAttentionReason(session, sessionBadgeOf(session), locale)
      : null;
  const reasons = reason?.detail.split("\n") ?? [];
  const Glyph = pending ? Spinner : CheckCheck;
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <DropdownMenuItem
            onClick={() => onMarkSeen(session)}
            disabled={pending}
            data-testid="session-mark-seen-button"
            aria-label={m.transcript_mark_as_seen({}, { locale })}
            aria-description={reasons.join(". ") || undefined}
          />
        }
      >
        <Glyph aria-hidden /> {m.transcript_mark_as_seen({}, { locale })}
      </TooltipTrigger>
      <TooltipContent role="tooltip">
        <span>
          {m.transcript_mark_as_seen({}, { locale })}
          {reasons.map(reason => (
            <span key={reason} className="block">
              {reason}
            </span>
          ))}
        </span>
      </TooltipContent>
    </Tooltip>
  );
}
