import { Archive, ChevronDown, Plus, RotateCcw, Trash2 } from "@compozy/ui/icons";
import { useEffect, useRef, useState } from "react";

import {
  Button,
  Input,
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
  SearchInput,
  StateGlyph,
  Tooltip,
  TooltipContent,
  cn,
} from "@compozy/ui";

import { agentDisplayLabel } from "./fixtures";
import {
  resolveSideTabSignal,
  type SideChatV2Item,
  type SideDraftTab,
  type SideTabSelection,
} from "./types";

export function TabSignalMark({
  side,
  seenRevision,
  isActive,
}: {
  side: SideChatV2Item;
  seenRevision: number;
  isActive: boolean;
}) {
  const signal = resolveSideTabSignal(side, seenRevision, isActive);
  if (signal.glyph) {
    return <StateGlyph label={signal.label} size="sm" state={signal.glyph} />;
  }
  if (signal.unreadDot) {
    return (
      <span
        aria-label="Unread reply"
        className="size-1.5 shrink-0 rounded-full bg-accent"
        role="img"
      />
    );
  }
  return null;
}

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
        className="h-7 w-full px-2 text-small-body"
        onBlur={tryCommit}
        onChange={event => {
          setValue(event.target.value);
          if (error) setError(null);
        }}
        onKeyDown={event => {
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

export function SideTabOverflowMenu({
  openSides,
  draftTabs,
  selection,
  seenRevisions,
  onSelectSide,
  onSelectDraft,
  onNewDraft,
}: {
  openSides: readonly SideChatV2Item[];
  draftTabs: readonly SideDraftTab[];
  selection: SideTabSelection | null;
  seenRevisions: Readonly<Record<string, number>>;
  onSelectSide: (id: string) => void;
  onSelectDraft: (draftId: string) => void;
  onNewDraft?: () => void;
}) {
  const [open, setOpen] = useState(() => false);
  const [query, setQuery] = useState(() => "");
  const normalized = query.trim().toLowerCase();
  const filteredDrafts = draftTabs.filter(
    draft =>
      (draft.text.trim() || "New side chat").toLowerCase().includes(normalized) ||
      agentDisplayLabel(draft.agentName).toLowerCase().includes(normalized)
  );
  const filteredSides = normalized
    ? openSides.filter(
        side =>
          side.name.toLowerCase().includes(normalized) ||
          agentDisplayLabel(side.agent_name).toLowerCase().includes(normalized)
      )
    : openSides;

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button
            aria-label={`All open side chats (${openSides.length + draftTabs.length})`}
            className="shrink-0 gap-1 px-2 text-fg-2 data-[popup-open]:bg-selected"
            data-testid="side-chat-overflow-trigger"
            size="sm"
            type="button"
            variant="quiet"
          />
        }
      >
        <span className="text-small-body font-medium tabular-nums">
          {openSides.length + draftTabs.length}
        </span>
        <ChevronDown aria-hidden="true" className="size-3.5 text-subtle" />
      </PopoverTrigger>
      <PopoverContent
        align="end"
        className="w-80 max-h-(--available-height) max-w-[calc(100vw-2rem)] gap-0 overflow-hidden p-0"
        data-testid="side-chat-overflow-popover"
      >
        <div className="border-b border-line-soft p-2">
          <SearchInput
            aria-label="Filter open side chats"
            onChange={setQuery}
            placeholder="Filter open side chats…"
            value={query}
          />
        </div>
        <div className="min-h-0 max-h-80 overflow-y-auto overscroll-contain p-1.5">
          {filteredDrafts.map(draft => {
            const selected = selection?.kind === "draft" && selection.draftId === draft.id;
            return (
              <button
                className={cn(
                  "flex min-h-10 w-full items-center gap-2.5 rounded-md px-2.5 py-2 text-left text-small-body transition-colors",
                  selected ? "bg-fg/12 text-fg-strong" : "text-fg hover:bg-surface-2"
                )}
                key={draft.id}
                onClick={() => {
                  onSelectDraft(draft.id);
                  setOpen(false);
                }}
                type="button"
              >
                <span className="min-w-0 flex-1 truncate italic">
                  {draft.text.trim() ? draft.text.trim() : "New side chat"}
                </span>
                <span className="shrink-0 text-micro text-subtle">Draft</span>
              </button>
            );
          })}
          {filteredSides.length === 0 && filteredDrafts.length === 0 ? (
            <p className="px-2.5 py-4 text-center text-small-body text-muted-foreground">
              No side chats match “{query}”.
            </p>
          ) : (
            filteredSides.map(side => {
              const selected = selection?.kind === "side" && selection.id === side.id;
              const signal = resolveSideTabSignal(side, seenRevisions[side.id] ?? 0, selected);
              return (
                <button
                  className={cn(
                    "flex min-h-10 w-full items-center gap-2.5 rounded-md px-2.5 py-2 text-left text-small-body transition-colors",
                    selected ? "bg-fg/12 text-fg-strong" : "text-fg hover:bg-surface-2"
                  )}
                  key={side.id}
                  onClick={() => {
                    onSelectSide(side.id);
                    setOpen(false);
                  }}
                  type="button"
                >
                  <TabSignalMark
                    isActive={selected}
                    seenRevision={seenRevisions[side.id] ?? 0}
                    side={side}
                  />
                  <span className="min-w-0 flex-1 truncate">{side.name}</span>
                  <span className="shrink-0 text-micro text-subtle">
                    {signal.kind !== "idle" ? signal.label : agentDisplayLabel(side.agent_name)}
                  </span>
                </button>
              );
            })
          )}
        </div>
        {onNewDraft ? (
          <div className="border-t border-line-soft p-1.5">
            <Button
              className="w-full justify-start"
              onClick={() => {
                onNewDraft();
                setOpen(false);
              }}
              size="sm"
              type="button"
              variant="ghost"
            >
              <Plus aria-hidden="true" data-icon="inline-start" />
              New side chat
            </Button>
          </div>
        ) : null}
      </PopoverContent>
    </Popover>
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
      <PopoverTrigger
        render={
          <Button
            aria-label={`Closed side chats (${closedSides.length})`}
            className="shrink-0 gap-1.5 px-2 text-muted-foreground hover:text-fg data-[popup-open]:bg-selected"
            data-testid="side-chat-closed-trigger"
            size="sm"
            type="button"
            variant="quiet"
          />
        }
      >
        <Archive aria-hidden="true" className="size-3.5" />
        <span>Closed</span>
        {closedSides.length > 0 ? (
          <span className="inline-flex h-4.5 min-w-4.5 items-center justify-center rounded-full bg-fg/8 px-1 text-micro font-medium text-fg-2 tabular-nums">
            {closedSides.length}
          </span>
        ) : null}
      </PopoverTrigger>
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
