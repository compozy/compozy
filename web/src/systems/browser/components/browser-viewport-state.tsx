import { Button, Empty, Skeleton } from "@compozy/ui";
import { Globe, Lock, WifiOff } from "@compozy/ui/icons";

export type BrowserViewportStateName =
  | "closed"
  | "failed"
  | "unavailable"
  | "protected"
  | "connecting";
export function BrowserViewportState({
  state,
  description,
  onRetry,
  onBrowser,
  pending,
}: {
  state: BrowserViewportStateName;
  description?: string;
  onRetry?: () => void;
  onBrowser?: () => void;
  pending?: boolean;
}) {
  if (state === "connecting")
    return <Skeleton className="size-full" role="status" aria-label="Connecting" />;
  const title = {
    closed: "This tab closed",
    failed: "This page could not load",
    unavailable: "Tab unavailable",
    protected: "Hidden while the vault fills a password",
  }[state];
  return (
    <Empty
      className="size-full bg-sunken"
      icon={state === "protected" ? Lock : state === "failed" ? WifiOff : Globe}
      title={title}
      description={description}
      action={
        onRetry || onBrowser ? (
          <div className="flex items-center gap-2">
            {onRetry && (
              <Button disabled={pending} onClick={onRetry}>
                {state === "closed" ? "Reopen" : "Retry"}
              </Button>
            )}
            {onBrowser && (
              <Button variant="ghost" onClick={onBrowser}>
                Browser
              </Button>
            )}
          </div>
        ) : undefined
      }
    />
  );
}
