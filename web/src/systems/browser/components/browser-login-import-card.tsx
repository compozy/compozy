import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { CircleCheck } from "@compozy/ui/icons";
import { useId } from "react";
import type { BrowserLoginImport } from "../hooks/use-browser-login-import";
import { canRetryImport, importedSitesText, keptSitesText } from "../lib/browser-login-import";
import { BrowserLoginImportFailureAlert } from "./browser-login-import-consent";
import { BrowserLoginImportActions, BrowserLoginImportOffer } from "./browser-login-import-offer";
import { BrowserLoginImportSites } from "./browser-login-import-sites";

export interface BrowserLoginImportCardProps {
  login: BrowserLoginImport;
  onSettings: () => void;
}

/** Offers the browser logins one time, on the start view, and shows the result of that import. */
export function BrowserLoginImportCard({ login, onSettings }: BrowserLoginImportCardProps) {
  const locale = useLocale();
  const titleId = useId();
  if (!login.status?.offer && !login.active) return null;
  return (
    <section
      aria-labelledby={titleId}
      data-phase={login.phase}
      className="flex flex-col gap-3 rounded-lg border border-line bg-canvas-soft p-4"
    >
      <h2 id={titleId} className="text-item-title font-medium text-fg">
        {m.browser_login_import_title({}, { locale })}
      </h2>
      {login.phase === "done" ? (
        <ImportResult login={login} onSettings={onSettings} />
      ) : (
        <>
          <BrowserLoginImportOffer login={login} />
          <BrowserLoginImportFailureAlert failure={login.changeFailure} browser={login.browser} />
          <BrowserLoginImportActions login={login}>
            {canRetryImport(login.failure) && (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={login.busy}
                onClick={login.sites.show}
              >
                {m.browser_login_import_choose_sites({}, { locale })}
              </Button>
            )}
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={login.busy || login.changing}
              onClick={login.dismiss}
            >
              {m.browser_login_import_not_now({}, { locale })}
            </Button>
          </BrowserLoginImportActions>
        </>
      )}
      <BrowserLoginImportSites login={login} />
    </section>
  );
}

function ImportResult({ login, onSettings }: BrowserLoginImportCardProps) {
  const locale = useLocale();
  const { status } = login;
  if (!status) return null;
  if (status.paused_reason === "key_access")
    return (
      <div role="status" className="flex flex-wrap items-center gap-3">
        <p className="min-w-52 flex-1 text-small-body text-muted-foreground">
          {m.browser_login_import_done_sync_paused({}, { locale })}
        </p>
        <Button type="button" size="sm" variant="secondary" onClick={onSettings}>
          {m.browser_open_settings({}, { locale })}
        </Button>
      </div>
    );
  const kept = status.kept_count ?? 0;
  return (
    <p role="status" className="flex flex-wrap items-center gap-x-2 text-small-body">
      <CircleCheck aria-hidden className="size-4 text-success" />
      <span className="text-fg">{importedSitesText(status.site_count ?? 0, locale)}</span>
      {kept > 0 && <span className="text-muted-foreground">{keptSitesText(kept, locale)}</span>}
    </p>
  );
}
