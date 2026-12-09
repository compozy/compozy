import { ChevronRight } from "@compozy/ui/icons";
import { useMemo, useState } from "react";

import {
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  CommandEmpty,
  CommandItem,
  CommandList,
  CommandSelect,
  CommandSelectGroup,
  CommandSelectShell,
  CommandSelectTrigger,
  CommandSeparator,
  StatusDot,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";
import { ComputerStatusChip } from "@/systems/computers/components/computer-status-chip";

import type { SessionMoveTargetRow } from "../lib/session-move-view";

export interface SessionMoveTargetPickerProps {
  targets: readonly SessionMoveTargetRow[];
  selectedId: string | null;
  onSelect: (computerId: string) => void;
  disabled?: boolean;
  /** Opens the picker popover at mount (gallery states that inspect the fleet). */
  defaultOpen?: boolean;
  /** Expands the unavailable group at mount when the picker opens. */
  defaultUnavailableOpen?: boolean;
  className?: string;
}

function UnavailableRow({ target }: { target: SessionMoveTargetRow }) {
  const row = (
    <div
      aria-disabled="true"
      className="flex min-h-10 min-w-0 items-center gap-2.5 rounded-md px-2.5 py-1.5 opacity-65 transition-opacity hover:opacity-90"
      data-testid={`session-move-target-${target.computerId}`}
      data-unavailable="true"
    >
      <ComputerPlatformIcon
        className="size-4 shrink-0"
        iconKind={target.iconKind}
        platform={target.platform}
        size="sm"
        tone="muted"
      />
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-small-body font-medium text-fg">{target.name}</span>
          {target.isThisComputer ? (
            <span className="shrink-0 text-micro text-subtle">This computer</span>
          ) : null}
        </div>
        {target.refusal ? (
          <span className="truncate text-micro text-muted-foreground">{target.refusal}</span>
        ) : null}
      </div>
      <ComputerStatusChip className="shrink-0" status={target.status} />
    </div>
  );

  if (!target.refusal) return row;
  return (
    <Tooltip>
      <TooltipTrigger render={row} />
      <TooltipContent className="max-w-72" side="left">
        {target.refusal}
      </TooltipContent>
    </Tooltip>
  );
}

/**
 * Scalable computer picker for the move dialog: a compact `CommandSelect` trigger that opens a
 * searchable list with eligible computers first and unavailable ones grouped and collapsed with
 * their short reason on hover. Scales cleanly from 2 to 10+ linked computers.
 */
export function SessionMoveTargetPicker({
  targets,
  selectedId,
  onSelect,
  disabled = false,
  defaultOpen = false,
  defaultUnavailableOpen = false,
  className,
}: SessionMoveTargetPickerProps) {
  const [open, setOpen] = useState(defaultOpen);
  const [query, setQuery] = useState("");
  const [unavailableOpen, setUnavailableOpen] = useState(defaultUnavailableOpen);

  const selected = targets.find(row => row.computerId === selectedId) ?? null;
  const eligible = useMemo(() => targets.filter(row => row.refusal === null), [targets]);
  const unavailable = useMemo(() => targets.filter(row => row.refusal !== null), [targets]);

  const normalizedQuery = query.trim().toLowerCase();
  const filteredUnavailable = useMemo(() => {
    if (!normalizedQuery) return unavailable;
    return unavailable.filter(row =>
      `${row.name} ${row.status} ${row.refusal ?? ""}`.toLowerCase().includes(normalizedQuery)
    );
  }, [unavailable, normalizedQuery]);

  const showUnavailable = unavailableOpen || (normalizedQuery.length > 0 && filteredUnavailable.length > 0);

  const handleOpenChange = (next: boolean) => {
    setOpen(next);
    if (!next) setQuery("");
  };

  return (
    <CommandSelect onOpenChange={handleOpenChange} open={open}>
      <CommandSelectTrigger
        aria-expanded={open}
        aria-haspopup="listbox"
        aria-label={selected ? `Destination computer: ${selected.name}` : "Choose destination computer"}
        className={cn("h-input min-w-0 flex-1 bg-canvas px-3", className)}
        data-testid="session-move-target-picker"
        disabled={disabled}
        selected={selected !== null}
      >
        {selected ? (
          <span className="flex min-w-0 flex-1 items-center gap-2 text-left">
            <ComputerPlatformIcon
              className="size-4 shrink-0"
              iconKind={selected.iconKind}
              platform={selected.platform}
              size="sm"
              tone="muted"
            />
            <span className="truncate font-medium text-fg">{selected.name}</span>
            {selected.isThisComputer ? (
              <span className="shrink-0 text-micro text-subtle">This computer</span>
            ) : null}
            <StatusDot className="ms-auto shrink-0" size="sm" tone="success" />
          </span>
        ) : (
          <span className="truncate text-small-body text-subtle">Choose computer…</span>
        )}
      </CommandSelectTrigger>

      <CommandSelectShell
        align="end"
        className={cn(
          "flex max-h-[min(22rem,calc(var(--available-height,22rem)-0.5rem))] w-[min(24rem,calc(100vw-2rem))] flex-col overflow-hidden border border-line-strong bg-popover p-0 shadow-overlay",
          defaultOpen && "opacity-100! animate-none! transition-none!"
        )}
        commandProps={{
          className: "flex max-h-full min-h-0 flex-1 flex-col overflow-hidden bg-popover p-0",
        }}
        initialFocus={defaultOpen ? false : undefined}
        inputPlaceholder={
          targets.length > 5 ? `Search ${targets.length} computers…` : "Search computers…"
        }
        inputProps={{
          value: query,
          onValueChange: setQuery,
          variant: "quiet",
          className: "border-b border-line-soft",
          "data-testid": "session-move-target-search",
        }}
        side="bottom"
      >
        <CommandList className="min-h-0 max-h-72 flex-1 overflow-y-auto p-1">
          <CommandEmpty>No matching computer.</CommandEmpty>

          {eligible.length > 0 ? (
            <CommandSelectGroup
              heading={
                eligible.length > 1 ? `Available (${eligible.length})` : "Available"
              }
            >
              {eligible.map(target => {
                const isSelected = target.computerId === selectedId;
                return (
                  <CommandItem
                    className={cn(
                      "min-h-10 items-center gap-2.5 px-2.5 py-2",
                      isSelected && "bg-selected font-medium data-selected:bg-selected"
                    )}
                    data-checked={isSelected ? "true" : "false"}
                    data-testid={`session-move-target-${target.computerId}`}
                    key={target.computerId}
                    onSelect={() => {
                      onSelect(target.computerId);
                      handleOpenChange(false);
                    }}
                    value={`${target.name} ${target.projectPath ?? "clone"}`}
                  >
                    <ComputerPlatformIcon
                      className="size-4 shrink-0"
                      iconKind={target.iconKind}
                      platform={target.platform}
                      size="sm"
                      tone="muted"
                    />
                    <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                      <span className="flex min-w-0 items-center gap-1.5">
                        <span className="truncate text-small-body text-fg">{target.name}</span>
                        {target.isThisComputer ? (
                          <span className="shrink-0 text-micro font-normal text-subtle">
                            This computer
                          </span>
                        ) : null}
                      </span>
                      <span className="truncate font-mono text-mono-id font-normal text-subtle">
                        {target.projectPath ?? "No project yet · clones from origin"}
                      </span>
                    </span>
                    <StatusDot className="shrink-0" size="sm" tone="success" />
                  </CommandItem>
                );
              })}
            </CommandSelectGroup>
          ) : null}

          {filteredUnavailable.length > 0 ? (
            <>
              {eligible.length > 0 ? <CommandSeparator className="my-1" /> : null}
              <Collapsible onOpenChange={setUnavailableOpen} open={showUnavailable}>
                <CollapsibleTrigger
                  className="flex w-full items-center gap-1.5 rounded-md px-2.5 py-1.5 text-eyebrow text-muted-foreground transition-colors hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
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
                  <span>Unavailable ({filteredUnavailable.length})</span>
                </CollapsibleTrigger>
                <CollapsibleContent className="flex flex-col gap-0.5 pt-0.5">
                  {filteredUnavailable.map(target => (
                    <UnavailableRow key={target.computerId} target={target} />
                  ))}
                </CollapsibleContent>
              </Collapsible>
            </>
          ) : null}
        </CommandList>
      </CommandSelectShell>
    </CommandSelect>
  );
}
