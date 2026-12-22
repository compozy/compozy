import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { Button, Empty, Skeleton } from "@compozy/ui";
import { AppWindow, Globe, Lock, WifiOff, type LucideIcon } from "@compozy/ui/icons";
import type { BrowserTab } from "../types";

const loadFailureMessages = {
  "net::ERR_NAME_NOT_RESOLVED": m.browser_the_browser_could_not_find_this_site_check,
  "net::ERR_CONNECTION_REFUSED": m.browser_the_server_refused_the_connection_check_that_the,
  "net::ERR_CONNECTION_RESET": m.browser_the_connection_closed_before_the_page_loaded_try,
  "net::ERR_INTERNET_DISCONNECTED": m.browser_the_browser_is_offline_check_the_network_connection,
  "net::ERR_TIMED_OUT": m.browser_the_page_took_too_long_to_load_try,
  "net::ERR_CONNECTION_TIMED_OUT": m.browser_the_server_took_too_long_to_accept_the,
  "net::ERR_SSL_PROTOCOL_ERROR": m.browser_the_browser_could_not_establish_a_secure_connection,
  "net::ERR_CERT_COMMON_NAME_INVALID": m.browser_the_certificate_does_not_match_this_site_s,
  "net::ERR_CERT_DATE_INVALID": m.browser_the_certificate_is_not_valid_on_the_current,
  "net::ERR_CERT_AUTHORITY_INVALID": m.browser_the_browser_does_not_trust_the_issuer_of,
  "net::ERR_TOO_MANY_REDIRECTS": m.browser_the_site_redirected_the_browser_too_many_times,
  "net::ERR_ABORTED": m.browser_the_browser_stopped_loading_the_page_before_it,
  load_failed: m.browser_the_browser_could_not_open_this_address_check,
} satisfies Record<
  NonNullable<BrowserTab["load_error"]>["code"],
  typeof m.browser_the_browser_could_not_find_this_site_check
>;

function isKnownLoadCode(code: string): code is keyof typeof loadFailureMessages {
  return Object.hasOwn(loadFailureMessages, code);
}

export type BrowserViewportStateName =
  | "dormant"
  | "closed"
  | "failed"
  | "unavailable"
  | "protected"
  | "connecting"
  | "waking"
  | "elsewhere"
  | "gone"
  | "limit";

export interface BrowserViewportStateProps {
  state: BrowserViewportStateName;
  /** Replaces the title of a closed tab. */
  title?: string;
  description?: string;
  loadCode?: string;
  onRetry?: () => void;
  onBrowser?: () => void;
  pending?: boolean;
}

const titles = {
  dormant: m.browser_this_tab_is_asleep,
  closed: m.browser_this_tab_closed,
  failed: m.browser_this_page_could_not_load,
  unavailable: m.browser_tab_unavailable,
  protected: m.browser_hidden_while_the_vault_fills_a_password,
  elsewhere: m.browser_this_page_is_in_another_window,
  gone: m.browser_this_tab_cannot_return,
  limit: m.browser_too_many_pages_are_awake,
};

const icons: Partial<Record<BrowserViewportStateName, LucideIcon>> = {
  failed: WifiOff,
  protected: Lock,
  elsewhere: AppWindow,
};

function actionLabel(state: BrowserViewportStateName, locale: Locale) {
  if (state === "closed" || state === "dormant") return m.browser_reopen({}, { locale });
  return state === "elsewhere"
    ? m.browser_show_here({}, { locale })
    : m.browser_retry({}, { locale });
}

/** What the page area shows when it cannot show the page. */
export function BrowserViewportState({
  state,
  title,
  description,
  loadCode,
  onRetry,
  onBrowser,
  pending,
}: BrowserViewportStateProps) {
  const locale = useLocale();

  if (state === "connecting")
    return (
      <Skeleton
        className="size-full"
        role="status"
        aria-label={m.browser_connecting_label({}, { locale })}
      />
    );
  // The tab strip and the progress bar already show that the page returns.
  if (state === "waking")
    return (
      <div
        role="status"
        aria-label={m.browser_loading_page({}, { locale })}
        className="size-full bg-canvas"
      />
    );
  const code = loadCode === undefined || isKnownLoadCode(loadCode) ? loadCode : "load_failed";
  const fallback =
    state === "elsewhere" ? m.browser_a_page_can_show_in_one_window_at({}, { locale }) : undefined;
  return (
    <Empty
      className="size-full rounded-none bg-canvas px-6"
      titleAs="h2"
      icon={icons[state] ?? Globe}
      title={title ?? titles[state]({}, { locale })}
      description={code ? loadFailureMessages[code]({}, { locale }) : (description ?? fallback)}
      hint={code}
      action={
        onRetry || onBrowser ? (
          <div className="flex items-center gap-2">
            {onRetry && (
              <Button disabled={pending} onClick={onRetry}>
                {actionLabel(state, locale)}
              </Button>
            )}
            {onBrowser && (
              <Button variant="ghost" onClick={onBrowser}>
                {m.browser_browser({}, { locale })}
              </Button>
            )}
          </div>
        ) : undefined
      }
    />
  );
}
