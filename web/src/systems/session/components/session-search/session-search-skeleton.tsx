import * as m from "@compozy/i18n/messages/session_list";
import { useLocale } from "@compozy/i18n/react";
import { cn, Skeleton, SkeletonRegion } from "@compozy/ui";

/** Two rows in the shape of a message result, for the first search: title, sentence and context. */
export function SessionSearchSkeleton() {
  const locale = useLocale();
  return (
    <SkeletonRegion
      className="flex flex-col"
      label={m.session_list_searching_messages({}, { locale })}
    >
      {["w-3/5", "w-2/5"].map(width => (
        <div className="flex items-start gap-3 px-3 py-2.5" key={width}>
          <Skeleton className="size-5 rounded-full" />
          <div className="flex flex-1 flex-col gap-2.5 pt-1">
            <Skeleton className={cn("h-3", width)} />
            <Skeleton className="h-2.5 w-11/12" />
            <Skeleton className="h-2.5 w-1/3" />
          </div>
        </div>
      ))}
    </SkeletonRegion>
  );
}
