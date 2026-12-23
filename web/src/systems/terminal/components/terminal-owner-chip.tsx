import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Button, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import type { TerminalOwnerSession } from "../lib/terminal-window-actions";

/** The session whose agent opened this terminal, and the way back to it. */
export function TerminalOwnerChip({ owner }: { owner: TerminalOwnerSession }) {
  const locale = useLocale();
  const label = m.terminal_open_owner_session({ title: owner.title }, { locale });
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label={label}
            className="min-w-0 max-w-52 shrink"
            data-testid="terminal-owner"
            onClick={owner.onOpen}
            size="sm"
            type="button"
            variant="quiet"
          />
        }
      >
        {owner.mark}
        <bdi className="min-w-0 truncate">{owner.title}</bdi>
      </TooltipTrigger>
      <TooltipContent side="bottom">{label}</TooltipContent>
    </Tooltip>
  );
}
