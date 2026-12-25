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
  foldSearchText,
  searchTextIncludes,
  SearchInput,
  Skeleton,
  SkeletonRegion,
  SkeletonRows,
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

/** The list shows nine rows of 32 px. A longer list scrolls. */
const LIST_ROW = 32;
const LIST_ROWS = 9;
/** Select all is one row, with the 8 px gap to the list. */
const LIST_HEAD = LIST_ROW + 8;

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
  if (sites.items && !sites.items.length)
    return (
      <p className="text-small-body text-muted-foreground">
        {m.browser_login_import_empty({ browser: loginBrowserName(login.browser) }, { locale })}
      </p>
    );
  return <SiteChoice login={login} items={sites.items} />;
}

/**
 * What the import copies and its actions. They stay in place while the list loads, so the dialog
 * keeps its height and the focus stays on a control. `items` is absent until the list arrives.
 */
function SiteChoice({ login, items }: { login: BrowserLoginImport; items?: BrowserLoginSite[] }) {
  const locale = useLocale();
  const [changed, setChanged] = useState<ReadonlyMap<string, boolean>>(() => new Map());
  const isSelected = (item: BrowserLoginSite) => changed.get(item.site) ?? item.selected;
  const selected = (items ?? []).flatMap(item => (isSelected(item) ? [item.site] : []));
  function select(targets: readonly BrowserLoginSite[], value: boolean) {
    setChanged(previous => {
      const next = new Map(previous);
      for (const { site } of targets) next.set(site, value);
      return next;
    });
  }
  const { failure } = login;
  const browser = loginBrowserName(login.browser);
  return (
    <>
      {items ? (
        <SitePicker items={items} disabled={login.busy} isSelected={isSelected} onSelect={select} />
      ) : (
        <SitePickerSkeleton />
      )}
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
        {canRetryImport(failure) && (
          <Button
            type="button"
            size="sm"
            disabled={login.busy || selected.length === 0}
            onClick={() => void login.begin({ kind: "sites", sites: selected })}
          >
            {login.phase === "starting" && <Spinner aria-hidden className="size-3.5" />}
            {selected.length > 0
              ? importSitesText(selected.length, locale)
              : m.browser_login_import_import_from_chrome({ browser }, { locale })}
          </Button>
        )}
      </DialogFooter>
    </>
  );
}

/** A search keeps the height of the complete list, so the dialog does not move under the pointer. */
function SitePicker({
  items,
  disabled,
  isSelected,
  onSelect,
}: {
  items: readonly BrowserLoginSite[];
  disabled: boolean;
  isSelected: (item: BrowserLoginSite) => boolean;
  onSelect: (items: readonly BrowserLoginSite[], value: boolean) => void;
}) {
  const locale = useLocale();
  const [search, setSearch] = useState("");
  const term = foldSearchText(search.trim());
  const shown = term ? items.filter(({ site }) => searchTextIncludes(site, term)) : items;
  const shownSelected = shown.filter(isSelected).length;
  const minHeight = LIST_HEAD + Math.min(items.length, LIST_ROWS) * LIST_ROW;
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <SearchInput
        value={search}
        onChange={setSearch}
        aria-label={m.browser_login_import_search_sites({}, { locale })}
        placeholder={m.browser_login_import_search_sites({}, { locale })}
      />
      <div className="flex min-w-0 flex-col gap-2" style={{ minHeight }}>
        {shown.length > 0 ? (
          <>
            <label className="flex h-8 items-center gap-2 border-b border-line-soft px-2 text-small-body font-medium text-fg">
              <Checkbox
                checked={shownSelected === shown.length}
                indeterminate={shownSelected > 0 && shownSelected < shown.length}
                disabled={disabled}
                onCheckedChange={checked => onSelect(shown, checked === true)}
              />
              {m.browser_login_import_select_all({}, { locale })}
            </label>
            <SiteList
              items={shown}
              disabled={disabled}
              isSelected={isSelected}
              onSelect={(item, value) => onSelect([item], value)}
            />
          </>
        ) : (
          <p role="status" className="m-auto text-center text-small-body text-muted-foreground">
            {m.browser_login_import_no_sites_found({}, { locale })}
          </p>
        )}
      </div>
    </div>
  );
}

/** The shape of a full list, because a browser profile has more sites than the list shows at once. */
function SitePickerSkeleton() {
  const locale = useLocale();
  return (
    <SkeletonRegion
      label={m.browser_login_import_loading_sites({}, { locale })}
      className="flex min-w-0 flex-col gap-2"
    >
      <Skeleton className="h-search w-full" />
      <SkeletonRows
        rowClassName="h-8 flex-row items-center border-b border-line-soft px-2"
        count={1}
      >
        <SiteSkeleton />
      </SkeletonRows>
      <SkeletonRows rowClassName="h-8 flex-row items-center px-2" count={LIST_ROWS}>
        <SiteSkeleton />
      </SkeletonRows>
    </SkeletonRegion>
  );
}

function SiteSkeleton() {
  return (
    <>
      <Skeleton className="size-4 shrink-0 rounded-xs" />
      <Skeleton className="h-3 w-36" />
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
  const list = useVirtualList({ items, getKey: ({ site }) => site, estimateSize: () => LIST_ROW });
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
