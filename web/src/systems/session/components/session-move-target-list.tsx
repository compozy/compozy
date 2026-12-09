import { ChevronRight, Search } from "@compozy/ui/icons";
import { useMemo, useState, type KeyboardEvent } from "react";

import {
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  StatusDot,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";
import { ComputerStatusChip } from "@/systems/computers/components/computer-status-chip";

import type { SessionMoveTargetRow } from "../lib/session-move-view";

export interface SessionMoveTargetListProps {
  targets: readonly SessionMoveTargetRow[];
  selectedId: string | null;
  onSelect: (computerId: string) => void;
  /** Locks every row while a move starts. */
  disabled?: boolean;
  /** Expands unavailable computers by default (optional, collapsed at rest). */
  defaultUnavailableOpen?: boolean;
  "aria-label"?: string;
  className?: string;
}

/** Rows that can take the session come first; rows that cannot stay visible after them. */
export function orderSessionMoveTargets(
  targets: readonly SessionMoveTargetRow[]
): SessionMoveTargetRow[] {
  return [...targets].sort((a, b) => Number(a.refusal !== null) - Number(b.refusal !== null));
}

function UnavailableFlatRow({ target }: { target: SessionMoveTargetRow }) {
  const row = (
    <div
      aria-disabled="true"
      className="flex min-h-9 min-w-0 items-center gap-2.5 px-3 py-2 opacity-65"
      data-testid={`session-move-target-${target.computerId}`}
      data-unavailable="true"
    >
      <span aria-hidden="true" className="size-3.5 shrink-0" />
      <ComputerPlatformIcon
        className="size-3.5 shrink-0"
        iconKind={target.iconKind}
        platform={target.platform}
        size="sm"
        tone="muted"
      />
      <span className="min-w-0 flex-1 truncate text-small-body text-muted-foreground">
        {target.name}
      </span>
      <ComputerStatusChip className="shrink-0" status={target.status} />
    </div>
  );
  if (!target.refusal) return row;
  return (
    <Tooltip>
      <TooltipTrigger render={row} />
      <TooltipContent className="max-w-72" side="top">
        {target.refusal}
      </TooltipContent>
    </Tooltip>
  );
}

/**
 * Flush single-container radio list of target computers for the agent move card (`_uiux.md` S6):
 * flat rows separated by hairlines (never card-in-card), neutral selection with a clear radio
 * mark, optional search above four devices, and unavailable computers collapsed by default with
 * their reason on hover.
 */
export function SessionMoveTargetList({
  targets,
  selectedId,
  onSelect,
  disabled = false,
  defaultUnavailableOpen = false,
  "aria-label": ariaLabel = "Computer",
  className,
}: SessionMoveTargetListProps) {
  const [query, setQuery] = useState("");
  const [unavailableOpen, setUnavailableOpen] = useState(defaultUnavailableOpen);

  const ordered = useMemo(() => orderSessionMoveTargets(targets), [targets]);
  const eligible = useMemo(() => ordered.filter(row => row.refusal === null), [ordered]);
  const unavailable = useMemo(() => ordered.filter(row => row.refusal !== null), [ordered]);

  const normalizedQuery = query.trim().toLowerCase();
  const filteredEligible = useMemo(() => {
    if (!normalizedQuery) return eligible;
    return eligible.filter(row =>
      `${row.name} ${row.projectPath ?? ""}`.toLowerCase().includes(normalizedQuery)
    );
  }, [eligible, normalizedQuery]);
  const filteredUnavailable = useMemo(() => {
    if (!normalizedQuery) return unavailable;
    return unavailable.filter(row =>
      `${row.name} ${row.status} ${row.refusal ?? ""}`.toLowerCase().includes(normalizedQuery)
    );
  }, [unavailable, normalizedQuery]);

  const showSearch = targets.length > 4;
  const showUnavailable =
    unavailableOpen || (normalizedQuery.length > 0 && filteredUnavailable.length > 0);

  const handleKeyDown = (event: KeyboardEvent<HTMLButtonElement>, index: number) => {
    if (disabled || filteredEligible.length <= 1) return;
    if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
    event.preventDefault();
    const step = event.key === "ArrowDown" ? 1 : -1;
    const next = filteredEligible[(index + step + filteredEligible.length) % filteredEligible.length];
    if (next) onSelect(next.computerId);
  };

  return (
    <div
      className={cn(
        "overflow-hidden rounded-md border border-line-soft bg-canvas/50",
        className
      )}
      data-testid="session-move-target-list"
    >
      {showSearch ? (
        <div className="flex items-center gap-2 border-b border-line-soft px-3 py-1.5">
          <Search aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
          <input
            aria-label="Filter computers"
            className="w-full bg-transparent text-small-body text-fg outline-none placeholder:text-subtle"
            disabled={disabled}
            onChange={event => setQuery(event.target.value)}
            placeholder={`Filter ${targets.length} computers…`}
            type="text"
            value={query}
          />
        </div>
      ) : null}

      <div
        aria-label={ariaLabel}
        className="max-h-40 divide-y divide-line-soft overflow-y-auto"
        role="radiogroup"
      >
        {filteredEligible.map((target, index) => {
          const selected = target.computerId === selectedId;
          return (
            <button
              aria-checked={selected}
              className={cn(
                "flex min-h-10 w-full min-w-0 items-center gap-2.5 px-3 py-2 text-left transition-colors duration-fast",
                "focus-visible:shadow-focus-inset focus-visible:outline-none",
                disabled ? "cursor-default opacity-70" : "cursor-pointer",
                selected ? "bg-selected" : !disabled && "hover:bg-surface-2"
              )}
              data-selected={selected ? "true" : undefined}
              data-testid={`session-move-target-${target.computerId}`}
              disabled={disabled}
              key={target.computerId}
              onClick={() => onSelect(target.computerId)}
              onKeyDown={event => handleKeyDown(event, index)}
              role="radio"
              tabIndex={selected || (selectedId === null && index === 0) ? 0 : -1}
              type="button"
            >
              <span
                aria-hidden="true"
                className={cn(
                  "grid size-3.5 shrink-0 place-items-center rounded-full border transition-colors",
                  selected ? "border-fg bg-fg" : "border-line-strong bg-transparent"
                )}
              >
                {selected ? <span className="size-1.5 rounded-full bg-canvas" /> : null}
              </span>
              <ComputerPlatformIcon
                className="size-3.5 shrink-0"
                iconKind={target.iconKind}
                platform={target.platform}
                size="sm"
                tone="muted"
              />
              <span className="flex min-w-0 flex-1 items-baseline gap-2">
                <span className="shrink-0 text-small-body font-medium text-fg">{target.name}</span>
                {target.isThisComputer ? (
                  <span className="shrink-0 text-micro text-subtle">This computer</span>
                ) : null}
                <span className="min-w-0 flex-1 truncate font-mono text-mono-id text-subtle">
                  {target.projectPath ?? "No project yet"}
                </span>
              </span>
              <StatusDot className="shrink-0" size="sm" tone="success" />
            </button>
          );
        })}
        {filteredEligible.length === 0 ? (
          <p className="px-3 py-2.5 text-small-body text-muted-foreground">No matching computer.</p>
        ) : null}
      </div>

      {filteredUnavailable.length > 0 ? (
        <Collapsible
          className="border-t border-line-soft"
          onOpenChange={setUnavailableOpen}
          open={showUnavailable}
        >
          <CollapsibleTrigger
            className="flex w-full items-center gap-1.5 px-3 py-1.5 text-eyebrow text-muted-foreground transition-colors hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-inset focus-visible:outline-none"
            data-testid="session-move-unavailable-toggle"
            type="button"
          >
            <ChevronRight
              aria-hidden="true"
              className={cn(
                "size-3.5 shrink-0 text-subtle transition-transform duration-base",
                showUnavailable && "rotate-90"
              )}
            />
            <span>
              {filteredUnavailable.length}{" "}
              {filteredUnavailable.length === 1 ? "computer unavailable" : "computers unavailable"}
            </span>
          </CollapsibleTrigger>
          <CollapsibleContent className="divide-y divide-line-soft border-t border-line-soft">
            {filteredUnavailable.map(target => (
              <UnavailableFlatRow key={target.computerId} target={target} />
            ))}
          </CollapsibleContent>
        </Collapsible>
      ) : null}
    </div>
  );
}
