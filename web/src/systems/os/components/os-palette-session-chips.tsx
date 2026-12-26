import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { Pill } from "@compozy/ui";

import { cn } from "@/lib/utils";
import { SessionArchivedToggle } from "@/systems/session";

import type {
  PaletteSessionFilter,
  PaletteSessionFilterCounts,
  PaletteSessionFilterId,
} from "../lib/palette-session-filters";

export interface OsPaletteSessionChipsProps {
  filterId: PaletteSessionFilterId;
  /** Browse offers populated states. Text search offers every state. */
  filters: readonly PaletteSessionFilter[];
  counts: Partial<PaletteSessionFilterCounts> | undefined;
  lowerBound?: boolean;
  onFilterChange: (filterId: PaletteSessionFilterId) => void;
  archived?: boolean;
  /** Absent while a search runs: it includes the archived sessions. */
  onArchivedChange?: (archived: boolean) => void;
}

/**
 * State filters and the archive switch for the Sessions view.
 *
 * Each filter is its own pill — a segmented track collapses five labels plus
 * counts into one run-on string.
 *
 * Breadth is not here: the view follows the topbar globe like every session
 * list (ADR-004).
 */
export function OsPaletteSessionChips({
  filterId,
  filters,
  counts,
  lowerBound,
  onFilterChange,
  archived = false,
  onArchivedChange,
}: OsPaletteSessionChipsProps) {
  const locale = useLocale();
  return (
    <div className="flex items-start gap-2 px-2 pt-3 pb-1" data-slot="os-palette-chips">
      <div
        role="group"
        aria-label={m.shell_session_state({}, { locale })}
        className="flex min-w-0 flex-1 flex-wrap gap-1"
      >
        {filters.map(filter => {
          const value = counts?.[filter.id];
          const count =
            value === undefined
              ? undefined
              : value.toLocaleString(locale) + (lowerBound ? "+" : "");
          const label = filter.label(locale);
          const active = filter.id === filterId;
          return (
            <Pill
              key={filter.id}
              size="md"
              tone="neutral"
              active={active}
              className={cn("text-small-body", active ? "text-fg" : "bg-transparent text-subtle")}
              data-testid={`os-palette-session-filter-${filter.id}`}
              render={<button type="button" />}
              aria-label={count === undefined ? label : `${label} ${count}`}
              aria-pressed={active}
              onClick={() => {
                if (active) return;
                onFilterChange(filter.id);
              }}
            >
              {label}
              <span className="tabular-nums text-subtle">{count}</span>
            </Pill>
          );
        })}
      </div>
      {onArchivedChange ? (
        // The toggle is taller than a pill. The margin keeps the row at the height of its pills.
        <div className="-my-0.5 flex shrink-0">
          <SessionArchivedToggle
            archived={archived}
            onArchivedChange={onArchivedChange}
            testId="os-palette-session-archived"
          />
        </div>
      ) : null}
    </div>
  );
}
