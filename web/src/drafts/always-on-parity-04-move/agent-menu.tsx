/**
 * The session's actions menu. `SessionActionsMenu` and `AlwaysOnAgentMenu` read live queries, so
 * the draft repeats their agent group, with the new entry after Heartbeat.
 */
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { Archive, Bot, HeartPulse, MonitorUp, Pause } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  TopbarOverflowIcon,
} from "@compozy/ui";

import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { MOVE_COPY } from "./copy";

export function AgentMenu({ initialOpen, onMove }: { initialOpen: boolean; onMove: () => void }) {
  const t = useDraftCopy(MOVE_COPY);
  const locale = useLocale();
  const [open, setOpen] = useState(initialOpen);
  return (
    <DropdownMenu onOpenChange={setOpen} open={open}>
      <DropdownMenuTrigger
        aria-label={m.session_background_always_on_agent({}, { locale })}
        render={<Button size="icon-sm" type="button" variant="quiet" />}
      >
        <TopbarOverflowIcon aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-60">
        <DropdownMenuGroup>
          <DropdownMenuLabel>
            {m.session_background_always_on_agent({}, { locale })}
          </DropdownMenuLabel>
          <DropdownMenuItem>
            <Pause aria-hidden="true" />
            {m.session_background_pause({}, { locale })}
          </DropdownMenuItem>
          <DropdownMenuItem>
            <Bot aria-hidden="true" />
            {m.session_background_open_agent({}, { locale })}
          </DropdownMenuItem>
          <DropdownMenuItem>
            <HeartPulse aria-hidden="true" />
            {m.session_background_heartbeat({}, { locale })}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={onMove}>
            <MonitorUp aria-hidden="true" />
            {t.entry}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem>
            <Archive aria-hidden="true" />
            {m.session_background_archive({}, { locale })}
          </DropdownMenuItem>
        </DropdownMenuGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
