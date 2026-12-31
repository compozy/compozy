import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { ChartGantt, List, PinOff, RefreshCw, Search, Settings, X } from "@compozy/ui/icons";
import { useRef } from "react";

import {
  Button,
  cn,
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Icon,
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
  KindIcon,
  PillGroup,
  providerKindIconRegistry,
  Spinner,
  Tabs,
  TabsList,
  TabsTrigger,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  TopbarOverflowIcon,
} from "@compozy/ui";

import type { ProviderUsagePanelModel } from "../hooks/use-provider-usage-panel-model";
import { PROVIDER_USAGE_ALL_TAB } from "../lib/groups";
import { sessionPeriodName, type ProviderUsagePeriod } from "../lib/limits";

function HeadButton({
  label,
  children,
  ...props
}: React.ComponentProps<typeof Button> & { label: string }) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button aria-label={label} size="icon-sm" variant="quiet" {...props}>
            {children}
          </Button>
        }
      />
      <TooltipContent side="bottom">{label}</TooltipContent>
    </Tooltip>
  );
}

function PanelMenu({
  model,
  hasRows,
  onOpenSettings,
}: {
  model: ProviderUsagePanelModel;
  hasRows: boolean;
  onOpenSettings?: () => void;
}) {
  const locale = useLocale();
  const pinId = model.unreachablePinId;
  const pinName = pinId === null ? undefined : model.names.get(pinId);
  const unpin = m.web_core_usage_unpin({}, { locale });
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label={m.web_core_usage_options({}, { locale })}
            size="icon-sm"
            variant="quiet"
          >
            <TopbarOverflowIcon aria-hidden="true" />
          </Button>
        }
      />
      <DropdownMenuContent align="end" className="w-60">
        <DropdownMenuCheckboxItem
          checked={model.namesHidden}
          disabled={!hasRows}
          onCheckedChange={model.setNamesHidden}
        >
          {m.web_core_usage_hide_account_names({}, { locale })}
        </DropdownMenuCheckboxItem>
        <DropdownMenuCheckboxItem
          checked={model.byNextReset}
          disabled={!hasRows}
          onCheckedChange={model.setByNextReset}
        >
          {m.web_core_usage_sort_by_next_reset({}, { locale })}
        </DropdownMenuCheckboxItem>
        {/* A row that is gone or cannot be read does not open, so its pin leaves from here. */}
        {pinId === null ? null : (
          <DropdownMenuItem
            aria-label={pinName ? `${unpin}, ${pinName}` : undefined}
            onClick={() => model.togglePin(pinId)}
          >
            <Icon as={PinOff} />
            {unpin}
          </DropdownMenuItem>
        )}
        {onOpenSettings ? (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem onClick={onOpenSettings}>
              <Icon as={Settings} />
              {model.proxy
                ? m.web_core_usage_proxy_settings({}, { locale })
                : m.web_core_usage_settings({}, { locale })}
            </DropdownMenuItem>
          </>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function SearchField({
  model,
  inputRef,
  onClose,
}: {
  model: ProviderUsagePanelModel;
  inputRef: React.Ref<HTMLInputElement>;
  onClose: () => void;
}) {
  const locale = useLocale();
  const label = m.web_core_usage_search_accounts({}, { locale });
  return (
    <InputGroup className="flex-1">
      <InputGroupAddon>
        <Search aria-hidden="true" />
      </InputGroupAddon>
      <InputGroupInput
        aria-label={label}
        autoFocus
        onChange={event => model.setQuery(event.currentTarget.value)}
        onKeyDown={event => {
          if (event.key !== "Escape") return;
          // Esc closes the search only, not the popover around it.
          event.stopPropagation();
          onClose();
        }}
        placeholder={label}
        ref={inputRef}
        value={model.query ?? ""}
      />
      <InputGroupAddon align="inline-end">
        <InputGroupButton
          aria-label={m.web_core_usage_close_search({}, { locale })}
          onClick={onClose}
          size="icon-xs"
        >
          <X />
        </InputGroupButton>
      </InputGroupAddon>
    </InputGroup>
  );
}

function RefreshButton({
  onRefresh,
  refreshing,
  loading,
}: {
  onRefresh: () => void;
  refreshing: boolean;
  loading: boolean;
}) {
  const locale = useLocale();
  return (
    <HeadButton
      aria-busy={refreshing || undefined}
      disabled={refreshing || loading}
      label={m.web_core_refresh({}, { locale })}
      onClick={onRefresh}
    >
      {refreshing ? (
        <Spinner aria-hidden="true" className="size-4" />
      ) : (
        <Icon as={RefreshCw} className="size-4" />
      )}
    </HeadButton>
  );
}

export interface ProviderUsagePanelHeadProps {
  model: ProviderUsagePanelModel;
  title: React.ReactNode;
  /** The search field, for the shortcut that returns the focus to it. */
  searchRef: React.Ref<HTMLInputElement>;
  /** The search field takes the place of the title. */
  searching: boolean;
  /** There are rows to search and sort. */
  hasRows: boolean;
  /** Nothing to list: only the title stays. */
  bare: boolean;
  /** Absent while nothing can answer a refresh. */
  onRefresh?: () => void;
  refreshing: boolean;
  /** The first reading is out, so there is nothing to refresh yet. */
  loading: boolean;
  onOpenSettings?: () => void;
}

/** Title or search field, then Refresh and the options menu. */
export function ProviderUsagePanelHead({
  model,
  title,
  searchRef,
  searching,
  hasRows,
  bare,
  onRefresh,
  refreshing,
  loading,
  onOpenSettings,
}: ProviderUsagePanelHeadProps) {
  const locale = useLocale();
  const headRef = useRef<HTMLElement>(null);
  const searchLabel = m.web_core_usage_search_accounts({}, { locale });
  const closeSearch = () => {
    model.setQuery(null);
    // The field leaves with the focus in it: hand the focus back to the button that opened it, or
    // to the next one when there is nothing left to search.
    requestAnimationFrame(() => {
      const head = headRef.current;
      const opener = head?.querySelector<HTMLElement>('[data-slot="provider-usage-search"]');
      (opener ?? head?.querySelector<HTMLElement>("button:enabled"))?.focus();
    });
  };
  return (
    <header className="flex min-h-12 shrink-0 items-center gap-1 px-4 pt-2 pb-1" ref={headRef}>
      {searching ? (
        <SearchField inputRef={searchRef} model={model} onClose={closeSearch} />
      ) : (
        <>
          <span className="min-w-0 flex-1">{title}</span>
          {hasRows ? (
            <HeadButton
              data-slot="provider-usage-search"
              label={searchLabel}
              onClick={model.openSearch}
            >
              <Icon as={Search} className="size-4" />
            </HeadButton>
          ) : null}
        </>
      )}
      {bare || !onRefresh ? null : (
        <RefreshButton loading={loading} onRefresh={onRefresh} refreshing={refreshing} />
      )}
      {bare ? null : <PanelMenu hasRows={hasRows} model={model} onOpenSettings={onOpenSettings} />}
    </header>
  );
}

/** One tab for each provider with usage, with its mark and number of sign-ins. */
export function ProviderUsageTabs({ model }: { model: ProviderUsagePanelModel }) {
  const locale = useLocale();
  return (
    <Tabs onValueChange={value => model.setTab(String(value))} value={model.tab}>
      <TabsList
        aria-label={m.web_core_providers({}, { locale })}
        className="w-full gap-2 px-3 [scrollbar-width:none]"
      >
        <TabsTrigger count={model.total} value={PROVIDER_USAGE_ALL_TAB}>
          {m.web_core_usage_all({}, { locale })}
        </TabsTrigger>
        {model.tabs.map(({ family, name, count }) => (
          <TabsTrigger count={count} key={family} value={family}>
            <span className="flex items-center gap-1.5">
              <KindIcon
                aria-hidden="true"
                kind={family}
                registry={providerKindIconRegistry}
                tone="default"
              />
              {name}
            </span>
          </TabsTrigger>
        ))}
      </TabsList>
    </Tabs>
  );
}

/** What the list shows, the period, and the change between sign-ins and reset windows. */
export function ProviderUsageControlLine({
  model,
  wide,
}: {
  model: ProviderUsagePanelModel;
  /** The window shows sign-ins and reset windows side by side when it has the room. */
  wide: boolean;
}) {
  const locale = useLocale();
  const windows = model.view === "windows";
  const remaining = m.web_core_usage_remaining_resets_in({}, { locale });
  const periods: Array<{ value: ProviderUsagePeriod; label: string }> = [
    { value: "week", label: m.web_core_usage_weekly({}, { locale }) },
    { value: "session", label: sessionPeriodName(locale) },
  ];
  return (
    <div className="flex min-h-12 shrink-0 items-center gap-2 px-4 py-2">
      <span className={cn("text-small-body font-medium text-fg", wide && "@4xl/usage:hidden")}>
        {windows ? m.web_core_usage_reset_windows({}, { locale }) : remaining}
      </span>
      {wide ? (
        <span className="hidden text-small-body font-medium text-fg @4xl/usage:inline">
          {remaining}
        </span>
      ) : null}
      <PillGroup
        aria-label={m.web_core_usage_limit_period({}, { locale })}
        className="ms-auto"
        items={periods}
        onChange={model.setPeriod}
        value={model.period}
      />
      <span className={cn("contents", wide && "@4xl/usage:hidden")}>
        <HeadButton
          label={
            windows
              ? m.web_core_usage_show_accounts({}, { locale })
              : m.web_core_usage_show_reset_windows({}, { locale })
          }
          onClick={() => model.setView(windows ? "accounts" : "windows")}
        >
          <Icon as={windows ? List : ChartGantt} className="size-4" />
        </HeadButton>
      </span>
    </div>
  );
}
