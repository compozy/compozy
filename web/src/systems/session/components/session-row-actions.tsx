import { useState } from "react";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  Spinner,
  TopbarOverflowIcon,
} from "@compozy/ui";

import { sessionRowKeyFor } from "../lib/session-row-ref";
import { useSessionDisplayTitle } from "../hooks/use-session-display-title";
import { SessionRowMenuItems, type SessionRowMenuProps } from "./session-row-menu-items";

export type SessionRowActionsProps = SessionRowMenuProps;

/** The `…` menu of a session row or card: the same tree as its right-click menu. */
export function SessionRowActions(props: SessionRowActionsProps) {
  const { session, actions } = props;
  const [open, setOpen] = useState(false);
  const pending = actions.pendingSessionIds.includes(sessionRowKeyFor(session))
    ? actions.pendingAction
    : null;
  const disabled = actions.pendingAction !== null;
  const title = useSessionDisplayTitle(session);
  const icon = pending ? <Spinner className="size-3" /> : <TopbarOverflowIcon aria-hidden="true" />;
  const label = `More actions for ${title}`;
  const testId = `session-row-actions-${session.id}`;

  if (!open) {
    return (
      <Button
        aria-expanded={false}
        aria-haspopup="menu"
        aria-label={label}
        data-testid={testId}
        disabled={disabled}
        onClick={event => {
          event.stopPropagation();
          if (!disabled) setOpen(true);
        }}
        onKeyDown={event => {
          if (!disabled && (event.key === "ArrowDown" || event.key === "ArrowUp")) {
            event.preventDefault();
            setOpen(true);
          }
        }}
        size="icon-sm"
        type="button"
        variant="ghost"
      >
        {icon}
      </Button>
    );
  }

  return (
    <DropdownMenu onOpenChange={setOpen} open={open}>
      <DropdownMenuTrigger
        aria-label={label}
        data-testid={testId}
        render={<Button disabled={disabled} size="icon-sm" type="button" variant="ghost" />}
      >
        {icon}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-auto min-w-56">
        <SessionRowMenuItems {...props} host="dropdown" />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
