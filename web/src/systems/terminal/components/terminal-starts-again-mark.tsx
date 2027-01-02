import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Pill, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { RotateCw } from "@compozy/ui/icons";

import { terminalSessionOwner } from "../lib/terminal-owner";
import type { TerminalInfo } from "../types";

/** The head says that CompozyOS starts this command again after a restart. */
export function TerminalStartsAgainMark({ terminal }: { terminal: Pick<TerminalInfo, "owner"> }) {
  const locale = useLocale();
  const label = m.terminal_starts_again_after_restart({}, { locale });
  return (
    <Tooltip>
      <TooltipTrigger render={<span className="inline-flex shrink-0 max-sm:hidden" />}>
        <Pill data-testid="terminal-starts-again" form="plain" size="sm" tone="neutral">
          <RotateCw aria-hidden="true" className="size-3" />
          <span className="@max-lg/topbar:sr-only">{label}</span>
        </Pill>
      </TooltipTrigger>
      <TooltipContent>
        {/* Only the terminal of a session has an agent, and a list that can turn the mark off. */}
        {terminalSessionOwner(terminal)?.session_id
          ? m.terminal_starts_again_hint({}, { locale })
          : label}
      </TooltipContent>
    </Tooltip>
  );
}
