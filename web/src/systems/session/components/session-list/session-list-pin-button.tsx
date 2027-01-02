import { useLocale } from "@compozy/i18n/react";
import { Pin, PinOff } from "@compozy/ui/icons";

import { Button, Icon, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import { useSessionDisplayTitle } from "../../hooks/use-session-display-title";
import { sessionHasOwnPlacement } from "../../lib/session-folders";
import { sessionIsInLater } from "../../lib/session-later";
import { sessionMenuActions } from "../../lib/session-menu-actions";
import { sessionRowBusy } from "../../lib/session-row-busy";
import type { SessionPayload } from "../../types";

/**
 * The row's quiet Pin to top / Unpin, beside its `…` in the end slot, so it reveals on hover and
 * focus the same way. Absent where the host has no Pinned section and on rows the menu offers
 * no pin verb for (a session that follows its parent; an archived or parked session not pinned).
 */
export function SessionListPinButton({
  session,
  actions,
}: {
  session: SessionPayload;
  actions: Pick<
    SessionLifecycleActionHandlers,
    "onPin" | "onUnpin" | "pendingAction" | "pendingSessionIds"
  >;
}) {
  const locale = useLocale();

  const title = useSessionDisplayTitle(session);
  const pinned = Boolean(session.pinned_at);
  const verb = pinned ? actions.onUnpin : actions.onPin;
  if (!verb || !sessionHasOwnPlacement(session)) return null;
  if (!pinned && (session.archived_at !== null || sessionIsInLater(session))) return null;
  const label = sessionMenuActions(locale)[pinned ? "unpin" : "pin"].label;
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={`${label}: ${title}`}
            data-testid={`session-row-pin-${session.id}`}
            disabled={sessionRowBusy(actions, session)}
            onClick={() => verb(session)}
          />
        }
      >
        <Icon as={pinned ? PinOff : Pin} size="sm" />
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}
