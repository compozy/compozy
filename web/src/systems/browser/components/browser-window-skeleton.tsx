import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { Skeleton, ListingRowSkeleton } from "@compozy/ui";
export function BrowserWindowSkeleton({
  page = false,
  label,
}: {
  page?: boolean;
  /** Names a more exact wait than "Loading Browser". */
  label?: string;
} = {}) {
  const locale = useLocale();
  const name = label ?? m.browser_loading_browser({}, { locale });

  return (
    <div
      role="status"
      aria-busy="true"
      aria-label={name}
      className="flex min-h-0 flex-1 flex-col gap-5 p-5"
    >
      <span className="sr-only">{name}</span>
      <Skeleton className="h-8 w-full" />
      {page ? (
        <Skeleton className="min-h-0 flex-1" />
      ) : (
        <ListingRowSkeleton count={4} trail="pill" />
      )}
    </div>
  );
}
