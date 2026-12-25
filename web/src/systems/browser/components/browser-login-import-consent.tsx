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
  loginDestinationNames,
  loginImportDestinations,
  loginImportFailureText,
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

function facts(cover: BrowserLoginImportCover, locale: Locale) {
  if (cover.kind === "request")
    return m.browser_login_import_facts_request(
      {
        host: cover.host,
        destinations: loginDestinationNames(loginImportDestinations(cover.browserProfile), locale),
      },
      { locale }
    );
  const destinations = loginDestinationNames(loginImportDestinations(), locale);
  if (cover.kind === "sites")
    return m.browser_login_import_facts_sites({ destinations }, { locale });
  return (
    m.browser_login_import_copy_all({}, { locale }) +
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
  login: Pick<
    BrowserLoginImport,
    | "busy"
    | "imported"
    | "keepInSync"
    | "setKeepInSync"
    | "notice"
    | "sources"
    | "source"
    | "chooseSource"
  >;
  className?: string;
}) {
  const locale = useLocale();
  const syncId = useId();
  return (
    <div
      data-slot="browser-login-import-consent"
      className={cn("flex min-w-0 flex-col gap-2.5 text-small-body", className)}
    >
      <p className="text-pretty text-muted-foreground">{facts(cover, locale)}</p>
      {/* The dialog shows its own selector, because the sites belong to one Chrome profile. */}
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
      {login.notice && <BrowserLoginMacosNotice />}
    </div>
  );
}

/** Shown before each click that can open the macOS prompt. */
export function BrowserLoginMacosNotice() {
  const locale = useLocale();
  return (
    <Alert variant="info" role="note">
      <Info aria-hidden />
      <AlertDescription>{m.browser_login_import_macos_notice({}, { locale })}</AlertDescription>
    </Alert>
  );
}

export function BrowserLoginSourceSelect({
  login,
}: {
  login: Pick<BrowserLoginImport, "busy" | "sources" | "source" | "chooseSource">;
}) {
  const locale = useLocale();
  if (!login.sources) return null;
  return (
    <Select
      items={login.sources.map(item => ({ value: item.id, label: item.name }))}
      value={login.source ?? null}
      disabled={login.busy}
      onValueChange={id => {
        if (id) login.chooseSource(id);
      }}
    >
      <SelectTrigger size="sm" aria-label={m.browser_login_import_chrome_profile({}, { locale })}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {login.sources.map(item => (
          <SelectItem key={item.id} value={item.id}>
            {item.name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

export function BrowserLoginImportProgress({ phase }: { phase: BrowserLoginImportPhase }) {
  const locale = useLocale();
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
        : m.browser_login_import_importing({}, { locale })}
    </p>
  );
}

/** Opens the macOS page where the operator allows the Chrome folder to CompozyOS. */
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
  host,
}: {
  failure: BrowserLoginImportFailure | undefined;
  /** The site of a sign-in request. */
  host?: string;
}) {
  const locale = useLocale();
  if (!failure) return null;
  return (
    <Alert variant="warning">
      <AlertTriangle aria-hidden />
      <AlertTitle>{loginImportFailureText(failure, locale, host)}</AlertTitle>
      {folderIsBlocked(failure) && (
        <AlertActions>
          <BrowserLoginFolderSettings />
        </AlertActions>
      )}
    </Alert>
  );
}
