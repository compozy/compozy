import { useBrowserLoginImport } from "../hooks/use-browser-login-import";
import { useBrowserLoginWaits } from "../hooks/use-browser-login-requests";
import { browserLocation } from "../lib/browser-address";
import type { BrowserScope } from "../types";
import { BrowserNeedsYouCard, type BrowserNeedsYouCardProps } from "./browser-needs-you-card";

export interface BrowserSignInCardProps extends Omit<
  BrowserNeedsYouCardProps,
  "login" | "onImport" | "pageNotLoaded"
> {
  /** The workspace of the page. */
  scope: BrowserScope;
  /** Unknown while the page of the request is not known yet. */
  tabId?: string;
}

/** One sign-in request that the operator can also answer with the browser login of the site. */
export function BrowserSignInCard({ scope, tabId, ...card }: BrowserSignInCardProps) {
  const { request, readOnly } = card;
  const offered =
    request.outcome === "pending" &&
    request.loginImport === "available" &&
    !readOnly &&
    Boolean(tabId && browserLocation(request.url).host);
  const login = useBrowserLoginImport(scope, { enabled: offered });
  // The cookies can arrive before the request ends. The card keeps the state of its own import.
  const shown = Boolean(login.status) && (offered || login.active);
  const { target } = login;
  const pageNotLoaded = useBrowserLoginWaits(scope, {
    tabId: tabId ?? "",
    requestId: request.id,
    // The card can receive the next request, and that one did not have this import.
    imported:
      login.phase === "done" && target?.kind === "request" && target.requestId === request.id,
  });
  return (
    <BrowserNeedsYouCard
      {...card}
      login={shown ? login : undefined}
      pageNotLoaded={pageNotLoaded}
      onImport={() => {
        if (tabId)
          void login.begin({
            kind: "request",
            workspaceId: scope.workspaceId,
            tabId,
            requestId: request.id,
          });
      }}
    />
  );
}
