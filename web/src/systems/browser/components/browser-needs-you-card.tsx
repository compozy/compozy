import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import { Button, type AgentAvatarAppearance } from "@compozy/ui";
import { useEffect, useState } from "react";

import { AgentMark } from "@/systems/agent/components/agent-mark";

import { browserSignInTitle, type BrowserSignInRequest } from "../lib/browser-sign-in";

export interface BrowserNeedsYouCardProps {
  request: BrowserSignInRequest;
  /** The face of the agent that asks. Without it, the card draws a face from the session. */
  appearance?: AgentAvatarAppearance;
  /** The place of this request in a list of requests, for example "1 of 3". */
  countLabel?: string | null;
  readOnly?: boolean;
  /** An answer is on its way, or the page of the request is not known yet. */
  pending?: boolean;
  onOpenTab: () => void;
  onDecline: () => void;
  onDismiss?: () => void;
}

function outcomeText(request: BrowserSignInRequest, locale: Locale): string {
  const agent = request.agentName;
  switch (request.outcome) {
    case "completed":
      return m.browser_you_signed_in_from_another_window({ agent }, { locale });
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
  readOnly,
  pending,
  onOpenTab,
  onDecline,
  onDismiss,
}: BrowserNeedsYouCardProps) {
  const locale = useLocale();
  const active = request.outcome === "pending";
  const disabled = readOnly || pending;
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
      <div className="ml-auto flex items-center gap-1.5">
        {countLabel ? (
          <span className="text-micro text-subtle tabular-nums">{countLabel}</span>
        ) : null}
        {active ? (
          <>
            <Button type="button" size="sm" variant="ghost" disabled={disabled} onClick={onDecline}>
              {m.browser_decline({}, { locale })}
            </Button>
            <Button type="button" size="sm" disabled={disabled} onClick={onOpenTab}>
              {m.browser_open_tab({}, { locale })}
            </Button>
          </>
        ) : onDismiss ? (
          <Button type="button" size="sm" variant="ghost" onClick={onDismiss}>
            {m.browser_dismiss({}, { locale })}
          </Button>
        ) : null}
      </div>
    </section>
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
