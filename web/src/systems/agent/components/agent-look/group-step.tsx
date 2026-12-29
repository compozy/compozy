/** Step 1 of a part: its groups, each with some of its pictures. */
import { cn } from "@compozy/ui";
import type { ReactNode } from "react";

import { ArrowGroup } from "./arrow-group";
import { CELL, CELL_ON, tabStop } from "./cell";
import { LookStep } from "./look-step";

export interface LookGroup<Id extends string> {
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
  groups: readonly LookGroup<Id>[];
  value: Id;
  onPick: (next: Id) => void;
  /** The columns. */
  className: string;
  cellClassName?: string;
}) {
  return (
    <LookStep title={title} value={groups.find(one => one.id === value)?.name ?? ""}>
      <ArrowGroup aria-label={title} className={`grid gap-2 ${className}`}>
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
            tabIndex={tabStop(id === value)}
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
      </ArrowGroup>
    </LookStep>
  );
}
