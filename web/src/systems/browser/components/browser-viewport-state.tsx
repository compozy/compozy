import { Button, Empty, Skeleton } from "@compozy/ui";
import { Globe, Lock, WifiOff } from "@compozy/ui/icons";
import type { BrowserTab } from "../types";

const loadFailureMessages = {
  "net::ERR_NAME_NOT_RESOLVED": "The browser could not find this site. Check the address.",
  "net::ERR_CONNECTION_REFUSED":
    "The server refused the connection. Check that the server is running.",
  "net::ERR_CONNECTION_RESET": "The connection closed before the page loaded. Try again.",
  "net::ERR_INTERNET_DISCONNECTED": "The browser is offline. Check the network connection.",
  "net::ERR_TIMED_OUT": "The page took too long to load. Try again.",
  "net::ERR_CONNECTION_TIMED_OUT": "The server took too long to accept the connection. Try again.",
  "net::ERR_SSL_PROTOCOL_ERROR":
    "The browser could not establish a secure connection to this site.",
  "net::ERR_CERT_COMMON_NAME_INVALID": "The certificate does not match this site's address.",
  "net::ERR_CERT_DATE_INVALID":
    "The certificate is not valid on the current date. Check your computer's clock.",
  "net::ERR_CERT_AUTHORITY_INVALID":
    "The browser does not trust the issuer of this site's certificate.",
  "net::ERR_TOO_MANY_REDIRECTS": "The site redirected the browser too many times.",
  "net::ERR_ABORTED": "The browser stopped loading the page before it finished.",
  load_failed: "The browser could not open this address. Check the address and try again.",
} satisfies Record<NonNullable<BrowserTab["load_error"]>["code"], string>;

function isKnownLoadCode(code: string): code is keyof typeof loadFailureMessages {
  return Object.hasOwn(loadFailureMessages, code);
}

export type BrowserViewportStateName =
  | "dormant"
  | "closed"
  | "failed"
  | "unavailable"
  | "protected"
  | "connecting";
export function BrowserViewportState({
  state,
  description,
  loadCode,
  onRetry,
  onBrowser,
  pending,
}: {
  state: BrowserViewportStateName;
  description?: string;
  loadCode?: string;
  onRetry?: () => void;
  onBrowser?: () => void;
  pending?: boolean;
}) {
  if (state === "connecting")
    return <Skeleton className="size-full" role="status" aria-label="Connecting" />;
  const code = loadCode === undefined || isKnownLoadCode(loadCode) ? loadCode : "load_failed";
  const title = {
    dormant: "This tab is dormant",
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
      description={code ? loadFailureMessages[code] : description}
      hint={code}
      action={
        onRetry || onBrowser ? (
          <div className="flex items-center gap-2">
            {onRetry && (
              <Button disabled={pending} onClick={onRetry}>
                {state === "closed" || state === "dormant" ? "Reopen" : "Retry"}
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
