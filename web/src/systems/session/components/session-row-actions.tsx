import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  Spinner,
  TopbarOverflowIcon,
} from "@compozy/ui";

import { sessionRowBusy, sessionRowWorking } from "../lib/session-row-busy";
import { useSessionDisplayTitle } from "../hooks/use-session-display-title";
import { SessionRowMenuItems, type SessionRowMenuProps } from "./session-row-menu-items";

export type SessionRowActionsProps = SessionRowMenuProps;

/** The `…` menu of a session row or card: the same tree as its right-click menu. */
export function SessionRowActions(props: SessionRowActionsProps) {
  const locale = useLocale();

  const { session, actions } = props;
  const working = sessionRowWorking(actions, session);
  const title = useSessionDisplayTitle(session);

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={m.transcript_more_actions_for_path({ path: title }, { locale })}
        data-testid={`session-row-actions-${session.id}`}
        render={
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            disabled={sessionRowBusy(actions, session)}
            // The row's own work keeps the focus here, so its question returns the focus to it.
            focusableWhenDisabled={working && actions.pendingAction === null}
          />
        }
      >
        {working ? <Spinner className="size-3" /> : <TopbarOverflowIcon aria-hidden="true" />}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-auto min-w-56">
        <SessionRowMenuItems {...props} host="dropdown" />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
