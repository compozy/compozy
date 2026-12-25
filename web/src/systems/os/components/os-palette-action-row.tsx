import type { ReactNode } from "react";

import { CommandItem } from "@compozy/ui";

import { paletteActionRowClass } from "../lib/palette-view-inset";
import { OsPaletteRowMark } from "./os-palette-row-mark";

export interface OsPaletteActionRowProps {
  value: string;
  icon: ReactNode;
  children: ReactNode;
  /** What the action covers, at the end of the row. */
  end?: ReactNode;
  onSelect: () => void;
}

/** A row that acts on the search itself, such as a wider scope. */
export function OsPaletteActionRow({
  value,
  icon,
  children,
  end,
  onSelect,
}: OsPaletteActionRowProps) {
  return (
    <CommandItem
      className={paletteActionRowClass}
      data-palette-row={value}
      data-testid={`os-palette-${value}`}
      forceMount
      value={value}
      // The field keeps the focus: the operator can go on with the same text.
      onMouseDown={event => event.preventDefault()}
      onSelect={onSelect}
    >
      <OsPaletteRowMark className="text-subtle">{icon}</OsPaletteRowMark>
      <span className="min-w-0 truncate leading-5">{children}</span>
      {end ? <span className="ms-auto shrink-0 text-eyebrow text-subtle">{end}</span> : null}
    </CommandItem>
  );
}
