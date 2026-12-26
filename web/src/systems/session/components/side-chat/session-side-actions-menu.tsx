import * as sideMessages from "@compozy/i18n/messages/composer_states";
import * as m from "@compozy/i18n/messages/session_side";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@compozy/ui";
import { Archive, ArrowUpRight, Ellipsis, Pencil, Square, Trash2 } from "@compozy/ui/icons";

import type { SessionSideItem } from "../../adapters/session-side-api";
import { sideChatTitle } from "../../lib/session-side";
import { sideChatStoppable } from "../../lib/session-side-signal";
import type { SessionSideHeaderModel } from "./session-side-header-model";

/**
 * One side chat's `…` actions (`_uiux.md` S1/S4): Rename, Stop while it works, Promote to session,
 * then Close and Delete. Stop and Close keep the panel; Delete asks first.
 */
export function SessionSideActionsMenu({
  side,
  model,
}: {
  side: SessionSideItem;
  model: SessionSideHeaderModel;
}) {
  const locale = useLocale();

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label={m.session_side_actions_for_name(
              { name: sideChatTitle(side, locale) },
              { locale }
            )}
            className="data-[popup-open]:bg-selected"
            data-testid="side-chat-actions"
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        <Ellipsis aria-hidden="true" className="size-4" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-48">
        <DropdownMenuItem
          data-testid="side-chat-rename"
          onClick={() => model.onRenameStart(side.id)}
        >
          <Pencil aria-hidden="true" />
          {sideMessages.composer_states_side_rename({}, { locale })}
        </DropdownMenuItem>
        {sideChatStoppable(side) ? (
          <DropdownMenuItem data-testid="side-chat-stop" onClick={() => model.onStop(side.id)}>
            <Square aria-hidden="true" className="size-3 fill-current" />
            {sideMessages.composer_states_stop({}, { locale })}
          </DropdownMenuItem>
        ) : null}
        <DropdownMenuItem data-testid="side-chat-promote" onClick={() => model.onPromote(side.id)}>
          <ArrowUpRight aria-hidden="true" />
          {sideMessages.composer_states_side_promote({}, { locale })}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem data-testid="side-chat-close" onClick={() => model.onClose(side.id)}>
          <Archive aria-hidden="true" />
          {sideMessages.composer_states_side_close({}, { locale })}
        </DropdownMenuItem>
        <DropdownMenuItem
          data-testid="side-chat-delete"
          onClick={() => model.onDelete(side.id)}
          variant="destructive"
        >
          <Trash2 aria-hidden="true" />
          {sideMessages.composer_states_delete({}, { locale })}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
