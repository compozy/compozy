import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Button, ListGroup, ListingRowSkeleton, SkeletonRegion } from "@compozy/ui";
import type { ReactNode } from "react";

export interface AccessGroupProps {
  label: string;
  count?: string;
  /** `failed` has no rows to show. A failed reread keeps the last ones. */
  state: "loading" | "failed" | "empty" | "ready";
  failedText: string;
  emptyText: string;
  onRetry: () => void;
  children: ReactNode;
}

/** One list of the access section, with what stands in for its rows. */
export function AccessGroup({
  label,
  count,
  state,
  failedText,
  emptyText,
  onRetry,
  children,
}: AccessGroupProps) {
  const locale = useLocale();
  return (
    <ListGroup
      aria-label={label}
      className="overflow-hidden rounded-lg border border-line"
      count={count}
      label={label}
      role="group"
    >
      {state === "loading" ? (
        <SkeletonRegion label={m.credentials_loading({}, { locale })}>
          <ListingRowSkeleton count={2} />
        </SkeletonRegion>
      ) : null}
      {state === "failed" ? (
        <div className="flex flex-wrap items-center gap-3 px-4 py-3">
          <p className="text-form-input text-fg-2" role="alert">
            {failedText}
          </p>
          <Button onClick={onRetry} size="sm" type="button" variant="secondary">
            {m.credentials_try_again({}, { locale })}
          </Button>
        </div>
      ) : null}
      {state === "empty" ? (
        <p className="px-4 py-3 text-form-input text-muted-foreground">{emptyText}</p>
      ) : null}
      {state === "ready" ? children : null}
    </ListGroup>
  );
}

/** A read that has rows stays on the screen when a later one fails. */
export function accessGroupState(
  rows: number | undefined,
  failed: boolean
): AccessGroupProps["state"] {
  if (rows === undefined) return failed ? "failed" : "loading";
  return rows === 0 ? "empty" : "ready";
}
