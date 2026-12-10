export interface SimpleFallbackListProps {
  rows: readonly { id: string; label: string; value: string }[];
}

/** Plain v1 `list` stand-in that the catalog shows when a block falls back. */
export function SimpleFallbackList({ rows }: SimpleFallbackListProps) {
  return (
    <ul className="m-0 flex list-none flex-col divide-y divide-line-soft rounded-lg border border-line bg-canvas p-0 text-meta">
      {rows.map(row => (
        <li className="flex min-h-10 items-center justify-between gap-2 px-3 py-2" key={row.id}>
          <span className="truncate text-fg">{row.label}</span>
          <span className="shrink-0 text-xs text-subtle tabular-nums">{row.value}</span>
        </li>
      ))}
    </ul>
  );
}
