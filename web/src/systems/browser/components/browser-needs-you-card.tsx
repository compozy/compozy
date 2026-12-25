import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import { Alert, AlertTitle, Button, Spinner, type AgentAvatarAppearance } from "@compozy/ui";
import { AlertTriangle } from "@compozy/ui/icons";
import { useEffect, useState } from "react";

import { AgentMark } from "@/systems/agent/components/agent-mark";

import type { BrowserLoginImport } from "../hooks/use-browser-login-import";
import { browserLocation } from "../lib/browser-address";
import { canRetryImport, loginBrowserName } from "../lib/browser-login-import";
import { browserSignInTitle, type BrowserSignInRequest } from "../lib/browser-sign-in";
import {
  BrowserLoginImportConsent,
  BrowserLoginImportFailureAlert,
  BrowserLoginImportProgress,
} from "./browser-login-import-consent";

export interface BrowserNeedsYouCardProps {
  request: BrowserSignInRequest;
  /** The face of the agent that asks. Without it, the card draws a face from the session. */
  appearance?: AgentAvatarAppearance;
  /** The place of this request in a list of requests, for example "1 of 3". */
  countLabel?: string | null;
  readOnly?: boolean;
  /** An answer is on its way, or the page of the request is not known yet. */
  pending?: boolean;
  /** Present only if the page can continue with the browser login of its site. */
  login?: BrowserLoginImport;
  /** The import of this card ended, but the page did not load and the request still waits. */
  pageNotLoaded?: boolean;
  onImport?: () => void;
  onOpenTab: () => void;
  onDecline: () => void;
  onDismiss?: () => void;
}

function completedText({ agentName: agent, completedBy }: BrowserSignInRequest, locale: Locale) {
  switch (completedBy) {
    case "import":
      return m.browser_login_import_agent_continues({ agent }, { locale });
    case "operator":
      return m.browser_you_signed_in_from_another_window({ agent }, { locale });
    default:
      return m.browser_login_import_sign_in_complete({ agent }, { locale });
  }
}

function outcomeText(request: BrowserSignInRequest, locale: Locale): string {
  const agent = request.agentName;
  switch (request.outcome) {
    case "completed":
      return completedText(request, locale);
    case "canceled":
      return m.browser_request_declined_agent_continued({ agent }, { locale });
    case "expired":
      return m.browser_request_expired_agent_continued({ agent }, { locale });
    case "tab_closed":
      return m.browser_tab_closed_agent_continued({ agent }, { locale });
    default:
      return m.browser_request_interrupted_ask_again({}, { locale });
  }
}

/** The reason is agent text. It gets a full stop so that the expiry reads as its own sentence. */
function sentence(reason: string): string {
  const text = reason.trim();
  return !text || /[.!?…:]$/u.test(text) ? text : `${text}.`;
}

/**
 * One sign-in request: who asks, for which site and why. The operator opens the page or declines.
 * A request that ended elsewhere stays as a quiet notice until the operator dismisses it.
 */
export function BrowserNeedsYouCard({
  request,
  appearance,
  countLabel,
  login,
  pageNotLoaded = false,
  ...actions
}: BrowserNeedsYouCardProps) {
  const locale = useLocale();
  const active = request.outcome === "pending";
  const title = browserSignInTitle(request, locale);
  return (
    <section
      aria-label={title}
      data-outcome={request.outcome}
      className="flex flex-wrap items-center gap-x-3 gap-y-2.5 rounded-lg border border-line bg-canvas-soft p-3 text-small-body"
    >
      <AgentMark
        appearance={appearance ?? { avatar: "generated", seed: request.sessionId }}
        label={request.agentName}
        size={28}
        state={active ? "needs-you" : "idle"}
        quietIdle
      />
      <div className="min-w-52 flex-1 space-y-0.5">
        <p className="font-medium wrap-anywhere text-fg">{title}</p>
        <p className="text-meta text-pretty wrap-anywhere text-muted-foreground">
          {active ? (
            <>
              {sentence(request.reason)}
              {request.expiresAt ? (
                <>
                  {" "}
                  <SignInDeadline value={request.expiresAt} />
                </>
              ) : null}
            </>
          ) : (
            outcomeText(request, locale)
          )}
        </p>
      </div>
      {active && login ? (
        <RequestLoginImport request={request} login={login} pageNotLoaded={pageNotLoaded} />
      ) : null}
      <div className="ml-auto flex flex-wrap items-center justify-end gap-1.5">
        {countLabel ? (
          <span className="text-micro text-subtle tabular-nums">{countLabel}</span>
        ) : null}
        {active ? (
          <PendingActions login={login} {...actions} />
        ) : (
          <EndedActions onDismiss={actions.onDismiss} />
        )}
      </div>
    </section>
  );
}

function PendingActions({
  readOnly,
  pending,
  login,
  onImport,
  onOpenTab,
  onDecline,
}: Omit<BrowserNeedsYouCardProps, "request" | "appearance" | "countLabel" | "pageNotLoaded">) {
  const locale = useLocale();
  // Another surface can run an import at the same time. This request does not wait for that one.
  const importing = Boolean(login?.active && login.busy);
  const disabled = readOnly || pending || importing;
  return (
    <>
      <Button type="button" size="sm" variant="ghost" disabled={disabled} onClick={onDecline}>
        {m.browser_decline({}, { locale })}
      </Button>
      {login && onImport && offersImport(login) ? (
        <Button type="button" size="sm" variant="secondary" disabled={disabled} onClick={onImport}>
          {login.phase === "starting" ? <Spinner aria-hidden className="size-3.5" /> : null}
          {m.browser_login_import_import_from_chrome(
            { browser: loginBrowserName(login.browser) },
            { locale }
          )}
        </Button>
      ) : null}
      <Button type="button" size="sm" disabled={disabled} onClick={onOpenTab}>
        {m.browser_open_tab({}, { locale })}
      </Button>
    </>
  );
}

function EndedActions({ onDismiss }: Pick<BrowserNeedsYouCardProps, "onDismiss">) {
  const locale = useLocale();
  if (!onDismiss) return null;
  return (
    <Button type="button" size="sm" variant="ghost" onClick={onDismiss}>
      {m.browser_dismiss({}, { locale })}
    </Button>
  );
}

/**
 * The card offers no second import after its own. The request stays open if the page did not load
 * again, and the operator then continues in the tab.
 */
function offersImport(login: BrowserLoginImport) {
  return login.phase !== "done" && canRetryImport(login.failure);
}

/** What an import for this request does, or how the import of this card goes. */
function RequestLoginImport({
  request,
  login,
  pageNotLoaded,
}: {
  request: BrowserSignInRequest;
  login: BrowserLoginImport;
  pageNotLoaded: boolean;
}) {
  const { host } = browserLocation(request.url);
  return (
    <div className="flex min-w-0 basis-full flex-col gap-2.5 empty:hidden">
      {login.active && (login.phase === "prompt" || login.phase === "importing") ? (
        <BrowserLoginImportProgress phase={login.phase} browser={login.browser} />
      ) : (
        <>
          <BrowserLoginImportFailureAlert
            failure={login.failure}
            browser={login.browser}
            host={host}
          />
          {pageNotLoaded ? <PageNotLoadedAlert /> : null}
          {offersImport(login) ? (
            <BrowserLoginImportConsent
              cover={{ kind: "request", host, browserProfile: request.browserProfile }}
              login={login}
            />
          ) : null}
        </>
      )}
    </div>
  );
}

/** The cookies are here, so the operator only loads the page and ends the request. */
function PageNotLoadedAlert() {
  const locale = useLocale();
  return (
    <Alert variant="warning" role="status">
      <AlertTriangle aria-hidden />
      <AlertTitle>{m.browser_login_import_page_not_loaded({}, { locale })}</AlertTitle>
    </Alert>
  );
}

function SignInDeadline({ value }: { value: string }) {
  const locale = useLocale();
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 15000);
    return () => window.clearInterval(timer);
  }, []);
  const deadline = Date.parse(value);
  if (!Number.isFinite(deadline)) return null;
  const minutes = Math.ceil((deadline - now) / 60000);
  return (
    <time dateTime={value}>
      {minutes > 0
        ? m.browser_expires_in_minutes_min({ minutes }, { locale })
        : m.browser_deadline_reached({}, { locale })}
      .
    </time>
  );
}
