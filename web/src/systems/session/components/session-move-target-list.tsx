import * as m from "@compozy/i18n/messages/session_moves";
import { useLocale } from "@compozy/i18n/react";
import { ChevronRight } from "@compozy/ui/icons";
import { useState } from "react";

import {
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  foldSearchText,
  searchTextIncludes,
  RadioGroup,
  RadioGroupItem,
  SearchInput,
  StatusDot,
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
function orderSessionMoveTargets(targets: readonly SessionMoveTargetRow[]): SessionMoveTargetRow[] {
  return [...targets].sort((a, b) => Number(a.refusal !== null) - Number(b.refusal !== null));
}

function UnavailableFlatRow({ target }: { target: SessionMoveTargetRow }) {
  return (
    <div
      aria-disabled="true"
      className="flex min-h-9 min-w-0 items-center gap-2.5 px-3 py-2"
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
      <span className="flex min-w-0 flex-1 flex-col gap-0.5 wrap-anywhere text-small-body text-muted-foreground">
        {target.name}
        {target.refusal ? <span className="text-micro text-subtle">{target.refusal}</span> : null}
      </span>
      <ComputerStatusChip className="shrink-0" status={target.status} />
    </div>
  );
}

function EligibleRow({
  target,
  selected,
  disabled,
}: {
  target: SessionMoveTargetRow;
  selected: boolean;
  disabled: boolean;
}) {
  const locale = useLocale();

  const id = `session-move-target-radio-${target.computerId}`;
  return (
    <label
      className={cn(
        "flex min-h-10 w-full min-w-0 items-center gap-2.5 px-3 py-2 transition-colors duration-fast",
        disabled ? "cursor-default opacity-70" : "cursor-pointer",
        selected ? "bg-selected" : !disabled && "hover:bg-surface-2"
      )}
      data-selected={selected ? "true" : undefined}
      htmlFor={id}
    >
      <RadioGroupItem
        aria-label={target.name}
        data-testid={`session-move-target-${target.computerId}`}
        id={id}
        value={target.computerId}
      />
      <ComputerPlatformIcon
        className="size-3.5 shrink-0"
        iconKind={target.iconKind}
        platform={target.platform}
        size="sm"
        tone="muted"
      />
      <span className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-2 gap-y-0.5">
        <span className="min-w-0 wrap-anywhere text-small-body font-medium text-fg">
          {target.name}
        </span>
        {target.isThisComputer ? (
          <span className="shrink-0 text-micro text-subtle">
            {m.session_moves_this_computer({}, { locale })}
          </span>
        ) : null}
        <span className="min-w-0 flex-[1_1_9rem] wrap-anywhere font-mono text-mono-id text-subtle">
          {target.projectPath ?? m.session_moves_no_project_yet({}, { locale })}
        </span>
      </span>
      <StatusDot className="shrink-0" size="sm" tone="success" />
    </label>
  );
}

/**
 * Flush single-container radio list of target computers for the agent move card (`_uiux.md` S6).
 * It composes `RadioGroup` for selection, focus and arrow keys, and `SearchInput` above four
 * devices. The rows are the domain part: flat rows separated by hairlines (never card-in-card),
 * and unavailable computers collapsed by default with their reason in the expanded list.
 */
export function SessionMoveTargetList({
  targets,
  selectedId,
  onSelect,
  disabled = false,
  defaultUnavailableOpen = false,
  "aria-label": providedAriaLabel,
  className,
}: SessionMoveTargetListProps) {
  const locale = useLocale();
  const ariaLabel = providedAriaLabel ?? m.session_moves_computer({}, { locale });

  const [query, setQuery] = useState("");
  const [unavailableOpen, setUnavailableOpen] = useState(defaultUnavailableOpen);

  const ordered = orderSessionMoveTargets(targets);
  const eligible = ordered.filter(row => row.refusal === null);
  const unavailable = ordered.filter(row => row.refusal !== null);

  const normalizedQuery = foldSearchText(query.trim());
  const filteredEligible = normalizedQuery
    ? eligible.filter(row =>
        searchTextIncludes(`${row.name} ${row.projectPath ?? ""}`, normalizedQuery)
      )
    : eligible;
  const filteredUnavailable = normalizedQuery
    ? unavailable.filter(row =>
        searchTextIncludes(`${row.name} ${row.status} ${row.refusal ?? ""}`, normalizedQuery)
      )
    : unavailable;

  const showSearch = targets.length > 4;
  const showUnavailable =
    unavailableOpen || (normalizedQuery.length > 0 && filteredUnavailable.length > 0);

  return (
    <div
      className={cn("overflow-hidden rounded-md border border-line-soft bg-canvas/50", className)}
      data-testid="session-move-target-list"
    >
      {showSearch ? (
        <div className="border-b border-line-soft px-2 py-1.5">
          <SearchInput
            aria-label={m.session_moves_filter_computers({}, { locale })}
            containerClassName="w-full"
            disabled={disabled}
            onChange={setQuery}
            placeholder={m.session_moves_filter_length_computers(
              { length: targets.length },
              { locale }
            )}
            value={query}
          />
        </div>
      ) : null}

      <RadioGroup
        aria-label={ariaLabel}
        className="max-h-40 gap-0 divide-y divide-line-soft overflow-y-auto"
        disabled={disabled}
        onValueChange={value => onSelect(String(value))}
        value={selectedId ?? ""}
      >
        {filteredEligible.map(target => (
          <EligibleRow
            disabled={disabled}
            key={target.computerId}
            selected={target.computerId === selectedId}
            target={target}
          />
        ))}
        {filteredEligible.length === 0 ? (
          <p className="px-3 py-2.5 text-small-body text-muted-foreground">
            {m.session_moves_no_matching_computer({}, { locale })}
          </p>
        ) : null}
      </RadioGroup>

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
              {filteredUnavailable.length === 1
                ? m.session_moves_computer_unavailable({}, { locale })
                : m.session_moves_computers_unavailable({}, { locale })}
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
