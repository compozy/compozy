/** The grid of the picks of one step. */
import { cn } from "@compozy/ui";
import { UserRound } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { ArrowGroup } from "./arrow-group";
import { CELL, CELL_ON, tabStop } from "./cell";

export interface LookPick {
  id: string;
  /** What a screen reader says, with the agents that also have it. */
  name: string;
  picture: ReactNode;
  /** Another agent has it. The mark is quiet, because it is not a stop. */
  used?: boolean;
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
  picks: readonly LookPick[];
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
    <ArrowGroup
      aria-label={label}
      className={cn("grid gap-1", className)}
      onPointerLeave={() => onHover?.(null)}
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
          tabIndex={tabStop(pick.id === start)}
          type="button"
        >
          {pick.picture}
          {pick.used ? (
            <UserRound
              aria-hidden="true"
              className="absolute top-1 right-1 size-3 text-subtle"
              data-slot="look-in-use"
            />
          ) : null}
        </button>
      ))}
    </ArrowGroup>
  );
}
