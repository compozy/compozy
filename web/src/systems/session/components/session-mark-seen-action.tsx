import * as list from "@compozy/i18n/messages/session_list";
import { canMarkSeen, hasSessionFamily } from "../lib/session-seen";
import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { DropdownMenuItem, Spinner, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { CheckCheck } from "@compozy/ui/icons";

import { useMarkSessionSeenAction } from "../hooks/use-mark-session-seen";
import { namesTurnEnd, sessionAttentionReason } from "../lib/session-attention-reason";
import { sessionBadgeOf } from "../lib/session-badge";
import type { SessionPayload } from "../types";

/**
 * The session header's Mark as seen: shown only while the daemon reports a
 * Needs you the operator can clear, so a pending answer is never hidden here.
 */
export function SessionMarkSeenAction({ session }: { session: SessionPayload }) {
  const locale = useLocale();

  const { pending, onMarkSeen, onMarkFamilySeen } = useMarkSessionSeenAction();
  const reason = namesTurnEnd(session.attention)
    ? sessionAttentionReason(session, sessionBadgeOf(session), locale)
    : null;
  const reasons = reason?.detail.split("\n") ?? [];
  const Glyph = pending ? Spinner : CheckCheck;
  return (
    <>
      {canMarkSeen(session) && (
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
      )}
      {hasSessionFamily(session) && (
        <DropdownMenuItem disabled={pending} onClick={() => onMarkFamilySeen(session)}>
          <CheckCheck aria-hidden />
          {list.session_list_mark_family_seen({}, { locale })}
        </DropdownMenuItem>
      )}
    </>
  );
}
