import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import {
  Alert,
  AlertActions,
  AlertTitle,
  Button,
  Checkbox,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  SearchInput,
  Spinner,
  useVirtualList,
  VirtualList,
} from "@compozy/ui";
import { AlertTriangle } from "@compozy/ui/icons";
import { useState } from "react";
import type { BrowserLoginImport } from "../hooks/use-browser-login-import";
import {
  canRetryImport,
  folderIsBlocked,
  importSitesText,
  loginBrowserName,
  loginImportFailureText,
} from "../lib/browser-login-import";
import type { BrowserLoginSite } from "../types";
import {
  BrowserLoginImportConsent,
  BrowserLoginFolderSettings,
  BrowserLoginImportFailureAlert,
  BrowserLoginSourceSelect,
} from "./browser-login-import-consent";

/** Limits an import to the sites that the operator selects. It closes when the import starts. */
export function BrowserLoginImportSites({ login }: { login: BrowserLoginImport }) {
  const locale = useLocale();
  return (
    <Dialog
      open={login.sites.open}
      onOpenChange={open => {
        if (!open && !login.sites.locked) login.sites.close();
      }}
    >
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{m.browser_login_import_choose_sites({}, { locale })}</DialogTitle>
        </DialogHeader>
        <BrowserLoginSourceSelect login={login} />
        <SitesBody key={`${login.browser}/${login.source ?? ""}`} login={login} />
      </DialogContent>
    </Dialog>
  );
}

function SitesBody({ login }: { login: BrowserLoginImport }) {
  const locale = useLocale();
  const { sites } = login;
  if (sites.error)
    return (
      <Alert variant="warning">
        <AlertTriangle aria-hidden />
        <AlertTitle>
          {loginImportFailureText(sites.error, locale, { source: login.browser })}
        </AlertTitle>
        {canRetryImport(sites.error) && (
          <AlertActions>
            {folderIsBlocked(sites.error) && <BrowserLoginFolderSettings />}
            <Button type="button" size="sm" variant="secondary" onClick={sites.retry}>
              {m.browser_retry({}, { locale })}
            </Button>
          </AlertActions>
        )}
      </Alert>
    );
  if (!sites.items)
    return (
      <p role="status" className="flex items-center gap-2 text-small-body text-muted-foreground">
        <Spinner aria-hidden className="size-3.5" />
        {m.browser_login_import_loading_sites({}, { locale })}
      </p>
    );
  if (!sites.items.length)
    return (
      <p className="text-small-body text-muted-foreground">
        {m.browser_login_import_empty({ browser: loginBrowserName(login.browser) }, { locale })}
      </p>
    );
  return <SiteChoice login={login} items={sites.items} />;
}

function SiteChoice({ login, items }: { login: BrowserLoginImport; items: BrowserLoginSite[] }) {
  const locale = useLocale();
  const [search, setSearch] = useState("");
  const [changed, setChanged] = useState<ReadonlyMap<string, boolean>>(() => new Map());
  const isSelected = (item: BrowserLoginSite) => changed.get(item.site) ?? item.selected;
  const term = search.trim().toLowerCase();
  const shown = term ? items.filter(({ site }) => site.toLowerCase().includes(term)) : items;
  const shownSelected = shown.filter(isSelected).length;
  const selected = items.flatMap(item => (isSelected(item) ? [item.site] : []));
  function select(targets: readonly BrowserLoginSite[], value: boolean) {
    setChanged(previous => {
      const next = new Map(previous);
      for (const { site } of targets) next.set(site, value);
      return next;
    });
  }
  const { failure } = login;
  return (
    <>
      <div className="flex min-w-0 flex-col gap-2">
        <SearchInput
          value={search}
          onChange={setSearch}
          aria-label={m.browser_login_import_search_sites({}, { locale })}
          placeholder={m.browser_login_import_search_sites({}, { locale })}
        />
        {shown.length > 0 ? (
          <>
            <label className="flex h-8 items-center gap-2 border-b border-line-soft px-2 text-small-body font-medium text-fg">
              <Checkbox
                checked={shownSelected === shown.length}
                indeterminate={shownSelected > 0 && shownSelected < shown.length}
                disabled={login.busy}
                onCheckedChange={checked => select(shown, checked === true)}
              />
              {m.browser_login_import_select_all({}, { locale })}
            </label>
            <SiteList
              items={shown}
              disabled={login.busy}
              isSelected={isSelected}
              onSelect={(item, value) => select([item], value)}
            />
          </>
        ) : (
          <p role="status" className="px-2 py-6 text-center text-small-body text-muted-foreground">
            {m.browser_login_import_no_sites_found({}, { locale })}
          </p>
        )}
      </div>
      <BrowserLoginImportFailureAlert failure={failure} browser={login.browser} />
      <BrowserLoginImportConsent cover={{ kind: "sites" }} login={login} />
      <DialogFooter>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={login.sites.locked}
          onClick={login.sites.close}
        >
          {m.browser_cancel({}, { locale })}
        </Button>
        {selected.length > 0 && canRetryImport(failure) && (
          <Button
            type="button"
            size="sm"
            disabled={login.busy}
            onClick={() => void login.begin({ kind: "sites", sites: selected })}
          >
            {login.phase === "starting" && <Spinner aria-hidden className="size-3.5" />}
            {importSitesText(selected.length, locale)}
          </Button>
        )}
      </DialogFooter>
    </>
  );
}

function SiteList({
  items,
  disabled,
  isSelected,
  onSelect,
}: {
  items: readonly BrowserLoginSite[];
  disabled: boolean;
  isSelected: (item: BrowserLoginSite) => boolean;
  onSelect: (item: BrowserLoginSite, value: boolean) => void;
}) {
  const locale = useLocale();
  const list = useVirtualList({ items, getKey: ({ site }) => site, estimateSize: () => 32 });
  return (
    <VirtualList
      list={list}
      listElement="ul"
      aria-label={m.browser_login_import_choose_sites({}, { locale })}
      className="max-h-72"
      renderItem={item => (
        <label className="flex h-8 min-w-0 items-center gap-2 px-2 text-small-body text-fg">
          <Checkbox
            checked={isSelected(item)}
            disabled={disabled}
            onCheckedChange={checked => onSelect(item, checked === true)}
          />
          <span className="truncate">{item.site}</span>
        </label>
      )}
    />
  );
}
