import type { ReactNode } from "react";

import { cn, Skeleton, SkeletonText } from "@compozy/ui";

// `table` heads the CompozyOS table, which opens into single cards in a narrow pane: there the rule
// goes and the gap between two cards follows the heading. `card` always heads a panel.
const LAYOUT_CLASS = {
  card: "border-b px-4",
  table: "px-3.5 @max-2xl/mcp:mb-2 @2xl/mcp:border-b @2xl/mcp:px-4",
} as const;

interface MCPGroupHeadingProps {
  layout: keyof typeof LAYOUT_CLASS;
  /** The 28px mark before the name. */
  mark: ReactNode;
  name: ReactNode;
  /** One quiet line under the name. */
  note: ReactNode;
}

/** The heading of one group of servers. The loaded group and its skeleton share this geometry. */
export function MCPGroupHeading({ layout, mark, name, note }: MCPGroupHeadingProps) {
  return (
    <header
      className={cn("flex min-h-12 items-center gap-3 border-line py-2.5", LAYOUT_CLASS[layout])}
    >
      {mark}
      <div className="flex min-w-0 flex-1 flex-col">
        <div className="flex items-center gap-2">{name}</div>
        <div className="text-form-hint wrap-anywhere text-subtle">{note}</div>
      </div>
    </header>
  );
}

/** The heading in skeleton form: the mark, the name with its count, and the quiet line. */
export function MCPGroupHeadingSkeleton({ layout }: Pick<MCPGroupHeadingProps, "layout">) {
  return (
    <MCPGroupHeading
      layout={layout}
      mark={<Skeleton className="size-7 shrink-0 rounded-md" />}
      name={
        <>
          <SkeletonText className="w-20 text-small-body font-medium" />
          <Skeleton className="h-pill-sm w-7 rounded-pill" />
        </>
      }
      note={<SkeletonText className="w-48" />}
    />
  );
}
