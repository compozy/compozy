import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { queryOptions } from "@tanstack/react-query";
import { BrowserApiError } from "../adapters/browser-http";
import { browserLoginsApi, type BrowserWindowProof } from "../adapters/browser-logins-api";
import type { BrowserLoginImportStatus, BrowserLoginSource, BrowserProfileScope } from "../types";
import { AGENTS_BROWSER_PROFILE, browserProfileName } from "./browser-profile-name";
import { browserKeys } from "./query-keys";

const PROMPT_REQUIRED = "browser_login_import_prompt_required";
const KEYCHAIN_DENIED = "browser_import_keychain_denied";
const EMPTY_SOURCE = "browser_import_empty";
const BUSY = "browser_login_import_busy";

/** What an import covers. A request covers the site of one sign-in request. */
export type BrowserLoginImportTarget =
  | { kind: "all" }
  | { kind: "sites"; sites: string[] }
  | { kind: "request"; workspaceId: string; tabId: string; requestId: string };

export interface BrowserLoginImportFailure {
  code: string;
  message: string;
}

export type BrowserLoginImportPhase =
  | "idle"
  /** Chrome has more than one profile, and the operator chooses one. */
  | "source"
  | "starting"
  /** The macOS prompt is open. */
  | "prompt"
  | "importing"
  | "done"
  | "failed";

export function loginImportFailure(error: unknown): BrowserLoginImportFailure | undefined {
  if (!error) return undefined;
  if (error instanceof BrowserApiError) return { code: error.code, message: error.message };
  return { code: "browser_failed", message: error instanceof Error ? error.message : "" };
}

export const emptyLoginSource: BrowserLoginImportFailure = { code: EMPTY_SOURCE, message: "" };
export const remoteFailure: BrowserLoginImportFailure = {
  code: "browser_login_import_local_only",
  message: "",
};

/** The daemon opened nothing, because the operator did not see the macOS notice before the click. */
export function needsPromptNotice(failure: BrowserLoginImportFailure | undefined) {
  return failure?.code === PROMPT_REQUIRED;
}

export function promptWasDenied(failure: BrowserLoginImportFailure | undefined) {
  return failure?.code === KEYCHAIN_DENIED;
}

const FINAL_FAILURES = new Set([
  "browser_cookie_import_disabled",
  "browser_import_file_access",
  "browser_import_format_unknown",
  "browser_login_import_custom_browser",
  "browser_login_import_local_only",
  "browser_login_import_unprotected",
  "browser_operator_only",
  "browser_unsupported_platform",
]);

/** The same action can succeed later without a change outside this window. */
export function canRetryImport(failure: BrowserLoginImportFailure | undefined) {
  return !failure || !FINAL_FAILURES.has(failure.code);
}

/** `host` names the site of a sign-in request. */
export function loginImportFailureText(
  { code, message }: BrowserLoginImportFailure,
  locale: Locale,
  host?: string
) {
  switch (code) {
    case KEYCHAIN_DENIED:
      return m.browser_login_import_denied({}, { locale });
    case EMPTY_SOURCE:
      return host
        ? m.browser_login_import_no_login_for_host({ host }, { locale })
        : m.browser_login_import_empty({}, { locale });
    case BUSY:
      return m.browser_login_import_busy({}, { locale });
    case "browser_import_file_access":
      return m.browser_login_import_file_access({}, { locale });
    case "browser_import_format_unknown":
      return m.browser_login_import_format_unknown({}, { locale });
    case "browser_cookie_import_disabled":
      return m.browser_login_import_off({}, { locale });
    case "browser_unsupported_platform":
      return m.browser_login_import_unsupported({}, { locale });
    case "browser_login_import_unprotected":
      return m.browser_login_import_unprotected({}, { locale });
    case "browser_login_import_custom_browser":
      return m.browser_login_import_custom_browser({}, { locale });
    case "browser_login_import_local_only":
      return m.browser_login_import_local_only({}, { locale });
    case "browser_login_import_needs_app":
      return m.browser_login_import_needs_app({}, { locale });
    default:
      return message || m.browser_the_browser_request_failed({}, { locale });
  }
}

function isOne(count: number, locale: Locale) {
  return new Intl.PluralRules(locale).select(count) === "one";
}

function formatCount(count: number, locale: Locale) {
  return new Intl.NumberFormat(locale).format(count);
}

export function importedSitesText(count: number, locale: Locale) {
  const input = { count: formatCount(count, locale) };
  return isOne(count, locale)
    ? m.browser_login_import_count_site_imported(input, { locale })
    : m.browser_login_import_count_sites_imported(input, { locale });
}

export function keptSitesText(count: number, locale: Locale) {
  const input = { count: formatCount(count, locale) };
  return isOne(count, locale)
    ? m.browser_login_import_count_site_kept(input, { locale })
    : m.browser_login_import_count_sites_kept(input, { locale });
}

export function importSitesText(count: number, locale: Locale) {
  const input = { count: formatCount(count, locale) };
  return isOne(count, locale)
    ? m.browser_login_import_import_count_site(input, { locale })
    : m.browser_login_import_import_count_sites(input, { locale });
}

/** The browser profiles that receive the logins, as one phrase. */
export function loginDestinationNames(profiles: readonly string[], locale: Locale) {
  const names = [...new Set(profiles)].map(id => browserProfileName(id, id, locale));
  return new Intl.ListFormat(locale, { type: "conjunction" }).format(names);
}

/** An import goes to both built-in profiles. A request from a named profile goes only to that one. */
export function loginImportDestinations(browserProfile?: string) {
  return !browserProfile || ["default", AGENTS_BROWSER_PROFILE].includes(browserProfile)
    ? ["default", AGENTS_BROWSER_PROFILE]
    : [browserProfile];
}

export function hasLoginImport(status: BrowserLoginImportStatus | undefined) {
  return Boolean(status?.source_profile?.id) && status?.state !== "none";
}

/** The current source first, then the Chrome profile that the operator used last. */
export function defaultLoginSource(
  sources: readonly BrowserLoginSource[],
  status: BrowserLoginImportStatus | undefined
) {
  const current = hasLoginImport(status) ? status?.source_profile?.id : undefined;
  const source =
    sources.find(item => item.id === current) ?? sources.find(item => item.last_used) ?? sources[0];
  return source?.id;
}

export const browserLoginQueries = {
  status: (scope: BrowserProfileScope, interval: number | false = false) =>
    queryOptions({
      queryKey: browserKeys.loginImport(scope),
      queryFn: ({ signal }) => browserLoginsApi.status(scope, signal),
      refetchInterval: query => (query.state.data?.state === "importing" ? 1_200 : interval),
      retry: false,
    }),
  /** The names stay in memory only while the dialog shows them. */
  sites: (scope: BrowserProfileScope, source: string, proof: () => BrowserWindowProof) =>
    queryOptions({
      queryKey: browserKeys.loginImportSites(scope, source),
      queryFn: ({ signal }) => browserLoginsApi.sites(scope, source, proof(), signal),
      enabled: Boolean(source),
      gcTime: 0,
      staleTime: Infinity,
      retry: false,
    }),
  operation: (scope: BrowserProfileScope, id: string, proof: () => BrowserWindowProof) =>
    queryOptions({
      queryKey: browserKeys.loginImportOperation(scope, id),
      queryFn: ({ signal }) => browserLoginsApi.operation(scope, id, proof(), signal),
      enabled: Boolean(id),
      // The daemon can restart during an import, so a read that fails does not end the wait.
      refetchInterval: ({ state }) =>
        operationWaits(state.data?.result, state.error) ? 1_000 : false,
      retry: false,
    }),
};

/** A refusal is final. A failed connection is not. */
export function operationWaits(result: string | undefined, error: Error | null) {
  const refused = error instanceof BrowserApiError && error.status >= 400 && error.status < 500;
  return !refused && (result === undefined || result === "running");
}
