import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";

import { Skeleton, SkeletonRegion } from "@compozy/ui";

const CARDS = ["first", "second", "third"];

export function FirstRunLoading() {
  const locale = useLocale();
  return (
    <SkeletonRegion
      className="flex flex-col gap-5"
      label={m.dashboard_first_loading({}, { locale })}
    >
      <div className="flex flex-col gap-2.5">
        <Skeleton className="h-7 w-4/5 max-w-96" />
        <Skeleton className="h-4 w-full max-w-120" />
      </div>
      <div className="grid gap-3 sm:grid-cols-3">
        {CARDS.map(card => (
          <div
            className="flex flex-col gap-3 rounded-lg bg-card px-4 py-3.5 shadow-card"
            key={card}
          >
            <div className="flex items-center gap-2">
              <Skeleton className="size-7" />
              <Skeleton className="h-4 w-28" />
            </div>
            <Skeleton className="h-3.5 w-36" />
          </div>
        ))}
      </div>
    </SkeletonRegion>
  );
}
