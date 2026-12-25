import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import type { TerminalOwnerSession } from "../lib/terminal-window-actions";

/**
 * The session whose agent opened this terminal, and the way back to it.
 *
 * The agent's face stands for the title where the title has no room. An owner without a face keeps
 * its title.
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
  const label = m.terminal_open_owner_session({ title: owner.title }, { locale });
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label={label}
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
          <bdi className={cn("min-w-0 truncate", hasMark && "@max-md/topbar:hidden")}>
            {owner.title}
          </bdi>
        )}
      </TooltipTrigger>
      <TooltipContent side="bottom">{label}</TooltipContent>
    </Tooltip>
  );
}
