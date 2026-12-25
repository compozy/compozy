import type { BrowserLoginImport } from "../hooks/use-browser-login-import";
import type { BrowserLoginImportFailure } from "../lib/browser-login-import";
import type { BrowserLoginImportStatus, BrowserLoginSite, BrowserLoginSource } from "../types";

const noop = () => undefined;
const settled = () => Promise.resolve();

/** A Mac with only Chrome, before the first import. */
export function loginStatusFixture(
  overrides: Partial<BrowserLoginImportStatus> = {}
): BrowserLoginImportStatus {
  return {
    sources: [{ id: "chrome", needs_macos_prompt: overrides.needs_macos_prompt ?? true }],
    supported: true,
    enabled: true,
    state: "none",
    offer: true,
    needs_macos_prompt: true,
    ...overrides,
  };
}

/** After an import of all sites, with the sync on. */
export function importedLoginStatusFixture(
  overrides: Partial<BrowserLoginImportStatus> = {}
): BrowserLoginImportStatus {
  return loginStatusFixture({
    state: "active",
    offer: false,
    needs_macos_prompt: false,
    source: "chrome",
    source_profile: { id: "Default", name: "Northstar" },
    all_sites: true,
    site_count: 42,
    kept_count: 0,
    keep_in_sync: true,
    last_synced_at: new Date(Date.now() - 4 * 60_000).toISOString(),
    ...overrides,
  });
}

/** A Mac with Chrome and Dia. macOS already gave access to the key of Dia. */
export const LOGIN_BROWSERS: NonNullable<BrowserLoginImportStatus["sources"]> = [
  { id: "chrome", needs_macos_prompt: true },
  { id: "dia", needs_macos_prompt: false },
];

export const LOGIN_SOURCES: BrowserLoginSource[] = [
  { id: "Default", name: "Northstar", last_used: true },
  { id: "Profile 1", name: "Personal", last_used: false },
];

export function loginSitesFixture(count: number, selected = true): BrowserLoginSite[] {
  return Array.from({ length: count }, (_, index) => ({
    site: `site-${index + 1}.example`,
    cookie_count: 3,
    selected,
  }));
}

const NAMED_SITES: BrowserLoginSite[] = [
  "docs.example",
  "issues.example",
  "mail.example",
  "northstar.example",
  "payments.example",
  "status.example",
].map(site => ({ site, cookie_count: 4, selected: true }));

/** The values and actions of `useBrowserLoginImport` for a surface that shows one state. */
export function loginImportFixture(
  overrides: Partial<BrowserLoginImport> = {}
): BrowserLoginImport {
  return {
    status: loginStatusFixture(),
    unavailable: undefined,
    reload: noop,
    imported: false,
    active: false,
    phase: "idle",
    busy: false,
    failure: undefined,
    notice: true,
    target: null,
    keepInSync: true,
    setKeepInSync: noop,
    browser: "chrome",
    browsers: undefined,
    chooseBrowser: noop,
    sources: undefined,
    source: "Default",
    chooseSource: noop,
    begin: settled,
    retry: settled,
    sites: sitesFixture(),
    changing: false,
    changeFailure: undefined,
    dismiss: noop,
    setSync: noop,
    allowSync: noop,
    removal: {
      pending: false,
      failure: undefined,
      failed: [],
      open: [],
      run: noop,
      clear: noop,
      retry: { pending: false, failure: undefined, unreached: [], run: noop },
    },
    ...overrides,
  };
}

function sitesFixture(overrides: Partial<BrowserLoginImport["sites"]> = {}) {
  return {
    open: false,
    locked: false,
    items: undefined,
    error: undefined,
    show: noop,
    close: noop,
    retry: noop,
    ...overrides,
  };
}

function failed(code: string): Partial<BrowserLoginImport> {
  const failure: BrowserLoginImportFailure = { code, message: "" };
  return { active: true, phase: "failed", failure, target: { kind: "all" } };
}

const running = { active: true, busy: true, target: { kind: "all" } } as const;
const done = { active: true, phase: "done", imported: true, notice: false } as const;

const BROWSER_IDS = LOGIN_BROWSERS.map(({ id }) => id);

/** The states of the card on the start view. */
export const LOGIN_CARD_STATES = {
  offer: {},
  "source-browser": { browsers: BROWSER_IDS, browser: "dia" },
  "source-browser-profile": {
    active: true,
    phase: "source",
    browsers: BROWSER_IDS,
    browser: "dia",
    sources: LOGIN_SOURCES,
    target: { kind: "all" },
  },
  "chrome-profile": {
    active: true,
    phase: "source",
    sources: LOGIN_SOURCES,
    target: { kind: "all" },
  },
  prompt: { ...running, phase: "prompt" },
  importing: { ...running, phase: "importing", notice: false },
  done: { ...done, status: importedLoginStatusFixture({ kept_count: 3 }) },
  "sync-paused": {
    ...done,
    status: importedLoginStatusFixture({ state: "paused", paused_reason: "key_access" }),
  },
  denied: failed("browser_import_keychain_denied"),
  "file-access": { ...failed("browser_import_file_access"), notice: false },
  "file-access-dia": { ...failed("browser_import_file_access"), notice: false, browser: "dia" },
  "format-unknown": { ...failed("browser_import_format_unknown"), notice: false },
  empty: { ...failed("browser_import_empty"), notice: false },
} satisfies Record<string, Partial<BrowserLoginImport>>;

const choosing = { active: true } as const;

/** The states of the dialog that limits an import to some sites. */
export const LOGIN_SITES_STATES = {
  loading: { ...choosing, sites: sitesFixture({ open: true }) },
  list: { ...choosing, sites: sitesFixture({ open: true, items: NAMED_SITES }) },
  "source-browser": {
    ...choosing,
    browsers: BROWSER_IDS,
    browser: "dia",
    sources: LOGIN_SOURCES,
    notice: false,
    sites: sitesFixture({ open: true, items: NAMED_SITES }),
  },
  "many-sites": {
    ...choosing,
    sites: sitesFixture({ open: true, items: loginSitesFixture(5_000) }),
  },
  "none-selected": {
    ...choosing,
    sites: sitesFixture({
      open: true,
      items: NAMED_SITES.map(item => ({ ...item, selected: false })),
    }),
  },
  error: {
    ...choosing,
    sites: sitesFixture({
      open: true,
      error: { code: "browser_import_format_unknown", message: "" },
    }),
  },
} satisfies Record<string, Partial<BrowserLoginImport>>;

/** The states of the import action in a sign-in request. */
export const LOGIN_REQUEST_STATES = {
  available: {},
  importing: { ...running, phase: "importing" },
  empty: failed("browser_import_empty"),
  denied: failed("browser_import_keychain_denied"),
  busy: failed("browser_login_import_busy"),
  "not-loaded": { ...done, status: importedLoginStatusFixture() },
} satisfies Record<string, Partial<BrowserLoginImport>>;
