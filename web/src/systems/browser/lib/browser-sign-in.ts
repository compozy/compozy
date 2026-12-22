import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";

import { browserLocation } from "./browser-address";

/** How a sign-in request ended. A status that this client does not know reads as interrupted. */
export type BrowserSignInOutcome =
  | "pending"
  | "completed"
  | "canceled"
  | "expired"
  | "tab_closed"
  | "interrupted";

export interface BrowserSignInRequest {
  id: string;
  /** The session that asks. It can be a subagent of the session that shows the card. */
  sessionId: string;
  agentName: string;
  /** Empty while the page is not known yet. */
  url: string;
  reason: string;
  expiresAt?: string;
  outcome: BrowserSignInOutcome;
}

export function browserSignInOutcome(status: string): BrowserSignInOutcome {
  switch (status) {
    case "pending":
    case "completed":
    case "canceled":
    case "tab_closed":
      return status;
    case "resolved":
      return "completed";
    case "expired":
    case "timed_out":
      return "expired";
    default:
      return "interrupted";
  }
}

export function browserSignInTitle(request: BrowserSignInRequest, locale: Locale): string {
  const agent = request.agentName;
  if (request.outcome !== "pending")
    return m.browser_agent_asked_you_to_sign_in({ agent }, { locale });
  if (/captcha|human verification/i.test(request.reason))
    return m.browser_agent_needs_human_verification({ agent }, { locale });
  const { host } = browserLocation(request.url);
  return host
    ? m.browser_agent_needs_you_to_sign_in_to_host({ agent, host }, { locale })
    : m.browser_agent_needs_you_to_sign_in({ agent }, { locale });
}
