import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import { Button, Spinner } from "@compozy/ui";
import type { BrowserLoginImport } from "../hooks/use-browser-login-import";
import { canRetryImport, loginBrowserName } from "../lib/browser-login-import";
import {
  BrowserLoginImportConsent,
  BrowserLoginImportFailureAlert,
  BrowserLoginImportProgress,
} from "./browser-login-import-consent";

function runs({ phase }: BrowserLoginImport) {
  return phase === "prompt" || phase === "importing";
}

/** What happens now, or what the operator must know before the next click. */
export function BrowserLoginImportOffer({ login }: { login: BrowserLoginImport }) {
  const { failure, phase, target } = login;
  if (runs(login)) return <BrowserLoginImportProgress phase={phase} browser={login.browser} />;
  const retriesSites = phase === "failed" && target?.kind === "sites";
  return (
    <div className="flex min-w-0 flex-col gap-2.5">
      {/* The dialog shows the failure of a start that it holds open. */}
      {!login.sites.open && (
        <BrowserLoginImportFailureAlert failure={failure} browser={login.browser} />
      )}
      {canRetryImport(failure) && (
        <BrowserLoginImportConsent cover={{ kind: retriesSites ? "sites" : "all" }} login={login} />
      )}
    </div>
  );
}

/** The import action, after the other actions of the surface. It is absent if it cannot succeed. */
export function BrowserLoginImportActions({
  login,
  children,
}: {
  login: BrowserLoginImport;
  children?: React.ReactNode;
}) {
  const locale = useLocale();
  if (runs(login)) return null;
  const failed = login.phase === "failed";
  const possible = canRetryImport(login.failure);
  return (
    <div className="flex flex-wrap items-center justify-end gap-1.5">
      {children}
      {possible && (
        <Button
          type="button"
          size="sm"
          disabled={login.busy}
          onClick={() => void (failed ? login.retry() : login.begin({ kind: "all" }))}
        >
          {login.phase === "starting" && <Spinner aria-hidden className="size-3.5" />}
          {failed
            ? m.browser_try_again({}, { locale })
            : m.browser_login_import_import_from_chrome(
                { browser: loginBrowserName(login.browser) },
                { locale }
              )}
        </Button>
      )}
    </div>
  );
}
