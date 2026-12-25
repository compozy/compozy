import { CommandItem, CommandList } from "@compozy/ui";

import type { PaletteViewRow } from "../lib/palette-view-registry";
import { paletteItemClass, paletteRowEstimate } from "../lib/palette-view-inset";

export function OsPaletteVirtualRows({
  className,
  note,
  rows,
}: {
  className: string;
  note: React.ReactNode;
  rows: readonly PaletteViewRow[];
}) {
  return (
    <CommandList className={className} data-virtualized="true">
      {rows.map(row => (
        <div
          key={row.value}
          style={{
            contentVisibility: "auto",
            containIntrinsicSize: `0 ${paletteRowEstimate(row.twoLine)}px`,
          }}
        >
          <CommandItem
            className={paletteItemClass(row.twoLine)}
            forceMount
            value={row.value}
            data-testid={row.testId}
            disabled={row.disabled}
            onSelect={row.onSelect}
          >
            {row.node}
          </CommandItem>
        </div>
      ))}
      {note}
    </CommandList>
  );
}
