import type { Locale } from "@compozy/i18n";
import * as actions from "@compozy/i18n/messages/browser";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  ConfirmDialog,
  Spinner,
  Switch,
  formatRelativeTime,
  toast,
  useRelativeTick,
} from "@compozy/ui";
import { AlertCircle, AlertTriangle, KeyRound, Trash2 } from "@compozy/ui/icons";
import { useState } from "react";
import {
  AGENTS_BROWSER_PROFILE,
  BrowserLoginFolderSettings,
  BrowserLoginImportActions,
  BrowserLoginImportConsent,
  BrowserLoginImportFailureAlert,
  BrowserLoginImportOffer,
  BrowserLoginImportProgress,
  BrowserLoginImportSites,
  BrowserLoginMacosNotice,
  browserProfileName,
  canRetryImport,
  currentLoginBrowser,
  loginBrowserName,
  loginImportFailureText,
  useBrowserLoginImport,
  type BrowserLoginDestination,
  type BrowserLoginImport,
  type BrowserLoginImportStatus,
  type BrowserLoginRemoval,
} from "@/systems/browser";
import { SettingRow } from "@/systems/settings";
import { BrowserSettingLabel } from "./-browser-setting-label";
import type { BrowserScope } from "./-browser-settings-api";

const REFRESH_MS = 30_000;

/** The import of the browser logins: the first import, or the state and the controls of the current one. */
export function BrowserChromeLogins({ scope }: { scope: BrowserScope }) {
  const locale = useLocale();
  const login = useBrowserLoginImport(scope, { interval: REFRESH_MS });
  const { status, unavailable } = login;
  if (!status)
    return (
      <SettingRow
        label={<RowLabel />}
        description={unavailable && loginImportFailureText(unavailable, locale)}
        control={
          !unavailable ? (
            <Spinner />
          ) : canRetryImport(unavailable) ? (
            <div>
              <Button size="sm" variant="secondary" onClick={login.reload}>
                {m.web_routes_retry({}, { locale })}
              </Button>
            </div>
          ) : undefined
        }
      />
    );
  const blocked = blockedReason(status, locale);
  return (
    <>
      {login.imported ? (
        <CurrentLogins login={login} status={status} blocked={blocked} />
      ) : blocked ? (
        <SettingRow label={<RowLabel />} description={blocked} />
      ) : (
        <>
          <SettingRow className="min-h-0 pb-1" label={<RowLabel />} />
          <div className="flex flex-col gap-3 px-4 pb-3">
            <BrowserLoginImportOffer login={login} />
            <BrowserLoginImportActions login={login} />
          </div>
        </>
      )}
      <DestinationNotes login={login} status={status} />
      <BrowserLoginImportSites login={login} />
    </>
  );
}

function RowLabel() {
  const locale = useLocale();
  return (
    <BrowserSettingLabel icon={KeyRound}>
      {m.web_routes_chrome_logins({}, { locale })}
    </BrowserSettingLabel>
  );
}

/** Why this computer cannot import. An earlier import can still exist, and the operator can remove it. */
function blockedReason(status: BrowserLoginImportStatus, locale: Locale) {
  if (!status.enabled) return m.web_routes_chrome_logins_off({}, { locale });
  if (status.supported) return undefined;
  const code = status.unsupported_reason ?? "browser_unsupported_platform";
  return loginImportFailureText({ code, message: "" }, locale);
}

function importFacts(status: BrowserLoginImportStatus, now: number, locale: Locale) {
  const sites = status.site_count ?? 0;
  const count = { count: new Intl.NumberFormat(locale).format(sites) };
  const one = new Intl.PluralRules(locale).select(sites) === "one";
  return [
    m.web_routes_chrome_logins_source(
      { browser: loginBrowserName(status.source), name: status.source_profile?.name ?? "" },
      { locale }
    ),
    one
      ? m.web_routes_chrome_logins_count_site(count, { locale })
      : m.web_routes_chrome_logins_count_sites(count, { locale }),
    status.last_synced_at &&
      m.web_routes_chrome_logins_last_sync(
        { time: formatRelativeTime(status.last_synced_at, now, locale) },
        { locale }
      ),
  ]
    .filter(Boolean)
    .join(" · ");
}

function CurrentLogins({
  login,
  status,
  blocked,
}: {
  login: BrowserLoginImport;
  status: BrowserLoginImportStatus;
  blocked?: string;
}) {
  const locale = useLocale();
  const now = useRelativeTick(status.last_synced_at ?? "");
  const waits = login.busy || login.changing || login.removal.pending;
  return (
    <>
      <SettingRow
        label={<RowLabel />}
        description={importFacts(status, now, locale)}
        control={
          <div className="flex flex-wrap items-center justify-end gap-1.5">
            {!blocked && (
              <>
                <label className="flex items-center gap-2 pe-1.5 text-small-body text-muted-foreground">
                  {actions.browser_login_import_keep_in_sync({}, { locale })}
                  <Switch
                    checked={status.keep_in_sync === true}
                    disabled={waits}
                    onCheckedChange={login.setSync}
                  />
                </label>
                <Button size="sm" variant="ghost" disabled={waits} onClick={login.sites.show}>
                  {actions.browser_login_import_choose_sites({}, { locale })}
                </Button>
              </>
            )}
            <RemoveLogins login={login} disabled={waits} />
          </div>
        }
      />
      <div className="flex flex-col gap-2.5 px-4 pb-3 empty:hidden">
        {login.busy ? (
          <BrowserLoginImportProgress phase={login.phase} browser={login.browser} />
        ) : (
          <SyncState login={login} status={status} blocked={blocked} />
        )}
      </div>
    </>
  );
}

function SyncState({
  login,
  status,
  blocked,
}: {
  login: BrowserLoginImport;
  status: BrowserLoginImportStatus;
  blocked?: string;
}) {
  const locale = useLocale();
  // The notice of `key_access` replaces the text of an answer that only asks for the notice.
  const asksForAccess =
    status.paused_reason === "key_access" ||
    login.changeFailure?.code === "browser_login_import_prompt_required";
  const folderBlocked = status.paused_reason === "file_access";
  const checksAgain = !asksForAccess && canCheckAgain(status);
  if (blocked && status.paused_reason !== "protection_missing")
    return <p className="text-form-label text-muted-foreground">{blocked}</p>;
  return (
    <>
      {!login.sites.open && (
        <BrowserLoginImportFailureAlert failure={login.failure} browser={login.browser} />
      )}
      {!asksForAccess && (
        <BrowserLoginImportFailureAlert
          failure={login.changeFailure}
          browser={currentLoginBrowser(status)}
        />
      )}
      {(asksForAccess || status.state === "paused") && (
        <>
          <Alert variant="warning">
            <AlertTriangle aria-hidden />
            <AlertTitle>{m.web_routes_chrome_logins_sync_paused({}, { locale })}</AlertTitle>
            <AlertDescription>{pausedText(status, blocked, locale)}</AlertDescription>
            {(folderBlocked || checksAgain) && (
              <AlertActions>
                {folderBlocked && <BrowserLoginFolderSettings />}
                {checksAgain && (
                  <Button
                    size="sm"
                    variant="secondary"
                    disabled={login.changing}
                    onClick={() => login.setSync(true)}
                  >
                    {m.web_routes_try_again({}, { locale })}
                  </Button>
                )}
              </AlertActions>
            )}
          </Alert>
          <PausedAction login={login} status={status} asksForAccess={asksForAccess} />
        </>
      )}
    </>
  );
}

function pausedText(status: BrowserLoginImportStatus, blocked: string | undefined, locale: Locale) {
  const { source } = status;
  const browser = loginBrowserName(source);
  switch (status.paused_reason) {
    case "key_locked":
      return m.web_routes_chrome_logins_paused_key_locked({}, { locale });
    case "key_lost":
      return m.web_routes_chrome_logins_paused_key_lost({}, { locale });
    case "protection_missing":
      return blocked ?? m.web_routes_chrome_logins_paused_protection_missing({}, { locale });
    case "source_missing":
      return m.web_routes_chrome_logins_paused_source_missing(
        { browser, name: status.source_profile?.name ?? "" },
        { locale }
      );
    case "format_unknown":
      return loginImportFailureText(
        { code: "browser_import_format_unknown", message: "" },
        locale,
        {
          source,
        }
      );
    case "file_access":
      return loginImportFailureText({ code: "browser_import_file_access", message: "" }, locale, {
        source,
      });
    default:
      return m.web_routes_chrome_logins_paused_key_access({ browser }, { locale });
  }
}

/** A lost key needs a new import. The other two end on their own: after the unlock or an app update. */
function canCheckAgain({ paused_reason: reason }: BrowserLoginImportStatus) {
  return reason !== "key_lost" && reason !== "key_locked" && reason !== "protection_missing";
}

/** The actions that can open the macOS prompt. Each has its notice directly above it. */
function PausedAction({
  login,
  status,
  asksForAccess,
}: {
  login: BrowserLoginImport;
  status: BrowserLoginImportStatus;
  asksForAccess: boolean;
}) {
  const locale = useLocale();
  const disabled = login.changing;
  if (asksForAccess)
    return (
      <>
        <BrowserLoginMacosNotice browser={currentLoginBrowser(status)} />
        <div className="flex justify-end">
          <Button size="sm" disabled={disabled} onClick={login.allowSync}>
            {m.web_routes_chrome_logins_allow_sync({}, { locale })}
          </Button>
        </div>
      </>
    );
  if (status.paused_reason !== "key_lost") return null;
  // Without `all_sites` the operator limited the import. A new import must not add other sites.
  const all = status.all_sites === true;
  return (
    <>
      {all && <BrowserLoginImportConsent cover={{ kind: "all" }} login={login} />}
      <div className="flex justify-end">
        <Button
          size="sm"
          disabled={disabled}
          onClick={() => (all ? void login.begin({ kind: "all" }) : login.sites.show())}
        >
          {actions.browser_login_import_import_from_chrome(
            { browser: loginBrowserName(login.browser) },
            { locale }
          )}
        </Button>
      </div>
    </>
  );
}

function RemoveLogins({ login, disabled }: { login: BrowserLoginImport; disabled: boolean }) {
  const locale = useLocale();
  const [open, setOpen] = useState(false);
  const { removal } = login;
  return (
    <>
      <Button size="sm" variant="ghost" disabled={disabled} onClick={() => setOpen(true)}>
        {m.web_routes_chrome_logins_remove({}, { locale })}
      </Button>
      <ConfirmDialog
        open={open}
        title={m.web_routes_chrome_logins_remove_question({}, { locale })}
        description={m.web_routes_chrome_logins_remove_consequence(
          { browser: loginBrowserName(login.status?.source) },
          { locale }
        )}
        tone="destructive"
        confirmIcon={Trash2}
        confirmLabel={m.web_routes_chrome_logins_remove({}, { locale })}
        cancelLabel={m.web_routes_cancel({}, { locale })}
        isPending={removal.pending}
        error={removal.failure && loginImportFailureText(removal.failure, locale)}
        onOpenChange={next => {
          if (next || removal.pending) return;
          removal.clear();
          setOpen(false);
        }}
        onConfirm={() =>
          removal.run(result => {
            setOpen(false);
            reportRemoved(result, locale);
          })
        }
      />
    </>
  );
}

/** The logins are gone only if no destination still has them. The notes below name the others. */
function reportRemoved(result: BrowserLoginRemoval, locale: Locale) {
  if (result.failed_destinations.length || result.waiting_destinations.length) return;
  toast.success(m.web_routes_chrome_logins_removed({}, { locale }));
}

/** Two jars of one browser profile have one name when both are in the list. */
function destinationNames(destinations: readonly BrowserLoginDestination[], locale: Locale) {
  const names = destinations.map(({ browser_profile: id, runtime }) => {
    const profile = browserProfileName(id, id, locale);
    const both = destinations.filter(item => item.browser_profile === id).length > 1;
    if (both || id === AGENTS_BROWSER_PROFILE) return profile;
    return runtime === "desktop"
      ? m.web_routes_chrome_logins_desktop_profile({ profile }, { locale })
      : m.web_routes_chrome_logins_background_profile({ profile }, { locale });
  });
  return new Intl.ListFormat(locale, { type: "conjunction" }).format(new Set(names));
}

/**
 * A destination that waits for its next page is normal, for an import and for a removal. A refused
 * removal needs the operator, also after the import ended.
 */
function DestinationNotes({
  login,
  status,
}: {
  login: BrowserLoginImport;
  status: BrowserLoginImportStatus;
}) {
  const locale = useLocale();
  const { failed, open } = login.removal;
  const waiting = status.waiting_destinations ?? [];
  if (!waiting.length && !open.length && !failed.length) return null;
  return (
    <div className="flex flex-col gap-2.5 px-4 pb-3">
      {waiting.length > 0 && (
        <p className="text-form-label text-muted-foreground">
          {m.web_routes_chrome_logins_waiting(
            { destinations: destinationNames(waiting, locale) },
            { locale }
          )}
        </p>
      )}
      <OpenRemoval removal={login.removal} browser={login.browser} />
    </div>
  );
}

/**
 * Each open removal has its name here and offers a retry, also after a restart. A refusal changes only
 * the text, and the answer of a retry has its own place.
 */
function OpenRemoval({
  removal,
  browser,
}: {
  removal: BrowserLoginImport["removal"];
  browser: string;
}) {
  const locale = useLocale();
  const { failed, open, retry } = removal;
  if (!open.length && !failed.length) return null;
  const refused = failed.length > 0;
  const unreached =
    retry.unreached.length > 0
      ? m.web_routes_chrome_logins_not_reached(
          { destinations: destinationNames(retry.unreached, locale) },
          { locale }
        )
      : undefined;
  const answer = retry.failure ? loginImportFailureText(retry.failure, locale) : unreached;
  const tryAgain = (
    <Button
      size="sm"
      variant="secondary"
      disabled={removal.pending || retry.pending}
      onClick={() => retry.run(result => reportRemoved(result, locale))}
    >
      {m.web_routes_try_again({}, { locale })}
    </Button>
  );
  return (
    <>
      {open.length > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-2.5">
          <p className="text-form-label text-muted-foreground">
            {m.web_routes_chrome_logins_removing(
              { destinations: destinationNames(open, locale) },
              { locale }
            )}
          </p>
          {!refused && tryAgain}
        </div>
      )}
      {refused ? (
        <Alert variant="destructive">
          <AlertCircle aria-hidden />
          <AlertTitle>
            {m.web_routes_chrome_logins_not_removed(
              { destinations: destinationNames(failed, locale) },
              { locale }
            )}
          </AlertTitle>
          {answer && <AlertDescription>{answer}</AlertDescription>}
          <AlertActions>{tryAgain}</AlertActions>
        </Alert>
      ) : retry.failure ? (
        <BrowserLoginImportFailureAlert failure={retry.failure} browser={browser} />
      ) : (
        unreached && <p className="text-form-label text-muted-foreground">{unreached}</p>
      )}
    </>
  );
}
