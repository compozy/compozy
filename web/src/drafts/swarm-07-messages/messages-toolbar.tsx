/**
 * Single-row toolbar for S8 Messages (40 px height).
 * Default row: horizontally scrollable member chips with a right-edge fade on the left;
 * filter dropdown button (kinds and "Mentions me", showing the active filter) and a search
 * icon button on the right. Expanding search replaces the row in place with no second row.
 */
import "../swarm-shared/swarm.css";

import { Check, Filter, Search, X } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  SearchInput,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
} from "@compozy/ui";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import type { MessagesKindFilter } from "../swarm-shared/hooks/use-messages-feed-state";
import type { SwarmMember } from "../swarm-shared/model";

export interface MessagesToolbarProps {
  members: readonly SwarmMember[];
  focusedMember: string | null;
  focusedMatchCount: number;
  kindFilter: MessagesKindFilter;
  searchQuery: string;
  matchCount: number;
  onSelectMember: (name: string | null) => void;
  onSelectKind: (kind: MessagesKindFilter) => void;
  onSearchChange: (next: string) => void;
}

const KIND_OPTIONS: readonly { id: MessagesKindFilter; label: string }[] = [
  { id: "all", label: "All messages" },
  { id: "mentions_me", label: "Mentions me" },
  { id: "blocked", label: "Blocked" },
  { id: "done", label: "Done" },
  { id: "error", label: "Errors" },
];

interface StripMember {
  id: string;
  name: string;
}

/** Lead first, then up to seven members; a focused member outside that set slots in after lead. */
function memberStripFor(
  members: readonly SwarmMember[],
  focusedMember: string | null
): readonly StripMember[] {
  const lead: StripMember = { id: "lead", name: "lead" };
  const rest = members.slice(0, 7).map(member => ({ id: member.id, name: member.name }));
  const strip = [lead, ...rest];
  if (!focusedMember || strip.some(item => item.name === focusedMember)) return strip;
  return [lead, { id: `focus-${focusedMember}`, name: focusedMember }, ...rest];
}

function MessagesSearchRow({
  searchQuery,
  matchCount,
  onSearchChange,
  onClose,
}: {
  searchQuery: string;
  matchCount: number;
  onSearchChange: (next: string) => void;
  onClose: () => void;
}) {
  return (
    <div
      className="flex h-10 shrink-0 items-center gap-2 border-b border-line bg-canvas px-3"
      data-mode="search"
      data-slot="swarm-messages-toolbar"
    >
      <SearchInput
        aria-label="Search messages"
        autoFocus
        containerClassName="min-w-0 flex-1"
        data-testid="messages-search-input"
        onChange={onSearchChange}
        placeholder="Search messages…"
        value={searchQuery}
      />
      {searchQuery.trim().length > 0 ? (
        <span
          className="shrink-0 text-micro text-subtle tabular-nums"
          data-testid="messages-search-count"
        >
          {matchCount === 1 ? "1 match" : `${matchCount} matches`}
        </span>
      ) : null}
      <Button
        aria-label="Close search"
        data-testid="messages-search-close"
        onClick={onClose}
        size="icon-xs"
        type="button"
        variant="quiet"
      >
        <X aria-hidden="true" className="size-3.5" />
      </Button>
    </div>
  );
}

function MemberFilterStrip({
  members,
  focusedMember,
  focusedMatchCount,
  everyoneSelected,
  onSelectEveryone,
  onSelectMember,
}: {
  members: readonly SwarmMember[];
  focusedMember: string | null;
  focusedMatchCount: number;
  everyoneSelected: boolean;
  onSelectEveryone: () => void;
  onSelectMember: (name: string) => void;
}) {
  return (
    <div className="swarm-edge-mask-right flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto pr-5 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
      <button
        aria-pressed={everyoneSelected}
        className={cn(
          "inline-flex h-6 shrink-0 items-center rounded-pill border px-2 text-micro font-medium outline-none transition-colors focus-visible:shadow-focus-ring",
          everyoneSelected
            ? "border-line-strong bg-selected text-fg-strong"
            : "border-transparent bg-surface-2 text-muted-foreground hover:text-fg"
        )}
        data-testid="filter-member-all"
        onClick={onSelectEveryone}
        type="button"
      >
        Everyone
      </button>
      {memberStripFor(members, focusedMember).map(member => {
        const active = focusedMember === member.name;
        return (
          <button
            aria-pressed={active}
            className={cn(
              "inline-flex h-6 max-w-40 shrink-0 items-center gap-1.5 rounded-pill border px-1.5 pr-2 text-micro font-medium outline-none transition-colors focus-visible:shadow-focus-ring",
              active
                ? "border-line-strong bg-selected text-fg-strong"
                : "border-transparent bg-surface-2/80 text-muted-foreground hover:bg-surface-2 hover:text-fg"
            )}
            data-testid={`filter-member-${member.name}`}
            key={member.id}
            onClick={() => onSelectMember(member.name)}
            title={member.name}
            type="button"
          >
            <AgentAvatar
              appearance={{ avatar: "generated", seed: member.name }}
              label={member.name}
              quietIdle
              size={16}
              still
            />
            <span className="truncate">{member.name}</span>
            {active ? (
              <span className="shrink-0 text-subtle tabular-nums">{focusedMatchCount}</span>
            ) : null}
          </button>
        );
      })}
    </div>
  );
}

/** Kind filter dropdown; the trigger shows the active kind and its match count. */
function KindFilterMenu({
  kindFilter,
  matchCount,
  onSelectKind,
}: {
  kindFilter: MessagesKindFilter;
  matchCount: number;
  onSelectKind: (kind: MessagesKindFilter) => void;
}) {
  const filtered = kindFilter !== "all";
  const activeLabel = KIND_OPTIONS.find(option => option.id === kindFilter)?.label;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label={
              filtered ? `Filter: ${activeLabel ?? kindFilter}` : "Filter messages by kind"
            }
            className={cn(filtered && "bg-selected text-fg-strong")}
            data-testid="messages-kind-filter-trigger"
            size={filtered ? "xs" : "icon-xs"}
            type="button"
            variant="quiet"
          />
        }
      >
        <Filter aria-hidden="true" className="size-3.5" />
        {filtered ? (
          <span className="inline-flex items-center gap-1">
            <span>{activeLabel}</span>
            <span className="text-subtle tabular-nums">{matchCount}</span>
          </span>
        ) : null}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-40">
        {KIND_OPTIONS.map(option => (
          <DropdownMenuItem
            data-testid={`filter-kind-${option.id}`}
            key={option.id}
            onClick={() => onSelectKind(option.id)}
          >
            <span className="flex-1">{option.label}</span>
            {kindFilter === option.id ? (
              <Check aria-hidden="true" className="size-3.5 text-fg-strong" />
            ) : null}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export function MessagesToolbar({
  members,
  focusedMember,
  focusedMatchCount,
  kindFilter,
  searchQuery,
  matchCount,
  onSelectMember,
  onSelectKind,
  onSearchChange,
}: MessagesToolbarProps) {
  const [searchOpen, setSearchOpen] = useState(searchQuery.length > 0);

  if (searchOpen || searchQuery.length > 0) {
    return (
      <MessagesSearchRow
        matchCount={matchCount}
        onClose={() => {
          onSearchChange("");
          setSearchOpen(false);
        }}
        onSearchChange={onSearchChange}
        searchQuery={searchQuery}
      />
    );
  }

  return (
    <div
      className="flex h-10 shrink-0 items-center gap-2 border-b border-line bg-canvas px-3"
      data-mode="filters"
      data-slot="swarm-messages-toolbar"
    >
      <MemberFilterStrip
        everyoneSelected={focusedMember === null && kindFilter === "all"}
        focusedMatchCount={focusedMatchCount}
        focusedMember={focusedMember}
        members={members}
        onSelectEveryone={() => {
          onSelectMember(null);
          onSelectKind("all");
        }}
        onSelectMember={onSelectMember}
      />

      <div className="flex shrink-0 items-center gap-1">
        <KindFilterMenu
          kindFilter={kindFilter}
          matchCount={matchCount}
          onSelectKind={onSelectKind}
        />
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                aria-label="Search messages"
                data-testid="messages-search-open"
                onClick={() => setSearchOpen(true)}
                size="icon-xs"
                type="button"
                variant="quiet"
              />
            }
          >
            <Search aria-hidden="true" className="size-3.5" />
          </TooltipTrigger>
          <TooltipContent>Search messages</TooltipContent>
        </Tooltip>
      </div>
    </div>
  );
}
