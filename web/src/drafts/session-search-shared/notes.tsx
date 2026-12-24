/** What the search cannot answer now, in one quiet line under the results. */
import { cn, Skeleton, SkeletonRegion, Spinner } from "@compozy/ui";
import { TriangleAlert } from "@compozy/ui/icons";

import type { IndexState } from "./types";

export function SessionSearchNote({
  index,
  oldComputer,
  className,
}: {
  index: IndexState;
  /** A connected computer whose version has no message search. */
  oldComputer?: string;
  className?: string;
}) {
  const lineClass = cn("flex items-center gap-2 px-3 pt-2 text-small-body text-subtle", className);
  return (
    <>
      {index === "building" ? (
        <p className={lineClass} role="status">
          <Spinner className="size-3" />
          <span>
            Preparing message search · <span className="tabular-nums">1,240 of 5,200</span> sessions
          </span>
        </p>
      ) : null}
      {index === "unavailable" ? (
        <p className={lineClass} role="status">
          <TriangleAlert aria-hidden="true" className="size-3.5 shrink-0 text-warning" />
          Message search isn't available right now. These are title matches.
        </p>
      ) : null}
      {oldComputer ? (
        <p className={lineClass} role="status">
          <TriangleAlert aria-hidden="true" className="size-3.5 shrink-0 text-warning" />
          {oldComputer} shows title matches only. Update it to search messages.
        </p>
      ) : null}
    </>
  );
}

/** Two rows in the shape of a message result, for the first search. */
export function MessageResultSkeleton() {
  return (
    <SkeletonRegion className="flex flex-col" label="Searching messages">
      {["w-3/5", "w-2/5"].map(width => (
        <div className="flex items-start gap-3 px-3 py-2.5" key={width}>
          <Skeleton className="size-5 rounded-full" />
          <div className="flex flex-1 flex-col gap-2.5 pt-1">
            <Skeleton className={cn("h-3", width)} />
            <Skeleton className="h-2.5 w-11/12" />
          </div>
        </div>
      ))}
    </SkeletonRegion>
  );
}
