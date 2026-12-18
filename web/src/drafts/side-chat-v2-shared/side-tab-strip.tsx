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
  cn,
} from "@compozy/ui";

import { SessionSideMainStatus } from "@/systems/session/components/side-chat/session-side-main-status";
import { sideMainStatusOf, type SideMainStatusKind } from "@/systems/session/lib/session-side";

import { agentDisplayLabel } from "./fixtures";
import {
  ClosedSidesPopover,
  InlineTabRenameInput,
  SideTabOverflowMenu,
  TabSignalMark,
} from "./side-tab-popovers";
import {
  resolveSideTabSignal,
  type SideChatV2Item,
  type SideDraftTab,
  type SideTabSelection,
} from "./types";

function SidePersistedTabItem({
  side,
  isSelected,
  isRenaming,
  seenRevision,
  viewer,
  onSelect,
  onStartRename,
  onCommitRename,
  onCancelRename,
  onStop,
  onPromote,
  onClose,
  onDelete,
  onKeyDown,
}: {
  side: SideChatV2Item;
  isSelected: boolean;
  isRenaming: boolean;
  seenRevision: number;
  viewer: boolean;
  onSelect: () => void;
  onStartRename: () => void;
  onCommitRename: (nextTitle: string) => string | null;
  onCancelRename: () => void;
  onStop: () => void;
  onPromote: () => void;
  onClose: () => void;
  onDelete: () => void;
  onKeyDown: (event: React.KeyboardEvent) => void;
}) {
  const signal = resolveSideTabSignal(side, seenRevision, isSelected);
  const isLive = side.prompting || (side.subagent_summary?.live ?? 0) > 0;

  return (
    <div
      className={cn(
        "group/side-tab flex h-7 shrink-0 items-center gap-1 rounded-md pr-1 pl-2 text-small-body transition-colors",
        isSelected ? "bg-fg/12 text-fg-strong" : "text-fg-2 hover:bg-surface-2 hover:text-fg"
      )}
      data-selected={isSelected ? "true" : undefined}
      data-testid={`side-tab-${side.id}`}
    >
      {isRenaming ? (
        <InlineTabRenameInput
          initialValue={side.name}
          onCancel={onCancelRename}
          onCommit={onCommitRename}
        />
      ) : (
        <Tooltip>
          <TooltipTrigger
            render={
              <button
                aria-selected={isSelected}
                className="flex min-w-0 items-center gap-1.5 py-0.5 text-left outline-none focus-visible:underline"
                onClick={onSelect}
                onDoubleClick={() => {
                  if (!viewer) onStartRename();
                }}
                onKeyDown={onKeyDown}
                role="tab"
                tabIndex={isSelected ? 0 : -1}
                type="button"
              />
            }
          >
            <TabSignalMark isActive={isSelected} seenRevision={seenRevision} side={side} />
            <span className="max-w-[11rem] truncate font-medium">{side.name}</span>
          </TooltipTrigger>
          <TooltipContent>
            <span className="flex flex-col gap-0.5">
              <span className="font-medium">{side.name}</span>
              <span className="text-micro text-muted-foreground">
                {agentDisplayLabel(side.agent_name)} · {signal.label}
              </span>
            </span>
          </TooltipContent>
        </Tooltip>
      )}

      {!isRenaming && !viewer ? (
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button
                aria-label={`Actions for ${side.name}`}
                className="size-5 text-subtle opacity-70 hover:text-fg group-hover/side-tab:opacity-100"
                size="icon-xs"
                type="button"
                variant="quiet"
              />
            }
          >
            <Ellipsis aria-hidden="true" className="size-3" />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="w-48">
            <DropdownMenuItem onClick={onStartRename}>
              <Pencil aria-hidden="true" className="size-3.5" />
              Rename
            </DropdownMenuItem>
            {isLive ? (
              <DropdownMenuItem onClick={onStop}>
                <Square aria-hidden="true" className="size-3.5" />
                Stop
              </DropdownMenuItem>
            ) : null}
            <DropdownMenuItem onClick={onPromote}>
              <ArrowUpRight aria-hidden="true" className="size-3.5" />
              Promote to session
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem onClick={onClose}>
              <Archive aria-hidden="true" className="size-3.5" />
              Close
            </DropdownMenuItem>
            <DropdownMenuItem onClick={onDelete} variant="destructive">
              <Trash2 aria-hidden="true" className="size-3.5" />
              Delete
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      ) : null}
    </div>
  );
}

function SideDraftTabItem({
  draft,
  isSelected,
  canDiscard,
  onSelect,
  onDiscard,
  onKeyDown,
}: {
  draft: SideDraftTab;
  isSelected: boolean;
  canDiscard: boolean;
  onSelect: () => void;
  onDiscard: () => void;
  onKeyDown: (event: React.KeyboardEvent) => void;
}) {
  const label = draft.text.trim()
    ? draft.text.trim().replace(/^>\s*/gm, "").slice(0, 26)
    : "New side chat";

  return (
    <div
      className={cn(
        "flex h-7 shrink-0 items-center gap-1 rounded-md pr-1 pl-2.5 text-small-body transition-colors",
        isSelected ? "bg-fg/12 text-fg-strong" : "text-fg-2 hover:bg-surface-2 hover:text-fg"
      )}
      data-selected={isSelected ? "true" : undefined}
      data-testid={`side-draft-tab-${draft.id}`}
    >
      <button
        aria-selected={isSelected}
        className="flex min-w-0 items-center gap-1.5 text-left outline-none"
        onClick={onSelect}
        onKeyDown={onKeyDown}
        role="tab"
        tabIndex={isSelected ? 0 : -1}
        type="button"
      >
        <span className="max-w-[10rem] truncate font-medium">{label}</span>
        <span className="text-micro text-subtle">Draft</span>
      </button>
      {canDiscard ? (
        <Button
          aria-label="Discard draft"
          className="size-5 text-subtle hover:text-fg"
          onClick={onDiscard}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" className="size-3" />
        </Button>
      ) : null}
    </div>
  );
}

export interface SideTabStripProps {
  openSides: readonly SideChatV2Item[];
  closedSides: readonly SideChatV2Item[];
  draftTabs: readonly SideDraftTab[];
  selection: SideTabSelection | null;
  seenRevisions: Readonly<Record<string, number>>;
  mainStatusKind: SideMainStatusKind;
  renamingSideId: string | null;
  closedPopoverOpen: boolean;
  viewer?: boolean;
  onSelectSide: (sideId: string) => void;
  onSelectDraft: (draftId: string) => void;
  onNewDraft: () => void;
  onDiscardDraft: (draftId: string) => void;
  onStartRename: (sideId: string) => void;
  onCommitRename: (sideId: string, nextTitle: string) => string | null;
  onCancelRename: () => void;
  onStopSide: (sideId: string) => void;
  onCloseSide: (sideId: string) => void;
  onDeleteSide: (sideId: string) => void;
  onPromoteSide: (sideId: string) => void;
  onClosedPopoverOpenChange: (open: boolean) => void;
  onReopenClosedSide: (sideId: string) => void;
  onHide: () => void;
  onMainStatusActivate?: () => void;
}

/**
 * S1 Side panel tab strip & utility header:
 * - Row 1: always-visible `SessionSideMainStatus` chip, Closed popover trigger, and Hide button.
 * - Row 2: single-row scrollable `role="tablist"` with canonical `StateGlyph` priority, unread dot,
 *   inline rename (`F2` / double-click), per-tab `…` menu, `+` button, and overflow switcher.
 */
export function SideTabStrip({
  openSides,
  closedSides,
  draftTabs,
  selection,
  seenRevisions,
  mainStatusKind,
  renamingSideId,
  closedPopoverOpen,
  viewer = false,
  onSelectSide,
  onSelectDraft,
  onNewDraft,
  onDiscardDraft,
  onStartRename,
  onCommitRename,
  onCancelRename,
  onStopSide,
  onCloseSide,
  onDeleteSide,
  onPromoteSide,
  onClosedPopoverOpenChange,
  onReopenClosedSide,
  onHide,
  onMainStatusActivate,
}: SideTabStripProps) {
  const showOverflow = openSides.length + draftTabs.length >= 5;
  const allTabIds: { kind: "side" | "draft"; id: string }[] = [
    ...openSides.map(side => ({ kind: "side" as const, id: side.id })),
    ...draftTabs.map(draft => ({ kind: "draft" as const, id: draft.id })),
  ];

  const handleTabArrowKey = (
    event: React.KeyboardEvent,
    currentKind: "side" | "draft",
    currentId: string
  ) => {
    if (event.key === "F2" && currentKind === "side" && !viewer) {
      event.preventDefault();
      onStartRename(currentId);
      return;
    }
    if (event.key !== "ArrowRight" && event.key !== "ArrowLeft") return;
    event.preventDefault();
    const idx = allTabIds.findIndex(item => item.kind === currentKind && item.id === currentId);
    if (idx < 0 || allTabIds.length === 0) return;
    const step = event.key === "ArrowRight" ? 1 : -1;
    const target = allTabIds[(idx + step + allTabIds.length) % allTabIds.length];
    if (!target) return;
    if (target.kind === "side") onSelectSide(target.id);
    else onSelectDraft(target.id);
  };

  return (
    <header
      className="flex shrink-0 flex-col border-b border-line bg-canvas"
      data-testid="side-chat-v2-header"
    >
      <div className="flex items-center gap-2 border-b border-line-soft px-3 py-1.5">
        <SessionSideMainStatus
          onActivate={onMainStatusActivate}
          status={sideMainStatusOf(mainStatusKind)}
        />
        <div className="ml-auto flex shrink-0 items-center gap-1">
          <ClosedSidesPopover
            closedSides={closedSides}
            onDelete={onDeleteSide}
            onOpenChange={onClosedPopoverOpenChange}
            onReopen={onReopenClosedSide}
            open={closedPopoverOpen}
            viewer={viewer}
          />
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  aria-label="Hide side chats"
                  data-testid="side-chat-hide"
                  onClick={onHide}
                  size="icon-xs"
                  type="button"
                  variant="quiet"
                />
              }
            >
              <Minus aria-hidden="true" className="size-3.5" />
            </TooltipTrigger>
            <TooltipContent>Hide side chats · ⌘⌥S</TooltipContent>
          </Tooltip>
        </div>
      </div>

      <div className="flex items-center gap-1 px-2 py-1.5">
        <div
          aria-label="Open side chats"
          className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
          role="tablist"
        >
          {openSides.map(side => (
            <SidePersistedTabItem
              isRenaming={renamingSideId === side.id}
              isSelected={selection?.kind === "side" && selection.id === side.id}
              key={side.id}
              onCancelRename={onCancelRename}
              onClose={() => onCloseSide(side.id)}
              onCommitRename={nextTitle => onCommitRename(side.id, nextTitle)}
              onDelete={() => onDeleteSide(side.id)}
              onKeyDown={event => handleTabArrowKey(event, "side", side.id)}
              onPromote={() => onPromoteSide(side.id)}
              onSelect={() => onSelectSide(side.id)}
              onStartRename={() => onStartRename(side.id)}
              onStop={() => onStopSide(side.id)}
              seenRevision={seenRevisions[side.id] ?? 0}
              side={side}
              viewer={viewer}
            />
          ))}

          {draftTabs.map(draft => (
            <SideDraftTabItem
              canDiscard={openSides.length > 0 || draftTabs.length > 1}
              draft={draft}
              isSelected={selection?.kind === "draft" && selection.draftId === draft.id}
              key={draft.id}
              onDiscard={() => onDiscardDraft(draft.id)}
              onKeyDown={event => handleTabArrowKey(event, "draft", draft.id)}
              onSelect={() => onSelectDraft(draft.id)}
            />
          ))}
        </div>

        {!viewer ? (
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  aria-label="New side chat"
                  className="shrink-0"
                  data-testid="side-chat-new-tab"
                  onClick={onNewDraft}
                  size="icon-xs"
                  type="button"
                  variant="quiet"
                />
              }
            >
              <Plus aria-hidden="true" className="size-3.5" />
            </TooltipTrigger>
            <TooltipContent>New side chat</TooltipContent>
          </Tooltip>
        ) : null}

        {showOverflow ? (
          <SideTabOverflowMenu
            draftTabs={draftTabs}
            onNewDraft={onNewDraft}
            onSelectDraft={onSelectDraft}
            onSelectSide={onSelectSide}
            openSides={openSides}
            seenRevisions={seenRevisions}
            selection={selection}
          />
        ) : null}
      </div>
    </header>
  );
}
