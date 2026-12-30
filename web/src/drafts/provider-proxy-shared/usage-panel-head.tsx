import { ChartGantt, List, RefreshCw, Search, Settings, X } from "@compozy/ui/icons";
import { useRef } from "react";

import {
  Button,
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
  Spinner,
  Tabs,
  TabsList,
  TabsTrigger,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  TopbarOverflowIcon,
  cn,
} from "@compozy/ui";

import type { UsageAccountsModel } from "./hooks/use-usage-accounts";
import { providerName } from "./model";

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

function PanelMenu({ model }: { model: UsageAccountsModel }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button aria-label="Usage options" size="icon-sm" variant="quiet">
            <TopbarOverflowIcon aria-hidden="true" />
          </Button>
        }
      />
      <DropdownMenuContent align="end" className="w-60">
        <DropdownMenuCheckboxItem
          checked={model.namesHidden}
          onCheckedChange={model.setNamesHidden}
        >
          Hide account names
        </DropdownMenuCheckboxItem>
        <DropdownMenuCheckboxItem
          checked={model.byNextReset}
          onCheckedChange={model.setByNextReset}
        >
          Sort by next reset
        </DropdownMenuCheckboxItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem>
          <Icon as={Settings} />
          {model.direct ? "Usage settings" : "Provider proxy settings"}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function SearchField({ model, onClose }: { model: UsageAccountsModel; onClose: () => void }) {
  return (
    <InputGroup className="flex-1">
      <InputGroupAddon>
        <Search aria-hidden="true" />
      </InputGroupAddon>
      <InputGroupInput
        aria-label="Search accounts"
        autoFocus
        onChange={event => model.setQuery(event.currentTarget.value)}
        onKeyDown={event => {
          if (event.key !== "Escape") return;
          // Esc closes the search only, not the popover around it.
          event.stopPropagation();
          onClose();
        }}
        placeholder="Search accounts"
        value={model.query ?? ""}
      />
      <InputGroupAddon align="inline-end">
        <InputGroupButton aria-label="Close search" onClick={onClose} size="icon-xs">
          <X />
        </InputGroupButton>
      </InputGroupAddon>
    </InputGroup>
  );
}

export function UsagePanelHead({
  model,
  title,
  hasAccounts,
}: {
  model: UsageAccountsModel;
  title: React.ReactNode;
  hasAccounts: boolean;
}) {
  const headRef = useRef<HTMLElement>(null);
  const searching = model.query !== null;
  const closeSearch = () => {
    model.setQuery(null);
    // The field leaves with the focus in it: hand the focus back to the button that opened it.
    requestAnimationFrame(() =>
      headRef.current?.querySelector<HTMLElement>('[data-slot="usage-search"]')?.focus()
    );
  };
  return (
    <header className="flex min-h-12 shrink-0 items-center gap-1 px-4 pt-2 pb-1" ref={headRef}>
      {searching ? (
        <SearchField model={model} onClose={closeSearch} />
      ) : (
        <>
          <span className="min-w-0 flex-1">{title}</span>
          {hasAccounts ? (
            <HeadButton
              data-slot="usage-search"
              label="Search accounts"
              onClick={() => model.setQuery("")}
            >
              <Icon as={Search} className="size-4" />
            </HeadButton>
          ) : null}
        </>
      )}
      {model.proxy === "offline" || model.empty ? null : (
        <HeadButton
          aria-busy={model.reading > 0 || undefined}
          disabled={model.reading > 0 || model.proxy === "loading"}
          label="Refresh"
          onClick={() => model.refresh()}
        >
          {model.reading > 0 ? (
            <Spinner aria-hidden="true" className="size-4" />
          ) : (
            <Icon as={RefreshCw} className="size-4" />
          )}
        </HeadButton>
      )}
      {model.empty ? null : <PanelMenu model={model} />}
    </header>
  );
}

/** One tab for each provider with usage, with its mark and number of accounts. */
export function ProviderTabs({ model }: { model: UsageAccountsModel }) {
  return (
    <Tabs onValueChange={value => model.setTab(String(value))} value={model.tab}>
      <TabsList aria-label="Providers" className="w-full gap-2 px-3 [scrollbar-width:none]">
        <TabsTrigger count={model.accounts.length} value="all">
          All
        </TabsTrigger>
        {model.pools.map(pool => (
          <TabsTrigger count={pool.accounts.length} key={pool.provider} value={pool.provider}>
            <span className="flex items-center gap-1.5">
              <KindIcon aria-hidden="true" kind={pool.provider} tone="default" />
              {providerName(pool.provider)}
            </span>
          </TabsTrigger>
        ))}
      </TabsList>
    </Tabs>
  );
}

export function ControlLine({
  model,
  both,
}: {
  model: UsageAccountsModel;
  /** The window shows accounts and reset windows side by side when it has the room. */
  both: boolean;
}) {
  const windows = model.view === "windows";
  return (
    <div className="flex min-h-12 shrink-0 items-center gap-2 px-4 py-2">
      <span className={cn("text-small-body font-medium text-fg", both && "@4xl/usage:hidden")}>
        {windows ? "Reset windows" : "Remaining · resets in"}
      </span>
      {both ? (
        <span className="hidden text-small-body font-medium text-fg @4xl/usage:inline">
          Remaining · resets in
        </span>
      ) : null}
      <PillGroup
        aria-label="Limit period"
        className="ms-auto"
        items={[
          { value: "week", label: "Weekly" },
          { value: "session", label: "5 hours" },
        ]}
        onChange={model.setPeriod}
        value={model.period}
      />
      <span className={cn("contents", both && "@4xl/usage:hidden")}>
        <HeadButton
          label={windows ? "Show accounts" : "Show reset windows"}
          onClick={() => model.setView(windows ? "accounts" : "windows")}
        >
          <Icon as={windows ? List : ChartGantt} className="size-4" />
        </HeadButton>
      </span>
    </div>
  );
}
