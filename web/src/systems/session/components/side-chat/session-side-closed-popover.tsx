import { type Locale, getLocale } from "@compozy/i18n";
import * as sideMessages from "@compozy/i18n/messages/composer_states";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_side";
import {
  Button,
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
  SkeletonRegion,
  SkeletonRows,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { Archive, RotateCcw, Trash2 } from "@compozy/ui/icons";

import type { SessionSideItem } from "../../adapters/session-side-api";
import type { SessionSidesClosedStatus } from "../../hooks/use-session-sides";
import { sideChatTitle } from "../../lib/session-side";

function subagentCount(count: number, locale: Locale = getLocale()): string {
  if (count === 0) return "";
  return ` · ${count} ${count === 1 ? m.session_side_subagent_2({}, { locale }) : m.session_side_subagents_2({}, { locale })}`;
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
  const locale = useLocale();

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
          {subagentCount(side.owned_subagent_count, locale)}
        </span>
      </div>
      {readOnly ? null : (
        <div className="flex shrink-0 items-center gap-1">
          <Button onClick={onReopen} size="xs" type="button" variant="secondary">
            <RotateCcw aria-hidden="true" data-icon="inline-start" />
            {sideMessages.composer_states_side_reopen({}, { locale })}
          </Button>
          <Button
            aria-label={`${sideMessages.composer_states_delete({}, { locale })} ${title}`}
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

/** The list's read while it has no rows: loading, a failed read with Retry, or empty. */
function ClosedListNotice({
  status,
  onRetry,
}: {
  status: SessionSidesClosedStatus;
  onRetry: () => void;
}) {
  const locale = useLocale();

  if (status === "loading") {
    return (
      <SkeletonRegion className="p-3">
        <SkeletonRows count={2} rowClassName="py-1.5" />
      </SkeletonRegion>
    );
  }
  if (status === "error") {
    return (
      <div className="flex flex-col items-center gap-2 px-3 py-5" role="alert">
        <p className="text-small-body text-muted-foreground">
          {sideMessages.composer_states_side_list_failed({}, { locale })}
        </p>
        <Button onClick={onRetry} size="sm" type="button" variant="ghost">
          {sideMessages.composer_states_side_retry({}, { locale })}
        </Button>
      </div>
    );
  }
  return (
    <p className="px-3 py-5 text-center text-small-body text-muted-foreground">
      {sideMessages.composer_states_side_no_closed_side_chats({}, { locale })}
    </p>
  );
}

/**
 * Closed side chats (`_uiux.md` S4): an icon-only trigger without a label or count, and a list of
 * closed side chats with Reopen and Delete. The list reads `archived=true` only while open. A
 * failed read shows Retry, never the empty list.
 */
export function SessionSideClosedPopover({
  closed,
  status,
  open,
  readOnly,
  onOpenChange,
  onRetry,
  onReopen,
  onDelete,
}: {
  closed: readonly SessionSideItem[];
  status: SessionSidesClosedStatus;
  open: boolean;
  onRetry: () => void;
  readOnly: boolean;
  onOpenChange: (open: boolean) => void;
  onReopen: (id: string) => void;
  onDelete: (id: string) => void;
}) {
  const locale = useLocale();

  return (
    <Popover onOpenChange={onOpenChange} open={open}>
      <Tooltip>
        <PopoverTrigger
          render={
            <TooltipTrigger
              render={
                <Button
                  aria-label={sideMessages.composer_states_side_closed_side_chats({}, { locale })}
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
        <TooltipContent>
          {sideMessages.composer_states_side_closed_side_chats({}, { locale })}
        </TooltipContent>
      </Tooltip>
      <PopoverContent
        align="end"
        className="max-h-(--available-height) w-92 max-w-[calc(100vw-2rem)] gap-0 overflow-hidden p-0"
        data-testid="side-chat-closed-popover"
      >
        <div className="border-b border-line-soft px-3.5 py-2.5">
          <PopoverTitle className="text-small-body font-medium text-fg-strong">
            {sideMessages.composer_states_side_closed_side_chats({}, { locale })}
          </PopoverTitle>
        </div>
        {closed.length === 0 ? (
          <ClosedListNotice onRetry={onRetry} status={status} />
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
