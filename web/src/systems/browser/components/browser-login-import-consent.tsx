import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Checkbox,
  cn,
  Field,
  FieldLabel,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Spinner,
} from "@compozy/ui";
import { AlertTriangle, ExternalLink, Info } from "@compozy/ui/icons";
import { useId } from "react";
import type { BrowserLoginImport } from "../hooks/use-browser-login-import";
import {
  folderIsBlocked,
  loginBrowserName,
  loginDestinationNames,
  loginImportDestinations,
  loginImportFailureText,
  profileNamesCanDiffer,
  type BrowserLoginImportFailure,
  type BrowserLoginImportPhase,
} from "../lib/browser-login-import";

/** The desktop app opens only this exact link. */
const FOLDER_SETTINGS_URL =
  "x-apple.systempreferences:com.apple.preference.security?Privacy_FilesAndFolders";

/** What an import covers, in the words of the operator. */
export type BrowserLoginImportCover =
  | { kind: "all" }
  | { kind: "sites" }
  | { kind: "request"; host: string; browserProfile?: string };

type LoginOriginChoice = Pick<
  BrowserLoginImport,
  "busy" | "browser" | "browsers" | "chooseBrowser" | "sources" | "source" | "chooseSource"
>;

function facts(cover: BrowserLoginImportCover, browser: string, locale: Locale) {
  if (cover.kind === "request")
    return m.browser_login_import_facts_request(
      {
        browser,
        host: cover.host,
        destinations: loginDestinationNames(loginImportDestinations(cover.browserProfile), locale),
      },
      { locale }
    );
  const destinations = loginDestinationNames(loginImportDestinations(), locale);
  if (cover.kind === "sites")
    return m.browser_login_import_facts_sites({ destinations }, { locale });
  return (
    m.browser_login_import_copy_all({ browser }, { locale }) +
    " " +
    m.browser_login_import_facts_all({ destinations }, { locale })
  );
}

/**
 * The facts that the operator reads before each action that starts an import: where the logins go,
 * that agents can use them, what they replace, and the macOS prompt if one can open.
 */
export function BrowserLoginImportConsent({
  cover,
  login,
  className,
}: {
  cover: BrowserLoginImportCover;
  login: LoginOriginChoice &
    Pick<BrowserLoginImport, "imported" | "keepInSync" | "setKeepInSync" | "notice">;
  className?: string;
}) {
  const locale = useLocale();
  const syncId = useId();
  return (
    <div
      data-slot="browser-login-import-consent"
      className={cn("flex min-w-0 flex-col gap-2.5 text-small-body", className)}
    >
      <p className="text-pretty text-muted-foreground">
        {facts(cover, loginBrowserName(login.browser), locale)}
      </p>
      {/* The dialog shows its own selector, because the sites belong to one source profile. */}
      {cover.kind !== "sites" && <BrowserLoginSourceSelect login={login} />}
      {!login.imported && (
        <Field orientation="horizontal">
          <Checkbox
            id={syncId}
            checked={login.keepInSync}
            disabled={login.busy}
            onCheckedChange={checked => login.setKeepInSync(checked === true)}
          />
          <FieldLabel htmlFor={syncId}>
            {m.browser_login_import_keep_in_sync({}, { locale })}
          </FieldLabel>
        </Field>
      )}
      {login.notice && <BrowserLoginMacosNotice browser={login.browser} />}
    </div>
  );
}

/** Shown before each click that can open the macOS prompt. */
export function BrowserLoginMacosNotice({ browser: id }: { browser: string }) {
  const locale = useLocale();
  const browser = loginBrowserName(id);
  return (
    <Alert variant="info" role="note">
      <Info aria-hidden />
      <AlertDescription>
        {m.browser_login_import_macos_notice({ browser }, { locale })}
      </AlertDescription>
    </Alert>
  );
}

/** The browser and its profile. Each selector appears only if there is a choice. */
export function BrowserLoginSourceSelect({ login }: { login: LoginOriginChoice }) {
  const locale = useLocale();
  const hintId = useId();
  if (!login.browsers && !login.sources) return null;
  const browser = loginBrowserName(login.browser);
  const namesDiffer = login.sources !== undefined && profileNamesCanDiffer(login.browser);
  return (
    <div className="flex flex-wrap items-center gap-2">
      {login.browsers && (
        <LoginSelect
          label={m.browser_login_import_source_browser({}, { locale })}
          items={login.browsers.map(id => ({ value: id, label: loginBrowserName(id) }))}
          value={login.browser}
          disabled={login.busy}
          onChange={login.chooseBrowser}
        />
      )}
      {login.sources && (
        <LoginSelect
          label={m.browser_login_import_chrome_profile({ browser }, { locale })}
          items={login.sources.map(({ id, name }) => ({ value: id, label: name }))}
          value={login.source}
          disabled={login.busy}
          describedBy={namesDiffer ? hintId : undefined}
          onChange={login.chooseSource}
        />
      )}
      {namesDiffer && (
        <p id={hintId} className="w-full text-pretty text-form-label text-muted-foreground">
          {m.browser_login_import_profile_names_differ({ browser }, { locale })}
        </p>
      )}
    </div>
  );
}

function LoginSelect({
  label,
  items,
  value,
  disabled,
  describedBy,
  onChange,
}: {
  label: string;
  items: { value: string; label: string }[];
  value: string | undefined;
  disabled: boolean;
  describedBy?: string;
  onChange: (value: string) => void;
}) {
  return (
    <Select
      items={items}
      value={value ?? null}
      disabled={disabled}
      onValueChange={next => {
        if (next) onChange(next);
      }}
    >
      <SelectTrigger size="sm" aria-label={label} aria-describedby={describedBy}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {items.map(item => (
          <SelectItem key={item.value} value={item.value}>
            {item.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

export function BrowserLoginImportProgress({
  phase,
  browser: id,
}: {
  phase: BrowserLoginImportPhase;
  browser: string;
}) {
  const locale = useLocale();
  const browser = loginBrowserName(id);
  if (phase !== "prompt" && phase !== "importing") return null;
  const asks = phase === "prompt";
  return (
    <p
      role="status"
      className={cn(
        "flex items-center gap-2 text-small-body",
        asks ? "font-medium text-fg" : "text-muted-foreground"
      )}
    >
      <Spinner aria-hidden className="size-3.5" />
      {asks
        ? m.browser_login_import_allow_in_prompt({}, { locale })
        : m.browser_login_import_importing({ browser }, { locale })}
    </p>
  );
}

/** Opens the macOS page where the operator allows the folder of a browser to CompozyOS. */
export function BrowserLoginFolderSettings() {
  const locale = useLocale();
  return (
    <Button
      nativeButton={false}
      render={
        <a
          aria-label={m.browser_login_import_open_system_settings({}, { locale })}
          href={FOLDER_SETTINGS_URL}
        />
      }
      size="sm"
      variant="secondary"
    >
      {m.browser_login_import_open_system_settings({}, { locale })}
      <ExternalLink aria-hidden className="size-3.5" />
    </Button>
  );
}

export function BrowserLoginImportFailureAlert({
  failure,
  browser,
  host,
}: {
  failure: BrowserLoginImportFailure | undefined;
  /** The browser that the import reads. */
  browser: string;
  /** The site of a sign-in request. */
  host?: string;
}) {
  const locale = useLocale();
  if (!failure) return null;
  return (
    <Alert variant="warning">
      <AlertTriangle aria-hidden />
      <AlertTitle>{loginImportFailureText(failure, locale, { source: browser, host })}</AlertTitle>
      {folderIsBlocked(failure) && (
        <AlertActions>
          <BrowserLoginFolderSettings />
        </AlertActions>
      )}
    </Alert>
  );
}
