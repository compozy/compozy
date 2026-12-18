import { ChevronDown, FilePenLine, Plus } from "@compozy/ui/icons";
import { useRef } from "react";

import {
  Button,
  Command,
  CommandEmpty,
  CommandInput,
  CommandItem,
  CommandList,
  Popover,
  PopoverContent,
  PopoverTrigger,
  StateGlyph,
} from "@compozy/ui";

import { agentDisplayLabel } from "./fixtures";
import type { SideChatWorkspace } from "./hooks/use-side-chat-workspace";
import { resolveSideTabSignal, type SideChatV2Item, type SideDraftTab } from "./types";

function draftTitle(draft: SideDraftTab) {
  return draft.text.replace(/^>\s*/gm, "").trim() || "New side chat";
}

function TabSignalMark({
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

function SideChatSwitcherTrigger({
  workspace,
  viewer,
}: {
  workspace: SideChatWorkspace;
  viewer: boolean;
}) {
  const { activeSide, activeDraft, seenRevisions } = workspace;
  const title = activeDraft ? draftTitle(activeDraft) : (activeSide?.name ?? "Side chats");

  return (
    <PopoverTrigger
      render={
        <Button
          aria-label={`All open side chats · ${title}`}
          aria-keyshortcuts={activeSide && !viewer ? "F2" : undefined}
          className="min-w-0 max-w-full shrink gap-2 px-1.5 text-fg-strong data-[popup-open]:bg-selected"
          data-testid="side-chat-overflow-trigger"
          onDoubleClick={() => {
            if (viewer || !activeSide) return;
            workspace.setSwitcherOpen(false);
            workspace.setRenamingSideId(activeSide.id);
          }}
          size="sm"
          type="button"
          variant="quiet"
        />
      }
    >
      {activeSide ? (
        <TabSignalMark
          side={activeSide}
          seenRevision={seenRevisions[activeSide.id] ?? 0}
          isActive
        />
      ) : null}
      <span className="min-w-0 truncate text-body font-medium text-fg-strong" title={title}>
        {title}
      </span>
      {activeDraft ? (
        <span className="shrink-0 text-micro font-normal text-subtle">Draft</span>
      ) : null}
      <ChevronDown aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
    </PopoverTrigger>
  );
}

function SideChatSwitcherList({ workspace }: { workspace: SideChatWorkspace }) {
  const { activeSide, activeDraft, seenRevisions, draftTabs, openSides, setSwitcherOpen } =
    workspace;
  return (
    <CommandList className="min-h-0 max-h-80">
      <CommandEmpty>No matching side chats.</CommandEmpty>
      {draftTabs.map(draft => {
        const title = draftTitle(draft);
        const agent = agentDisplayLabel(draft.agentName);
        return (
          <CommandItem
            className="min-h-10 gap-2.5"
            data-checked={activeDraft?.id === draft.id}
            key={draft.id}
            keywords={[title, agent, "Draft"]}
            onSelect={() => {
              workspace.selectDraft(draft.id);
              setSwitcherOpen(false);
            }}
            value={draft.id}
          >
            <FilePenLine aria-hidden="true" className="size-3.5 text-subtle" />
            <span className="min-w-0 flex-1 truncate">{title}</span>
            <span className="shrink-0 text-micro text-subtle">Draft · {agent}</span>
          </CommandItem>
        );
      })}
      {openSides.map(side => {
        const selected = activeSide?.id === side.id;
        const agent = agentDisplayLabel(side.agent_name);
        return (
          <CommandItem
            className="min-h-10 gap-2.5"
            data-checked={selected}
            key={side.id}
            keywords={[side.name, agent]}
            onSelect={() => {
              workspace.selectSide(side.id);
              setSwitcherOpen(false);
            }}
            value={side.id}
          >
            <span className="grid size-3.5 shrink-0 place-items-center">
              <TabSignalMark
                side={side}
                seenRevision={seenRevisions[side.id] ?? 0}
                isActive={selected}
              />
            </span>
            <span className="min-w-0 flex-1 truncate" title={side.name}>
              {side.name}
            </span>
            <span className="shrink-0 text-micro text-subtle">{agent}</span>
          </CommandItem>
        );
      })}
    </CommandList>
  );
}

export function SideChatSwitcher({
  workspace,
  viewer,
}: {
  workspace: SideChatWorkspace;
  viewer: boolean;
}) {
  const { openSides, draftTabs, activeSide, activeDraft, switcherOpen, setSwitcherOpen } =
    workspace;
  const showSearch = openSides.length + draftTabs.length > 6;
  const commandRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  return (
    <Popover open={switcherOpen} onOpenChange={setSwitcherOpen}>
      <SideChatSwitcherTrigger workspace={workspace} viewer={viewer} />
      <PopoverContent
        align="start"
        aria-label="Open side chats"
        className="max-h-(--available-height) w-96 max-w-[calc(100vw-2rem)] gap-0 overflow-hidden p-0"
        data-testid="side-chat-overflow-popover"
        initialFocus={showSearch ? inputRef : commandRef}
      >
        <Command
          className="min-h-0"
          defaultValue={activeSide?.id ?? activeDraft?.id}
          label="Open side chats"
          ref={commandRef}
          loop
        >
          {showSearch ? (
            <CommandInput
              aria-label="Filter open side chats"
              placeholder="Filter by title or agent…"
              ref={inputRef}
              variant="quiet"
            />
          ) : null}
          <SideChatSwitcherList workspace={workspace} />
        </Command>
        {!viewer ? (
          <div className="shrink-0 border-t border-line-soft p-1.5">
            <Button
              className="w-full justify-start"
              onClick={() => {
                setSwitcherOpen(false);
                workspace.openNewDraft();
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
