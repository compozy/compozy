import * as m from "@compozy/i18n/messages/session_moves";
import { useLocale } from "@compozy/i18n/react";
import { ChevronRight } from "@compozy/ui/icons";
import { useState } from "react";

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
  foldSearchText,
  searchTextIncludes,
  StatusDot,
} from "@compozy/ui";

import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";
import { ComputerStatusChip } from "@/systems/computers/components/computer-status-chip";

import { moveTargetProjectLabel, type SessionMoveTargetRow } from "../lib/session-move-view";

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

export function UnavailableMoveTarget({ target }: { target: SessionMoveTargetRow }) {
  const locale = useLocale();

  return (
    <div
      aria-disabled="true"
      className="flex min-h-10 min-w-0 items-center gap-2.5 rounded-md px-2.5 py-1.5"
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
          <span className="min-w-0 wrap-anywhere text-small-body font-medium text-fg">
            {target.name}
          </span>
          {target.isThisComputer ? (
            <span className="shrink-0 text-micro text-subtle">
              {m.session_moves_this_computer({}, { locale })}
            </span>
          ) : null}
        </div>
        {target.refusal ? (
          <span className="wrap-anywhere text-micro whitespace-normal text-muted-foreground">
            {target.refusal}
          </span>
        ) : null}
      </div>
      <ComputerStatusChip className="shrink-0" status={target.status} />
    </div>
  );
}

/**
 * Scalable computer picker for the move dialog: a compact `CommandSelect` trigger that opens a
 * searchable list with eligible computers first and unavailable ones grouped and collapsed with
 * their refusal reason displayed inline. Scales cleanly from 2 to 10+ linked computers.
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
  const locale = useLocale();

  const [open, setOpen] = useState(defaultOpen);
  const [query, setQuery] = useState("");
  const [unavailableOpen, setUnavailableOpen] = useState(defaultUnavailableOpen);

  const selected = targets.find(row => row.computerId === selectedId) ?? null;
  const eligible = targets.filter(row => row.refusal === null);
  const unavailable = targets.filter(row => row.refusal !== null);

  const normalizedQuery = foldSearchText(query.trim());
  const filteredUnavailable = normalizedQuery
    ? unavailable.filter(row =>
        searchTextIncludes(`${row.name} ${row.status} ${row.refusal ?? ""}`, normalizedQuery)
      )
    : unavailable;

  const showUnavailable =
    unavailableOpen || (normalizedQuery.length > 0 && filteredUnavailable.length > 0);

  const handleOpenChange = (next: boolean) => {
    setOpen(next);
    if (!next) setQuery("");
  };

  return (
    <CommandSelect onOpenChange={handleOpenChange} open={open}>
      <CommandSelectTrigger
        aria-expanded={open}
        aria-haspopup="listbox"
        aria-label={
          selected
            ? m.session_moves_destination_computer_name({ name: selected.name }, { locale })
            : m.session_moves_choose_destination_computer({}, { locale })
        }
        className={cn("h-input min-w-0 flex-1 bg-canvas px-3", className)}
        data-testid="session-move-target-picker"
        disabled={disabled}
        selected={selected !== null}
      >
        <MoveTargetPickerLabel selected={selected} />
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
          targets.length > 5
            ? m.session_moves_search_length_computers({ length: targets.length }, { locale })
            : m.session_moves_search_computers({}, { locale })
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
          <CommandEmpty>{m.session_moves_no_matching_computer({}, { locale })}</CommandEmpty>

          <AvailableMoveTargets
            onSelect={computerId => {
              onSelect(computerId);
              handleOpenChange(false);
            }}
            rows={eligible}
            selectedId={selectedId}
          />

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
                  <span>
                    {m.session_moves_unavailable_2({}, { locale })}
                    {filteredUnavailable.length})
                  </span>
                </CollapsibleTrigger>
                <CollapsibleContent className="flex flex-col gap-0.5 pt-0.5">
                  {filteredUnavailable.map(target => (
                    <UnavailableMoveTarget key={target.computerId} target={target} />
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

function MoveTargetPickerLabel({ selected }: { selected: SessionMoveTargetRow | null }) {
  const locale = useLocale();

  return selected ? (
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
        <span className="shrink-0 text-micro text-subtle">
          {m.session_moves_this_computer({}, { locale })}
        </span>
      ) : null}
      <StatusDot className="ms-auto shrink-0" size="sm" tone="success" />
    </span>
  ) : (
    <span className="truncate text-small-body text-subtle">
      {m.session_moves_choose_computer({}, { locale })}
    </span>
  );
}

function AvailableMoveTargets({
  rows,
  selectedId,
  onSelect,
}: {
  rows: readonly SessionMoveTargetRow[];
  selectedId: string | null;
  onSelect: (computerId: string) => void;
}) {
  const locale = useLocale();

  if (!rows.length) return null;
  return (
    <CommandSelectGroup
      heading={
        rows.length > 1
          ? m.session_moves_available_length({ length: rows.length }, { locale })
          : m.session_moves_available({}, { locale })
      }
    >
      {rows.map(target => {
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
                <span className="min-w-0 wrap-anywhere text-small-body whitespace-normal text-fg">
                  {target.name}
                </span>
                {target.isThisComputer ? (
                  <span className="shrink-0 text-micro font-normal text-subtle">
                    {m.session_moves_this_computer({}, { locale })}
                  </span>
                ) : null}
              </span>
              {target.projectPath === undefined ? null : (
                <span className="wrap-anywhere font-mono text-mono-id font-normal whitespace-normal text-subtle">
                  {moveTargetProjectLabel(target, locale)}
                </span>
              )}
            </span>
            <StatusDot className="shrink-0" size="sm" tone="success" />
          </CommandItem>
        );
      })}
    </CommandSelectGroup>
  );
}
