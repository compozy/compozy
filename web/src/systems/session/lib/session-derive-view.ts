import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_management";
import type { SessionDerivePreview } from "../adapters/session-derive-api";
import { formatContextBytes } from "./context-format";

/**
 * View model of the shared context line in the Continue and Fork dialogs. Every
 * number comes from the daemon's preview; nothing is estimated client-side.
 */
export type SessionDerivePreviewView =
  | { state: "measuring" }
  /** `timeout`: the daemon did not answer within the dialog's bound. */
  | { state: "error"; reason: "failed" | "timeout" }
  | {
      state: "ready" | "truncated";
      /**
       * Bold lead: `Carries over 42 messages`, or `Carries over 30 of 42 messages`
       * when less than the whole source travels (a fork cut or a truncated carry).
       */
      headline: string;
      size: string;
      /** Truncated only: `12 earlier messages omitted to fit the context budget.` */
      omitted: string | null;
      /** A running source turn is excluded from what travels. */
      turnInProgress: boolean;
    };

function messages(count: number, locale: Locale = getLocale()): string {
  return count === 1
    ? m.session_management_1_message({}, { locale })
    : m.session_management_value_messages({ value: count.toLocaleString(getLocale()) }, { locale });
}

export function sessionDerivePreviewView(
  preview: SessionDerivePreview | undefined,
  status: "pending" | "error" | "success",
  timedOut = false,
  locale: Locale = getLocale()
): SessionDerivePreviewView {
  if (status === "error") return { state: "error", reason: timedOut ? "timeout" : "failed" };
  if (status === "pending" || !preview) return { state: "measuring" };
  const carried = Math.max(0, preview.message_count);
  const omitted = preview.truncated ? Math.max(0, preview.omitted_count) : 0;
  // The whole source: a fork cut or a truncated carry reads "k of n".
  const total = Math.max(preview.source_message_count, carried + omitted);
  const size = formatContextBytes(Math.max(0, preview.replay_bytes));
  const turnInProgress = preview.source_turn_in_progress;
  const headline =
    carried < total
      ? m.session_management_carries_over_value_of_detail1(
          {
            value: carried.toLocaleString(getLocale()),
            detail1: messages(total, locale),
          },
          { locale }
        )
      : m.session_management_carries_over_value({ value: messages(carried, locale) }, { locale });
  if (omitted === 0) {
    return { state: "ready", headline, size, omitted: null, turnInProgress };
  }
  return {
    state: "truncated",
    headline,
    size,
    omitted: m.session_management_value_earlier_detail1_omitted_to_fit_the_context(
      {
        value: omitted.toLocaleString(getLocale()),
        detail1:
          omitted === 1
            ? m.session_management_message({}, { locale })
            : m.session_management_messages({}, { locale }),
      },
      { locale }
    ),
    turnInProgress,
  };
}

export interface SessionDeriveRoute {
  provider: string;
  model: string;
  command_fingerprint?: string;
}

export interface SessionDeriveRouteOption {
  /** 1-based index the daemon resolves against the agent's `fallback_chain`. */
  route: number;
  label: string;
}

const FINGERPRINT_SUFFIX_LENGTH = 4;

/**
 * `Route {n} · {provider} · {model}` per declared route. Two routes that would
 * read the same differ by account, so each such route that names an account
 * gains a short fingerprint suffix; the raw command is never shown.
 */
export function sessionDeriveRouteOptions(
  routes: readonly SessionDeriveRoute[] | null | undefined,
  locale: Locale = getLocale()
): SessionDeriveRouteOption[] {
  if (!routes || routes.length === 0) return [];
  const identities = routes.map(route => `${route.provider.trim()} · ${route.model.trim()}`);
  return routes.map((route, index) => {
    const identity = identities[index] ?? "";
    const collides = identities.some(
      (other, otherIndex) => otherIndex !== index && other === identity
    );
    const fingerprint = (route.command_fingerprint?.trim() ?? "").replace(/^sha256:/, "");
    const suffix =
      collides && fingerprint !== ""
        ? ` · ${fingerprint.slice(0, FINGERPRINT_SUFFIX_LENGTH)}…`
        : "";
    return {
      route: index + 1,
      label: m.session_management_route_value_identity_suffix(
        {
          value: index + 1,
          identity,
          suffix,
        },
        { locale }
      ),
    };
  });
}
