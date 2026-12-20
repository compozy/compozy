import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import {
  Button,
  Empty,
  ListGroup,
  ListingRow,
  NativeSelect,
  Pill,
  Progress,
  Spinner,
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
  toast,
  useTopbarSlot,
} from "@compozy/ui";
import { Globe, History, ServerIcon, Settings, ArrowRight, AlertCircle } from "@compozy/ui/icons";
import { useBrowserTabs } from "../hooks/use-browser-tabs";
import { useBrowserProfiles } from "../hooks/use-browser-profiles";
import { useBrowserDevServers } from "../hooks/use-browser-dev-servers";
import { useBrowserEngine } from "../hooks/use-browser-engine";
import { useBrowserJournal } from "../hooks/use-browser-journal";
import { browserAddress } from "../lib/browser-address";
import { BrowserApiError } from "../adapters/browser-http";
import type { BrowserWindowAppProps, BrowserStatus, BrowserTab } from "../types";
import { HostSetup } from "./engine-status";

export function BrowserStartView(props: BrowserWindowAppProps) {
  const locale = useLocale();

  const [profile, setProfile] = useState("default");
  const engine = useBrowserEngine(props);
  const tabs = useBrowserTabs(props);
  const profiles = useBrowserProfiles(props, !props.readOnly);
  const open = (input: string) => {
    const url = browserAddress(input, props.searchUrl);
    if (!url) {
      toast.error(m.browser_enter_an_http_or_https_address({}, { locale }));
      return;
    }
    if (props.readOnly || tabs.open.isPending) return;
    tabs.open.mutate(
      {
        url,
        browser_profile: profile,
        ephemeral: profile === "incognito",
        reuse_existing: true,
        reveal: true,
        runtime: props.defaultRuntime ?? "auto",
        viewport: props.defaultViewport ?? { mode: "fill", width: 0, height: 0 },
      },
      {
        onSuccess: result => {
          if ("tab_id" in result) props.onOpenTab(result.tab_id);
        },
      }
    );
  };
  useTopbarSlot({
    glyph: <Globe />,
    crumb: m.browser_browser({}, { locale }),
    count: tabs.isPending ? undefined : tabs.tabs.length,
    actions: (
      <Button size="sm" variant="ghost" onClick={props.onOpenSettings}>
        <Settings />
        {m.browser_browser_settings({}, { locale })}
      </Button>
    ),
    toolbar: (
      <form
        className="flex w-full items-center gap-2"
        onSubmit={event => {
          event.preventDefault();
          open(String(new FormData(event.currentTarget).get("address") ?? ""));
        }}
      >
        <NativeSelect
          size="sm"
          aria-label={m.browser_browser_profile({}, { locale })}
          value={profile}
          onChange={event => setProfile(event.target.value)}
          disabled={props.readOnly}
        >
          <option value="default">{m.browser_default({}, { locale })}</option>
          {profiles.profiles.map(
            p =>
              p.id !== "default" &&
              p.id !== "incognito" && (
                <option value={p.id} key={p.id}>
                  {p.name}
                </option>
              )
          )}
          <option value="incognito">{m.browser_incognito({}, { locale })}</option>
        </NativeSelect>
        <InputGroup className="min-w-40 flex-1 bg-sunken">
          <InputGroupAddon>
            <Globe />
          </InputGroupAddon>
          <InputGroupInput
            name="address"
            aria-label={m.browser_address({}, { locale })}
            placeholder={m.browser_search_or_enter_an_address({}, { locale })}
            defaultValue={props.initialUrl}
            disabled={props.readOnly}
          />
        </InputGroup>
        <Button type="submit" size="sm" disabled={props.readOnly || tabs.open.isPending}>
          <ArrowRight />
          {m.browser_open({}, { locale })}
        </Button>
      </form>
    ),
  });
  return (
    <div className="@container min-h-0 flex-1 overflow-y-auto">
      <EngineNotice
        engine={engine.data?.engine}
        busy={tabs.open.isPending || engine.install.isPending}
        error={tabs.open.error ?? engine.install.error ?? engine.error}
        install={props.readOnly ? undefined : () => engine.install.mutate()}
      />
      <div className="mx-auto grid w-full max-w-6xl gap-8 p-6 @3xl:grid-cols-[1.2fr_1fr] @3xl:p-10">
        <section className="min-w-0">
          <ListGroup
            label={m.browser_live_browser_tabs({}, { locale })}
            count={tabs.tabs.length}
            actions={
              <Button size="sm" variant="ghost" onClick={props.onOpenJournal}>
                <History />
                {m.browser_workspace_journal({}, { locale })}
              </Button>
            }
          >
            {tabs.isPending ? (
              <Spinner />
            ) : (
              <LiveTabs tabs={tabs.tabs} error={tabs.error} onOpenTab={props.onOpenTab} />
            )}
            {tabs.hasNextPage && (
              <Button
                variant="ghost"
                disabled={tabs.isFetchingNextPage}
                onClick={() => void tabs.fetchNextPage()}
              >
                {m.browser_more_tabs({}, { locale })}
              </Button>
            )}
          </ListGroup>
        </section>
        <QuickLinks scope={props} open={open} />
      </div>
    </div>
  );
}
function LiveTabs({
  tabs,
  error,
  onOpenTab,
}: {
  tabs: BrowserTab[];
  error: Error | null;
  onOpenTab: (id: string) => void;
}) {
  const locale = useLocale();

  if (error)
    return (
      <Empty
        icon={AlertCircle}
        title={m.browser_couldnt_load_browser_tabs({}, { locale })}
        description={error.message}
      />
    );
  if (!tabs.length)
    return (
      <Empty
        icon={Globe}
        title={m.browser_no_live_browser_tabs({}, { locale })}
        description={m.browser_enter_an_address_or_open_a_dev_server({}, { locale })}
      />
    );
  return tabs.map(tab => (
    <ListingRow key={tab.tab_id} interactive={false}>
      <ListingRow.Icon>
        <Globe className="size-4" />
      </ListingRow.Icon>
      <ListingRow.Main>
        <ListingRow.Title>{tab.title || tab.url}</ListingRow.Title>
        <ListingRow.Description>{tab.url}</ListingRow.Description>
        <ListingRow.Meta>
          <Pill tone={tab.control.login_req_id ? "attn" : "neutral"} form="plain">
            <Pill.Dot />
            {tab.control.login_req_id
              ? m.browser_needs_you({}, { locale })
              : m.browser_live_2({}, { locale })}
          </Pill>
          {tab.browser_profile} · {tab.runtime}
        </ListingRow.Meta>
      </ListingRow.Main>
      <Button variant="secondary" size="sm" onClick={() => onOpenTab(tab.tab_id)}>
        {m.browser_view_tab({}, { locale })}
      </Button>
    </ListingRow>
  ));
}
function EngineNotice({
  engine,
  error,
  install,
  busy,
}: {
  engine?: BrowserStatus["engine"];
  error?: Error | null;
  install?: () => void;
  busy: boolean;
}) {
  const locale = useLocale();

  if (error instanceof BrowserApiError && error.code === "browser_host_setup_required")
    return <HostSetup cause={error.message} command={error.remediation || undefined} />;
  if (error)
    return (
      <Empty
        icon={AlertCircle}
        title={m.browser_browser_unavailable({}, { locale })}
        description={error.message}
      />
    );
  if (engine?.state === "installing") {
    const value = engine.bytes_total ? (engine.bytes_downloaded * 100) / engine.bytes_total : null;
    return (
      <div role="status" className="mx-auto max-w-md space-y-3 p-5">
        {m.browser_installing_chromium({}, { locale })}
        {engine.bytes_total > 0 && (
          <p className="text-meta tabular-nums">
            {Math.round(engine.bytes_downloaded / 1048576).toLocaleString(locale)}{" "}
            {m.browser_mb_of({}, { locale })}{" "}
            {Math.ceil(engine.bytes_total / 1048576).toLocaleString(locale)} MB
          </p>
        )}
        <Progress aria-label={m.browser_installing_chromium({}, { locale })} value={value} />
      </div>
    );
  }
  if (busy)
    return (
      <div role="status" className="flex items-center gap-2 p-4">
        <Spinner />
        {m.browser_opening_browser({}, { locale })}
      </div>
    );
  if (install && engine?.state === "failed")
    return <Button onClick={install}>{m.browser_retry_installation({}, { locale })}</Button>;
  return null;
}
function QuickLinks({
  scope,
  open,
}: {
  scope: BrowserWindowAppProps;
  open: (url: string) => void;
}) {
  const locale = useLocale();

  const servers = useBrowserDevServers(scope);
  const recent = useBrowserJournal(scope, { limit: 30 });
  const urls = new Set<string>();
  for (const { url } of recent.entries) {
    if (/^https?:\/\//i.test(url)) urls.add(url);
    if (urls.size === 6) break;
  }
  const links = Array.from(urls);
  return (
    <section className="min-w-0 space-y-6">
      <ListGroup
        label={m.browser_dev_servers_2({}, { locale })}
        count={servers.data?.servers?.length ?? 0}
      >
        {servers.data?.servers?.map(server => (
          <QuickLink
            key={server.url}
            url={server.url}
            label={server.label}
            disabled={scope.readOnly}
            open={open}
          />
        ))}
        <EmptyLinks
          pending={servers.isPending}
          error={servers.error}
          empty={!servers.data?.servers?.length}
          label={m.browser_dev_servers({}, { locale })}
        />
      </ListGroup>
      <ListGroup label={m.browser_recent_urls_2({}, { locale })}>
        {links.map(url => (
          <QuickLink key={url} url={url} disabled={scope.readOnly} open={open} />
        ))}
        <EmptyLinks
          pending={recent.isPending}
          error={recent.error}
          empty={!links.length}
          label={m.browser_recent_urls({}, { locale })}
        />
      </ListGroup>
    </section>
  );
}
function EmptyLinks({
  pending,
  error,
  empty,
  label,
}: {
  pending: boolean;
  error: Error | null;
  empty: boolean;
  label: string;
}) {
  const locale = useLocale();

  if (pending) return <Spinner />;
  if (!empty) return null;
  return (
    <Empty
      icon={History}
      title={
        (error ? m.browser_couldnt_load({}, { locale }) : m.browser_no({}, { locale })) + label
      }
      description={error?.message}
    />
  );
}
function QuickLink({
  url,
  label,
  disabled,
  open,
}: {
  url: string;
  label?: string;
  disabled?: boolean;
  open: (url: string) => void;
}) {
  const locale = useLocale();

  return (
    <ListingRow interactive={false}>
      <ListingRow.Icon>
        {label ? <ServerIcon className="size-4" /> : <History className="size-4" />}
      </ListingRow.Icon>
      <ListingRow.Main>
        <ListingRow.Title>{label || url}</ListingRow.Title>
        {label && <ListingRow.Description>{url}</ListingRow.Description>}
      </ListingRow.Main>
      <Button size="sm" disabled={disabled} variant="ghost" onClick={() => open(url)}>
        {m.browser_open({}, { locale })}
      </Button>
    </ListingRow>
  );
}
