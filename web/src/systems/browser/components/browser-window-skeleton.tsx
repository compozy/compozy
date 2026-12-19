import { Skeleton, ListingRowSkeleton } from "@compozy/ui";
export function BrowserWindowSkeleton({ page = false }: { page?: boolean } = {}) {
  return (
    <div
      role="status"
      aria-busy="true"
      aria-label="Loading Browser"
      className="flex min-h-0 flex-1 flex-col gap-5 p-5"
    >
      <span className="sr-only">Loading Browser</span>
      <Skeleton className="h-8 w-full" />
      {page ? (
        <Skeleton className="min-h-0 flex-1" />
      ) : (
        <ListingRowSkeleton count={4} trail="pill" />
      )}
    </div>
  );
}
