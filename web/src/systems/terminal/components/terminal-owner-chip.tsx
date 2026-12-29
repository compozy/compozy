import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import type { TerminalOwnerSession } from "../lib/terminal-window-actions";

/**
 * The session whose agent opened this terminal, and the way back to it.
 *
 * The agent's face stands for the title where the title has no room. An owner without a face keeps
 * its title. An agent on another computer reads "Opened by {agent} on {computer}", and it is plain
 * text when this app cannot open its session.
 */
export function TerminalOwnerChip({
  owner,
  markOnly = false,
}: {
  owner: TerminalOwnerSession;
  /** Something in the head outranks the title. */
  markOnly?: boolean;
}) {
  const locale = useLocale();
  const hasMark = Boolean(owner.mark);
  const openLabel = m.terminal_open_owner_session({ title: owner.title }, { locale });
  const text = owner.openedBy ?? owner.title;
  if (!owner.onOpen) {
    return (
      <span
        className="flex min-w-0 max-w-52 shrink items-center gap-1.5 px-1.5 text-form-input text-muted-foreground"
        data-testid="terminal-owner"
        title={text}
      >
        {owner.mark}
        <bdi className="min-w-0 truncate">{text}</bdi>
      </span>
    );
  }
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label={owner.openedBy ?? openLabel}
            className={cn(
              "min-w-0 max-w-52 shrink",
              hasMark &&
                "@max-md/topbar:size-button-icon-sm @max-md/topbar:shrink-0 @max-md/topbar:px-0",
              hasMark && markOnly && "size-button-icon-sm shrink-0 px-0"
            )}
            data-testid="terminal-owner"
            onClick={owner.onOpen}
            size="sm"
            type="button"
            variant="quiet"
          />
        }
      >
        {owner.mark}
        {hasMark && markOnly ? null : (
          <bdi className={cn("min-w-0 truncate", hasMark && "@max-md/topbar:hidden")}>{text}</bdi>
        )}
      </TooltipTrigger>
      <TooltipContent side="bottom">
        {owner.openedBy ? <span className="block">{owner.openedBy}</span> : null}
        <span className="block">{openLabel}</span>
      </TooltipContent>
    </Tooltip>
  );
}
