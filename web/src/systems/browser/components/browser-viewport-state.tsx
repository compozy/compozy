import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { Button, Empty, Skeleton } from "@compozy/ui";
import {
  AppWindow,
  Ban,
  Clock,
  Globe,
  Lock,
  SearchX,
  ServerIcon,
  ShieldAlert,
  WifiOff,
  type LucideIcon,
} from "@compozy/ui/icons";
import { BLOCKED_LOAD_CODE } from "../lib/browser-page-status";
import type { BrowserTab } from "../types";
import {
  BrowserCertificateError,
  type BrowserCertificateErrorProps,
} from "./browser-certificate-error";

type LoadCode = NonNullable<BrowserTab["load_error"]>["code"] | typeof BLOCKED_LOAD_CODE;
interface LoadFailure {
  icon: LucideIcon;
  title: typeof m.browser_this_page_could_not_load;
  description: typeof m.browser_this_page_could_not_load;
  /** The certificate of the site is the cause. */
  certificate?: boolean;
  /** A retry gives the same result. */
  final?: boolean;
}

const other = { icon: Globe, title: m.browser_this_page_could_not_load };
const timeout = { icon: Clock, title: m.browser_the_site_took_too_long };
const untrusted = {
  icon: ShieldAlert,
  title: m.browser_this_certificate_is_not_trusted,
  certificate: true,
};

const loadFailures: Record<LoadCode, LoadFailure> = {
  "net::ERR_NAME_NOT_RESOLVED": {
    icon: SearchX,
    title: m.browser_we_could_not_find_this_site,
    description: m.browser_check_the_address,
  },
  "net::ERR_CONNECTION_REFUSED": {
    icon: ServerIcon,
    title: m.browser_the_server_refused_the_connection,
    description: m.browser_check_that_the_server_is_running,
  },
  "net::ERR_CONNECTION_RESET": {
    ...other,
    description: m.browser_the_connection_closed_before_the_page_loaded_try,
  },
  "net::ERR_INTERNET_DISCONNECTED": {
    icon: WifiOff,
    title: m.browser_you_are_offline,
    description: m.browser_check_the_network_connection,
  },
  "net::ERR_TIMED_OUT": { ...timeout, description: m.browser_the_page_took_too_long_to_load_try },
  "net::ERR_CONNECTION_TIMED_OUT": {
    ...timeout,
    description: m.browser_the_server_took_too_long_to_accept_the,
  },
  "net::ERR_SSL_PROTOCOL_ERROR": {
    ...other,
    description: m.browser_the_browser_could_not_establish_a_secure_connection,
  },
  "net::ERR_CERT_COMMON_NAME_INVALID": {
    ...untrusted,
    description: m.browser_the_certificate_does_not_match_this_site_s,
  },
  "net::ERR_CERT_DATE_INVALID": {
    ...untrusted,
    description: m.browser_the_certificate_is_not_valid_on_the_current,
  },
  "net::ERR_CERT_AUTHORITY_INVALID": {
    ...untrusted,
    description: m.browser_the_browser_does_not_trust_the_issuer_of,
  },
  "net::ERR_TOO_MANY_REDIRECTS": {
    ...other,
    description: m.browser_the_site_redirected_the_browser_too_many_times,
  },
  "net::ERR_ABORTED": {
    ...other,
    description: m.browser_the_browser_stopped_loading_the_page_before_it,
  },
  [BLOCKED_LOAD_CODE]: {
    icon: Ban,
    title: m.browser_a_rule_blocked_this_page,
    description: m.browser_a_browser_rule_or_hook_does_not_permit_this,
    final: true,
  },
  load_failed: {
    ...other,
    description: m.browser_the_browser_could_not_open_this_address_check,
  },
};

function isKnownLoadCode(code: string): code is LoadCode {
  return Object.hasOwn(loadFailures, code);
}

export type BrowserViewportStateName =
  | "dormant"
  | "closed"
  | "failed"
  | "waiting"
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
  /** The local server that a waiting page needs. */
  address?: string;
  certificate?: Omit<BrowserCertificateErrorProps, "onBack">;
  onRetry?: () => void;
  onStop?: () => void;
  onBack?: () => void;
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
  address,
  certificate,
  onRetry,
  onStop,
  onBack,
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
  if (state === "waiting")
    return (
      <Empty
        className="size-full rounded-none bg-canvas px-6"
        titleAs="h2"
        icon={ServerIcon}
        title={m.browser_waiting_for_address({ address: address ?? "" }, { locale })}
        description={m.browser_the_page_opens_when_the_server_starts({}, { locale })}
        action={
          onStop && (
            <Button variant="secondary" disabled={pending} onClick={onStop}>
              {m.browser_stop({}, { locale })}
            </Button>
          )
        }
      />
    );
  const code = loadCode === undefined || isKnownLoadCode(loadCode) ? loadCode : "load_failed";
  const failure = code && loadFailures[code];
  if (failure?.certificate)
    return (
      <BrowserCertificateError
        {...certificate}
        code={code ?? ""}
        reason={failure.description({}, { locale })}
        onBack={onBack}
      />
    );
  const fallback =
    state === "elsewhere" ? m.browser_a_page_can_show_in_one_window_at({}, { locale }) : undefined;
  const retry = failure?.final ? undefined : onRetry;
  const back = failure?.final ? onBack : undefined;
  return (
    <Empty
      className="size-full rounded-none bg-canvas px-6"
      titleAs="h2"
      icon={failure?.icon ?? icons[state] ?? Globe}
      title={title ?? (failure?.title ?? titles[state])({}, { locale })}
      description={failure?.description({}, { locale }) ?? description ?? fallback}
      hint={code}
      action={
        retry || back || onBrowser ? (
          <div className="flex items-center gap-2">
            {retry && (
              <Button disabled={pending} onClick={retry}>
                {actionLabel(state, locale)}
              </Button>
            )}
            {back && (
              <Button variant="secondary" disabled={pending} onClick={back}>
                {m.browser_go_back({}, { locale })}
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
