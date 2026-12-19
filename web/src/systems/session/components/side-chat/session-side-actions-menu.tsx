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
import { SIDE_CHAT_COPY, sideChatTitle } from "../../lib/session-side";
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
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label={`Actions for ${sideChatTitle(side)}`}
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
          {SIDE_CHAT_COPY.rename}
        </DropdownMenuItem>
        {sideChatStoppable(side) ? (
          <DropdownMenuItem data-testid="side-chat-stop" onClick={() => model.onStop(side.id)}>
            <Square aria-hidden="true" />
            {SIDE_CHAT_COPY.stop}
          </DropdownMenuItem>
        ) : null}
        <DropdownMenuItem data-testid="side-chat-promote" onClick={() => model.onPromote(side.id)}>
          <ArrowUpRight aria-hidden="true" />
          {SIDE_CHAT_COPY.promote}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem data-testid="side-chat-close" onClick={() => model.onClose(side.id)}>
          <Archive aria-hidden="true" />
          {SIDE_CHAT_COPY.close}
        </DropdownMenuItem>
        <DropdownMenuItem
          data-testid="side-chat-delete"
          onClick={() => model.onDelete(side.id)}
          variant="destructive"
        >
          <Trash2 aria-hidden="true" />
          {SIDE_CHAT_COPY.delete}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
