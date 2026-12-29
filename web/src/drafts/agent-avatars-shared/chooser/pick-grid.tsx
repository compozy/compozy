/** The grid of the picks of one step. The arrows move the focus, as in one control. */
import { cn } from "@compozy/ui";
import type { KeyboardEvent, ReactNode } from "react";

import { CELL, CELL_ON } from "./cell";

export interface Pick {
  id: string;
  name: string;
  picture: ReactNode;
}

function columnsOf(grid: HTMLElement): number {
  return getComputedStyle(grid).gridTemplateColumns.split(" ").length;
}

function move(event: KeyboardEvent<HTMLDivElement>) {
  const grid = event.currentTarget;
  const cells = [...grid.querySelectorAll<HTMLElement>("button")];
  const at = cells.indexOf(document.activeElement as HTMLElement);
  const steps: Record<string, number> = {
    ArrowRight: 1,
    ArrowLeft: -1,
    ArrowDown: columnsOf(grid),
    ArrowUp: -columnsOf(grid),
  };
  const step = steps[event.key];
  if (at < 0 || step === undefined) return;
  event.preventDefault();
  cells[at + step]?.focus();
}

export function PickGrid({
  label,
  picks,
  selected,
  onPick,
  onHover,
  className,
  cellClassName,
}: {
  label: string;
  picks: readonly Pick[];
  selected: string | null;
  onPick: (id: string) => void;
  /** The pick below the pointer or with the focus. `null` when none is. */
  onHover?: (id: string | null) => void;
  /** The columns. */
  className: string;
  /** The height. */
  cellClassName: string;
}) {
  const start = picks.some(pick => pick.id === selected) ? selected : picks[0]?.id;
  return (
    <div
      aria-label={label}
      className={cn("grid gap-1", className)}
      onKeyDown={move}
      onPointerLeave={() => onHover?.(null)}
      role="group"
    >
      {picks.map(pick => (
        <button
          aria-label={pick.name}
          aria-pressed={pick.id === selected}
          className={cn(
            CELL,
            "hover:-translate-y-0.5",
            cellClassName,
            pick.id === selected && CELL_ON
          )}
          key={pick.id}
          onBlur={() => onHover?.(null)}
          onClick={() => onPick(pick.id)}
          onFocus={() => onHover?.(pick.id)}
          onPointerEnter={() => onHover?.(pick.id)}
          tabIndex={pick.id === start ? 0 : -1}
          type="button"
        >
          {pick.picture}
        </button>
      ))}
    </div>
  );
}
