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
  const showingSearch = searchOpen || searchQuery.length > 0;
  const activeKind = KIND_OPTIONS.find(option => option.id === kindFilter);
  const everyoneSelected = focusedMember === null && kindFilter === "all";
  const baseStrip = [
    { id: "lead", name: "lead" },
    ...members.slice(0, 7).map(member => ({ id: member.id, name: member.name })),
  ];
  const memberStrip =
    focusedMember && !baseStrip.some(item => item.name === focusedMember)
      ? [baseStrip[0]!, { id: `focus-${focusedMember}`, name: focusedMember }, ...baseStrip.slice(1)]
      : baseStrip;

  const handleCloseSearch = () => {
    onSearchChange("");
    setSearchOpen(false);
  };

  if (showingSearch) {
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
          onClick={handleCloseSearch}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" className="size-3.5" />
        </Button>
      </div>
    );
  }

  return (
    <div
      className="flex h-10 shrink-0 items-center gap-2 border-b border-line bg-canvas px-3"
      data-mode="filters"
      data-slot="swarm-messages-toolbar"
    >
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
          onClick={() => {
            onSelectMember(null);
            onSelectKind("all");
          }}
          type="button"
        >
          Everyone
        </button>
        {memberStrip.map(member => {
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

      <div className="flex shrink-0 items-center gap-1">
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button
                aria-label={
                  kindFilter === "all"
                    ? "Filter messages by kind"
                    : `Filter: ${activeKind?.label ?? kindFilter}`
                }
                className={cn(kindFilter !== "all" && "bg-selected text-fg-strong")}
                data-testid="messages-kind-filter-trigger"
                size={kindFilter === "all" ? "icon-xs" : "xs"}
                type="button"
                variant="quiet"
              />
            }
          >
            <Filter aria-hidden="true" className="size-3.5" />
            {kindFilter !== "all" ? (
              <span className="inline-flex items-center gap-1">
                <span>{activeKind?.label}</span>
                <span className="text-subtle tabular-nums">{matchCount}</span>
              </span>
            ) : null}
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="min-w-40">
            {KIND_OPTIONS.map(option => {
              const active = kindFilter === option.id;
              return (
                <DropdownMenuItem
                  data-testid={`filter-kind-${option.id}`}
                  key={option.id}
                  onClick={() => onSelectKind(option.id)}
                >
                  <span className="flex-1">{option.label}</span>
                  {active ? <Check aria-hidden="true" className="size-3.5 text-fg-strong" /> : null}
                </DropdownMenuItem>
              );
            })}
          </DropdownMenuContent>
        </DropdownMenu>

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
