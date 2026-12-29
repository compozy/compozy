/** Step 1 of a part: its groups, each with some of its pictures. */
import { cn } from "@compozy/ui";
import type { ReactNode } from "react";

import { Step } from "./step";
import { CELL, CELL_ON } from "./cell";

export interface Group<Id extends string> {
  id: Id;
  name: string;
  pictures: readonly ReactNode[];
}

export function GroupStep<Id extends string>({
  title,
  groups,
  value,
  onPick,
  className,
  cellClassName,
}: {
  title: string;
  groups: readonly Group<Id>[];
  value: Id;
  onPick: (next: Id) => void;
  className: string;
  cellClassName?: string;
}) {
  return (
    <Step title={title} value={groups.find(one => one.id === value)?.name ?? ""}>
      <div aria-label={title} className={cn("grid gap-2", className)} role="group">
        {groups.map(({ id, name, pictures }) => (
          <button
            aria-pressed={id === value}
            className={cn(
              CELL,
              "gap-1.5 border border-line px-1.5 py-2.5",
              cellClassName,
              id === value && CELL_ON
            )}
            key={id}
            onClick={() => onPick(id)}
            type="button"
          >
            <span
              aria-hidden="true"
              className="flex min-h-7 items-center gap-1 max-sm:[&>:nth-child(4)]:hidden"
            >
              {pictures}
            </span>
            <span
              className={cn(
                "text-small-body",
                id === value ? "font-medium text-fg-strong" : "text-fg-2"
              )}
            >
              {name}
            </span>
          </button>
        ))}
      </div>
    </Step>
  );
}
