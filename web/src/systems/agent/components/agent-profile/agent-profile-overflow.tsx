import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  TopbarOverflowIcon,
} from "@compozy/ui";

/** Secondary agent actions in the window-head overflow. */
export function AgentProfileOverflow({
  onDuplicate,
  onDelete,
}: {
  onDuplicate: () => void;
  onDelete: () => void;
}) {
  const locale = useLocale();

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={m.agent_more_agent_actions({}, { locale })}
        data-testid="agent-page-overflow"
        render={<Button size="icon-sm" type="button" variant="quiet" />}
      >
        <TopbarOverflowIcon aria-hidden="true" className="size-4" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" data-testid="agent-page-overflow-menu">
        <DropdownMenuItem data-testid="agent-page-duplicate" onClick={onDuplicate}>
          {m.agent_duplicate({}, { locale })}
        </DropdownMenuItem>
        <DropdownMenuItem data-testid="agent-page-delete" onClick={onDelete} variant="destructive">
          {m.agent_delete({}, { locale })}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
