import { Archive, RotateCcw, Trash2 } from "@compozy/ui/icons";
import { useEffect, useRef, useState } from "react";

import {
  Button,
  Input,
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import { agentDisplayLabel } from "./fixtures";
import type { SideChatV2Item } from "./types";

export function InlineTabRenameInput({
  initialValue,
  onCommit,
  onCancel,
}: {
  initialValue: string;
  onCommit: (nextTitle: string) => string | null;
  onCancel: () => void;
}) {
  const [value, setValue] = useState(() => initialValue);
  const [error, setError] = useState<string | null>(() => null);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    inputRef.current?.focus();
    inputRef.current?.select();
  }, []);

  const tryCommit = () => {
    const err = onCommit(value);
    if (err) {
      setError(err);
      return;
    }
    setError(null);
  };

  return (
    <div className="flex min-w-0 flex-1 items-center" data-testid="side-chat-inline-rename">
      <Input
        aria-invalid={error ? true : undefined}
        aria-label="Rename side chat"
        className="h-button-sm w-full px-2 text-small-body"
        onBlur={tryCommit}
        onChange={event => {
          setValue(event.target.value);
          if (error) setError(null);
        }}
        onKeyDown={event => {
          if (event.nativeEvent.isComposing) return;
          if (event.key === "Enter") {
            event.preventDefault();
            tryCommit();
          } else if (event.key === "Escape") {
            event.preventDefault();
            event.stopPropagation();
            onCancel();
          }
        }}
        ref={inputRef}
        value={value}
      />
      <Tooltip open={Boolean(error)}>
        <TooltipContent anchor={inputRef} role="alert" side="bottom" className="text-destructive">
          {error}
        </TooltipContent>
      </Tooltip>
    </div>
  );
}

export function ClosedSidesPopover({
  closedSides,
  open,
  viewer,
  onOpenChange,
  onReopen,
  onDelete,
}: {
  closedSides: readonly SideChatV2Item[];
  open: boolean;
  viewer?: boolean;
  onOpenChange: (open: boolean) => void;
  onReopen: (sideId: string) => void;
  onDelete: (sideId: string) => void;
}) {
  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <Tooltip>
        <PopoverTrigger
          render={
            <TooltipTrigger
              render={
                <Button
                  aria-label="Closed side chats"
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
        <TooltipContent>Closed side chats</TooltipContent>
      </Tooltip>
      <PopoverContent
        align="end"
        className="w-92 max-h-(--available-height) max-w-[calc(100vw-2rem)] gap-0 overflow-hidden p-0"
        data-testid="side-chat-closed-popover"
      >
        <div className="flex items-center justify-between border-b border-line-soft px-3.5 py-2.5">
          <PopoverTitle className="text-small-body font-medium text-fg-strong">
            Closed side chats
          </PopoverTitle>
        </div>
        <div className="min-h-0 max-h-80 overflow-y-auto overscroll-contain p-1.5">
          {closedSides.length === 0 ? (
            <p className="px-3 py-5 text-center text-small-body text-muted-foreground">
              No closed side chats yet.
            </p>
          ) : (
            closedSides.map(side => (
              <div
                className="flex items-center gap-2 rounded-md px-2.5 py-2 transition-colors hover:bg-surface-2"
                data-testid={`closed-side-row-${side.id}`}
                key={side.id}
              >
                <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <span className="truncate text-small-body font-medium text-fg">{side.name}</span>
                  <span className="text-micro text-subtle">
                    {agentDisplayLabel(side.agent_name)}
                    {side.owned_subagent_count > 0
                      ? ` · ${side.owned_subagent_count} ${side.owned_subagent_count === 1 ? "subagent" : "subagents"}`
                      : ""}
                  </span>
                </div>
                {!viewer ? (
                  <div className="flex shrink-0 items-center gap-1">
                    <Button
                      onClick={() => onReopen(side.id)}
                      size="xs"
                      type="button"
                      variant="secondary"
                    >
                      <RotateCcw aria-hidden="true" data-icon="inline-start" />
                      Reopen
                    </Button>
                    <Button
                      aria-label={`Delete ${side.name}`}
                      className="text-muted-foreground hover:text-destructive"
                      onClick={() => {
                        onOpenChange(false);
                        onDelete(side.id);
                      }}
                      size="icon-xs"
                      type="button"
                      variant="quiet"
                    >
                      <Trash2 aria-hidden="true" className="size-3.5" />
                    </Button>
                  </div>
                ) : null}
              </div>
            ))
          )}
        </div>
      </PopoverContent>
    </Popover>
  );
}
