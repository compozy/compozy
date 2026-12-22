import { toast } from "@compozy/ui";

/** Tells the operator that an action failed. A cancelled request is not a failure. */
export function showBrowserError(error: Error) {
  if (error.name !== "AbortError") toast.error(error.message);
}
