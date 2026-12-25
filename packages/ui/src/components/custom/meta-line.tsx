import type * as React from "react";

import { cn } from "../../lib/utils";

export type MetaLineProps = React.ComponentProps<"span">;
export type MetaLineItemProps = React.ComponentProps<"span">;

/**
 * A quiet line of short facts with a dot between two of them. When the line wraps, no line starts
 * or ends with a dot. The caller sets one text size and the ink for the line. The line is a span,
 * so it is also valid in a `<p>`. A fact with an icon takes `flex items-center` on its item.
 */
function MetaLineRoot({ className, children, ...props }: MetaLineProps) {
  return (
    <span
      data-slot="meta-line"
      // The clip hides the dot of the first item of each line. It starts 4px outside the text, so
      // the focus ring of a link in the line stays whole.
      className={cn("-mx-1 block min-w-0 overflow-x-clip px-1", className)}
      {...props}
    >
      <span className="-ms-4.5 flex flex-wrap items-start gap-y-1">{children}</span>
    </span>
  );
}

/** One fact. Its dot is in the gutter before it, on the first line of its text. */
function MetaLineItem({ className, ...props }: MetaLineItemProps) {
  return (
    <span
      data-slot="meta-line-item"
      className={cn(
        "relative min-w-0 ps-4.5 before:absolute before:start-2 before:top-[0.5lh] before:size-0.5 before:-translate-y-1/2 before:rounded-full before:bg-faint",
        className
      )}
      {...props}
    />
  );
}

const MetaLine = Object.assign(MetaLineRoot, { Item: MetaLineItem });

export { MetaLine };
