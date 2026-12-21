/**
 * Which connection-pass failures end the stream instead of retrying.
 *
 * A mint or attach refused because the terminal is gone will be refused on
 * every later attempt too — backing off against it is a spinner over a fact.
 * Everything else (network, expired tickets, daemon restarts) stays retryable.
 */

import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { isRemoteRejectionCode } from "@/lib/remote-error-copy";

import { TerminalApiError } from "../adapters/terminal-api";
import type { TerminalErrorCode } from "./terminal-contract-schema";

const TERMINAL_GONE_CODES = new Set<TerminalErrorCode>([
  "terminal_exited",
  "terminal_expired",
  "terminal_not_found",
  "terminal_not_interactive",
]);

export function terminalStreamFatalCode(
  cause: unknown,
  locale: Locale = getLocale()
): string | null {
  if (!(cause instanceof TerminalApiError)) return null;
  if (cause.domainCode !== undefined && TERMINAL_GONE_CODES.has(cause.domainCode)) {
    return cause.domainCode;
  }
  if (isRemoteRejectionCode(cause.code, locale)) return cause.code;
  return null;
}

export function terminalSocketRefusal(event: Pick<CloseEvent, "code" | "reason">) {
  const locale = getLocale();
  if (event.code === 4402)
    return {
      code: "remote_entitlement_unavailable" as const,
      message:
        event.reason || m.terminal_remote_access_paused_your_pro_plan_is_inactive({}, { locale }),
    };
  if (event.code === 4403)
    return {
      code: "remote_scope_denied" as const,
      message: event.reason || m.terminal_permission_denied_on_this_computer({}, { locale }),
    };
  return null;
}
