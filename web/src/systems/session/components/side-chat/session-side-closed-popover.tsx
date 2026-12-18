import {
  Button,
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { Archive, RotateCcw, Trash2 } from "@compozy/ui/icons";

import type { SessionSideItem } from "../../adapters/session-side-api";
import { SIDE_CHAT_COPY, sideChatTitle } from "../../lib/session-side";

function subagentCount(count: number): string {
  if (count === 0) return "";
  return ` · ${count} ${count === 1 ? "subagent" : "subagents"}`;
}

function ClosedRow({
  side,
  readOnly,
  onReopen,
  onDelete,
}: {
  side: SessionSideItem;
  readOnly: boolean;
  onReopen: () => void;
  onDelete: () => void;
}) {
  const title = sideChatTitle(side);
  return (
    <li
      className="flex items-center gap-2 rounded-md px-2.5 py-2 transition-colors hover:bg-surface-2"
      data-testid={`side-chat-closed-row-${side.id}`}
    >
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="truncate text-small-body font-medium text-fg">{title}</span>
        <span className="text-micro text-subtle">
          {side.agent_name}
          {subagentCount(side.owned_subagent_count)}
        </span>
      </div>
      {readOnly ? null : (
        <div className="flex shrink-0 items-center gap-1">
          <Button onClick={onReopen} size="xs" type="button" variant="secondary">
            <RotateCcw aria-hidden="true" data-icon="inline-start" />
            {SIDE_CHAT_COPY.reopen}
          </Button>
          <Button
            aria-label={`${SIDE_CHAT_COPY.delete} ${title}`}
            className="text-muted-foreground hover:text-destructive"
            onClick={onDelete}
            size="icon-xs"
            type="button"
            variant="quiet"
          >
            <Trash2 aria-hidden="true" className="size-3.5" />
          </Button>
        </div>
      )}
    </li>
  );
}

/**
 * Closed side chats (`_uiux.md` S4): an icon-only trigger without a label or count, and a list of
 * closed side chats with Reopen and Delete. The list reads `archived=true` only while open.
 */
export function SessionSideClosedPopover({
  closed,
  open,
  readOnly,
  onOpenChange,
  onReopen,
  onDelete,
}: {
  closed: readonly SessionSideItem[];
  open: boolean;
  readOnly: boolean;
  onOpenChange: (open: boolean) => void;
  onReopen: (id: string) => void;
  onDelete: (id: string) => void;
}) {
  return (
    <Popover onOpenChange={onOpenChange} open={open}>
      <Tooltip>
        <PopoverTrigger
          render={
            <TooltipTrigger
              render={
                <Button
                  aria-label={SIDE_CHAT_COPY.closedSideChats}
                  className="data-[popup-open]:bg-selected"
                  data-testid="side-chat-closed-trigger"
                  size="icon-sm"
                  type="button"
                  variant="quiet"
                />
              }
            />
          }
        >
          <Archive aria-hidden="true" className="size-4" />
        </PopoverTrigger>
        <TooltipContent>{SIDE_CHAT_COPY.closedSideChats}</TooltipContent>
      </Tooltip>
      <PopoverContent
        align="end"
        className="max-h-(--available-height) w-92 max-w-[calc(100vw-2rem)] gap-0 overflow-hidden p-0"
        data-testid="side-chat-closed-popover"
      >
        <div className="border-b border-line-soft px-3.5 py-2.5">
          <PopoverTitle className="text-small-body font-medium text-fg-strong">
            {SIDE_CHAT_COPY.closedSideChats}
          </PopoverTitle>
        </div>
        {closed.length === 0 ? (
          <p className="px-3 py-5 text-center text-small-body text-muted-foreground">
            {SIDE_CHAT_COPY.noClosedSideChats}
          </p>
        ) : (
          <ul className="max-h-80 min-h-0 overflow-y-auto overscroll-contain p-1.5">
            {closed.map(side => (
              <ClosedRow
                key={side.id}
                onDelete={() => {
                  onOpenChange(false);
                  onDelete(side.id);
                }}
                onReopen={() => onReopen(side.id)}
                readOnly={readOnly}
                side={side}
              />
            ))}
          </ul>
        )}
      </PopoverContent>
    </Popover>
  );
}
