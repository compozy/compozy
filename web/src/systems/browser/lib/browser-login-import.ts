import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import type { BrowserLoginImportStatus, BrowserLoginSource } from "../types";
import { AGENTS_BROWSER_PROFILE, browserProfileName } from "./browser-profile-name";

const PROMPT_REQUIRED = "browser_login_import_prompt_required";
const KEYCHAIN_DENIED = "browser_import_keychain_denied";
const FILE_ACCESS = "browser_import_file_access";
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
  /** The source browser has more than one profile, and the operator chooses one. */
  | "source"
  | "starting"
  /** The macOS prompt is open. */
  | "prompt"
  | "importing"
  | "done"
  | "failed";

const DEFAULT_BROWSER = "chrome";

interface LoginBrowser {
  name: string;
  /** The name of its application, which macOS shows. */
  app: string;
  /** Its profile list can have other names than its interface. The order is usually the same. */
  otherProfileNames?: boolean;
}

const loginBrowsers: Record<string, LoginBrowser> = {
  [DEFAULT_BROWSER]: { name: "Chrome", app: "Google Chrome" },
  dia: { name: "Dia", app: "Dia", otherProfileNames: true },
};

function loginBrowser(id: string | undefined): LoginBrowser {
  return loginBrowsers[id ?? DEFAULT_BROWSER] ?? { name: id ?? "", app: id ?? "" };
}

export function loginBrowserName(id: string | undefined) {
  return loginBrowser(id).name;
}

export function profileNamesCanDiffer(id: string | undefined) {
  return loginBrowser(id).otherProfileNames === true;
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

export function folderIsBlocked(failure: BrowserLoginImportFailure | undefined) {
  return failure?.code === FILE_ACCESS;
}

const FINAL_FAILURES = new Set([
  "browser_cookie_import_disabled",
  "browser_import_format_unknown",
  "browser_login_import_custom_browser",
  "browser_login_import_local_only",
  "browser_login_import_unsigned_daemon",
  "browser_login_import_unprotected",
  "browser_operator_only",
  "browser_unsupported_platform",
]);

/** The same action can succeed later without a change outside this window. */
export function canRetryImport(failure: BrowserLoginImportFailure | undefined) {
  return !failure || !FINAL_FAILURES.has(failure.code);
}

/** `source` is the browser that the import reads. `host` names the site of a sign-in request. */
export function loginImportFailureText(
  { code, message }: BrowserLoginImportFailure,
  locale: Locale,
  { source, host }: { source?: string; host?: string } = {}
) {
  const { name: browser, app } = loginBrowser(source);
  switch (code) {
    case KEYCHAIN_DENIED:
      return m.browser_login_import_denied({ browser }, { locale });
    case EMPTY_SOURCE:
      return host
        ? m.browser_login_import_no_login_for_host({ browser, host }, { locale })
        : m.browser_login_import_empty({ browser }, { locale });
    case BUSY:
      return m.browser_login_import_busy({}, { locale });
    case FILE_ACCESS:
      return m.browser_login_import_file_access({ browser, app }, { locale });
    case "browser_import_format_unknown":
      return m.browser_login_import_format_unknown({ browser }, { locale });
    case "browser_cookie_import_disabled":
      return m.browser_login_import_off({}, { locale });
    case "browser_unsupported_platform":
      return m.browser_login_import_unsupported({}, { locale });
    case "browser_login_import_unsigned_daemon":
      return m.browser_login_import_unsigned_daemon({}, { locale });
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

/** The browser of the current import, also after its application is gone. */
export function currentLoginBrowser(status: BrowserLoginImportStatus | undefined) {
  return status?.source || DEFAULT_BROWSER;
}

/** The browser of the current import, or the first one on this Mac. An older daemon knows only Chrome. */
export function defaultLoginBrowser(status: BrowserLoginImportStatus | undefined) {
  const installed = status?.sources ?? [];
  const current = hasLoginImport(status) ? status?.source : undefined;
  if (current && (!installed.length || installed.some(({ id }) => id === current))) return current;
  return installed[0]?.id ?? DEFAULT_BROWSER;
}

/** The current source first, then the profile that the operator used last in that browser. */
export function defaultLoginSource(
  sources: readonly BrowserLoginSource[],
  status: BrowserLoginImportStatus | undefined,
  browser: string
) {
  const current =
    hasLoginImport(status) && status?.source === browser ? status.source_profile?.id : undefined;
  const source =
    sources.find(item => item.id === current) ?? sources.find(item => item.last_used) ?? sources[0];
  return source?.id;
}
