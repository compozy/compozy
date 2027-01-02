import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { Archive, MoreHorizontal } from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@compozy/ui";

/** The quiet overflow on a place: removing the agent from it. */
export function AgentPlaceMenu({ label, onRemove }: { label: string; onRemove: () => void }) {
  const locale = useLocale();

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={m.agent_more_for_label({ label }, { locale })}
        render={<Button size="icon-sm" type="button" variant="quiet" />}
      >
        <MoreHorizontal aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onClick={onRemove}>
          <Archive aria-hidden="true" />
          {m.agent_remove_from({}, { locale })}
          {label}…
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
