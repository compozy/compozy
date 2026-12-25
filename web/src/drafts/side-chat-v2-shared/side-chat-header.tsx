import {
  Archive,
  ArrowUpRight,
  Ellipsis,
  Minus,
  Pencil,
  Plus,
  Square,
  Trash2,
  X,
} from "@compozy/ui/icons";
import type { ReactNode } from "react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import type { SideChatWorkspace } from "./hooks/use-side-chat-workspace";
import { ClosedSidesPopover, InlineTabRenameInput } from "./side-chat-popovers";
import { SideChatSwitcher } from "./side-chat-switcher";
import type { SideChatV2Item } from "./types";

export function SideChatHeaderRow({
  children,
  onHide,
}: {
  children: ReactNode;
  onHide: () => void;
}) {
  return (
    <header
      className="flex min-h-11 shrink-0 items-center gap-0.5 border-b border-line-soft bg-canvas px-3 py-2"
      data-testid="side-chat-v2-header"
    >
      {children}
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              aria-label="Hide side chats"
              data-testid="side-chat-hide"
              onClick={onHide}
              size="icon-sm"
              type="button"
              variant="quiet"
            />
          }
        >
          <Minus aria-hidden="true" className="size-4" />
        </TooltipTrigger>
        <TooltipContent>Hide side chats · ⌘⌥S</TooltipContent>
      </Tooltip>
    </header>
  );
}

function SideChatActions({
  side,
  workspace,
}: {
  side: SideChatV2Item;
  workspace: SideChatWorkspace;
}) {
  const isLive =
    side.prompting || side.badge === "running" || (side.subagent_summary?.live ?? 0) > 0;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label={`Actions for ${side.name}`}
            className="data-[popup-open]:bg-selected"
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        <Ellipsis aria-hidden="true" className="size-4" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-48">
        <DropdownMenuItem onClick={() => workspace.setRenamingSideId(side.id)}>
          <Pencil aria-hidden="true" />
          Rename
        </DropdownMenuItem>
        {isLive ? (
          <DropdownMenuItem onClick={() => workspace.stopSide(side.id)}>
            <Square aria-hidden="true" />
            Stop
          </DropdownMenuItem>
        ) : null}
        <DropdownMenuItem onClick={() => workspace.promoteSide(side.id)}>
          <ArrowUpRight aria-hidden="true" />
          Promote to session
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem onClick={() => workspace.requestCloseSide(side.id)}>
          <Archive aria-hidden="true" />
          Close
        </DropdownMenuItem>
        <DropdownMenuItem
          onClick={() => workspace.requestDeleteSide(side.id)}
          variant="destructive"
        >
          <Trash2 aria-hidden="true" />
          Delete
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function SideChatDraftActions({ workspace }: { workspace: SideChatWorkspace }) {
  const { activeDraft, openSides, draftTabs } = workspace;
  return (
    <>
      {activeDraft && openSides.length + draftTabs.length > 1 ? (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                aria-label="Discard draft"
                onClick={() => workspace.discardDraft(activeDraft.id)}
                size="icon-sm"
                type="button"
                variant="quiet"
              />
            }
          >
            <X aria-hidden="true" className="size-4" />
          </TooltipTrigger>
          <TooltipContent>Discard draft</TooltipContent>
        </Tooltip>
      ) : null}
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              aria-label="New side chat"
              data-testid="side-chat-new-tab"
              onClick={() => workspace.openNewDraft()}
              size="icon-sm"
              type="button"
              variant="quiet"
            />
          }
        >
          <Plus aria-hidden="true" className="size-4" />
        </TooltipTrigger>
        <TooltipContent>New side chat</TooltipContent>
      </Tooltip>
    </>
  );
}

export function SideChatHeader({
  workspace,
  viewer,
}: {
  workspace: SideChatWorkspace;
  viewer: boolean;
}) {
  const { activeSide, renamingSideId } = workspace;
  const renaming = !viewer && activeSide?.id === renamingSideId;
  return (
    <SideChatHeaderRow onHide={() => workspace.setPanelOpen(false)}>
      <div className="mr-2 flex min-w-0 flex-1 items-center">
        {activeSide && renaming ? (
          <InlineTabRenameInput
            initialValue={activeSide.name}
            onCancel={() => workspace.setRenamingSideId(null)}
            onCommit={title => workspace.renameSide(activeSide.id, title)}
          />
        ) : (
          <SideChatSwitcher workspace={workspace} viewer={viewer} />
        )}
      </div>
      {!viewer && activeSide && !renaming ? (
        <SideChatActions side={activeSide} workspace={workspace} />
      ) : null}
      {!viewer ? <SideChatDraftActions workspace={workspace} /> : null}
      <ClosedSidesPopover
        closedSides={workspace.closedSides}
        onDelete={workspace.requestDeleteSide}
        onOpenChange={workspace.setClosedPopoverOpen}
        onReopen={workspace.reopenClosedSide}
        open={workspace.closedPopoverOpen}
        viewer={viewer}
      />
    </SideChatHeaderRow>
  );
}
