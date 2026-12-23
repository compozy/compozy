import { Skeleton } from "@compozy/ui";

import { cn } from "@/lib/utils";

/** One entry per row: its depth and the width of its name. */
const ROWS = [
  { id: "folder-1", depth: 0, width: "w-16" },
  { id: "folder-2", depth: 0, width: "w-12" },
  { id: "file-1", depth: 1, width: "w-24" },
  { id: "file-2", depth: 1, width: "w-20" },
  { id: "file-3", depth: 1, width: "w-28" },
  { id: "folder-3", depth: 0, width: "w-14" },
  { id: "file-4", depth: 0, width: "w-20" },
  { id: "file-5", depth: 0, width: "w-24" },
] as const;

/**
 * The rows of the tree while it loads: the 26 px grid, icon and indent of the real rows. The bars
 * take the fill of a selected row, because the default one is lost on the sunken panel in light.
 */
export function FilesTreeSkeleton() {
  return (
    <div aria-hidden data-slot="files-tree-skeleton">
      {ROWS.map(row => (
        <div
          key={row.id}
          className="flex h-6.5 items-center gap-1.5 pe-1.5"
          style={{ paddingInlineStart: `calc(var(--spacing) * ${1.5 + row.depth * 3.875})` }}
        >
          <Skeleton className="size-4 shrink-0 rounded-xs bg-selected" />
          <Skeleton className={cn("h-2.5 bg-selected", row.width)} />
        </div>
      ))}
    </div>
  );
}
