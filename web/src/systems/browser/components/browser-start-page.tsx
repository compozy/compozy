import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { QuickLinks } from "./browser-start-links";
import { useState } from "react";
import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Empty,
  foldSearchText,
  searchTextIncludes,
  ListGroup,
  Pill,
  ListingRow,
  ListingRowSkeleton,
  formatRelativeTime,
  useRelativeTick,
} from "@compozy/ui";
import { AlertCircle, Globe, History, KeyRound, ServerIcon, Upload } from "@compozy/ui/icons";
import { AddressField } from "./browser-start-address";
import { browserLocation } from "../lib/browser-address";
import type { BrowserPageNeed } from "../lib/browser-page-need";
import { BrowserStartTabs, type StartTab } from "./browser-start-tabs";
import { EngineProgress, HostSetup } from "./engine-status";

export interface StartLink {
  project?: string;
  owner?: string;
  title: string;
  url: string;
  detail: string;
}
export interface StartProps {
  tabs: StartTab[];
  servers: StartLink[];
  recent: StartLink[];
  profiles: { id: string; name: string }[];
  profile: string;
  initialUrl?: string;
  searchUrl?: string;
  readOnly?: boolean;
  focused?: boolean;
  loading?: boolean;
  noProject?: boolean;
  opening?: boolean;
  listError?: boolean;
  desktopDisconnected?: boolean;
  error?: string;
  openError?: string;
  onEdit?: () => void;
  setup?: string;
  installing?: { bytes_downloaded: number; bytes_total: number };
  queued?: boolean;
  limit?: boolean;
  /** The number of tabs that stayed open after the last close. */
  closeFailures?: number;
  onProfile: (value: string) => void;
  onOpen: (url: string, owner?: string) => void;
  onClose: (ids: string[]) => void;
  onOpenTab: (id: string) => void;
  onJournal: (tabId?: string, kind?: string) => void;
  onSettings: () => void;
  onRetry: () => void;
  onReload: () => void;
  onChoose?: () => void;
  profileAction?: React.ReactNode;
  /** The offer to import the browser logins, or the result of that import. */
  loginImport?: React.ReactNode;
}
export function BrowserStartPage(props: StartProps) {
  const locale = useLocale();

  const [input, setInput] = useState(props.initialUrl ?? "");

  const term = foldSearchText(input.trim());
  const matches = (item: StartTab | StartLink) =>
    [item.title, browserLocation(item.url).path, "session" in item ? item.session : ""].some(s =>
      searchTextIncludes(s ?? "", term)
    );

  const first = !props.tabs.length && !props.loading && !props.listError;
  if (props.noProject)
    return (
      <Empty
        titleAs="h2"
        icon={Globe}
        title={m.browser_choose_a_project_to_use_browser({}, { locale })}
        action={
          props.onChoose && (
            <Button onClick={props.onChoose}>{m.browser_choose_project({}, { locale })}</Button>
          )
        }
      />
    );
  return (
    <div className="min-h-0 flex-1 overflow-y-auto bg-canvas [container-type:size]">
      <div
        className="mx-auto flex min-h-full w-full max-w-3xl flex-col gap-8 px-6 pt-10 pb-10"
        style={{ paddingTop: first ? "18cqh" : undefined }}
      >
        <div className="sticky top-0 z-10 bg-canvas py-2">
          <AddressField
            {...props}
            input={input}
            onInput={value => {
              props.onEdit?.();
              setInput(value);
            }}
            tabs={props.tabs.filter(matches)}
            recent={props.recent.filter(matches)}
            servers={props.servers.filter(matches)}
          />
        </div>
        <PagesThatNeedYou {...props} />
        <EngineNotice {...props} />
        {props.loginImport}
        <StartResults {...props} first={first} />
        {!props.readOnly && (
          <>
            <QuickLinks
              icon={ServerIcon}
              title={m.browser_dev_servers_2({}, { locale })}
              links={props.servers}
              onOpen={props.onOpen}
            />
            <QuickLinks
              icon={History}
              title={m.browser_recent({}, { locale })}
              links={props.recent}
              onOpen={props.onOpen}
              onJournal={() => props.onJournal(undefined, "navigate")}
            />
          </>
        )}
      </div>
    </div>
  );
}

const NEED_ICONS = { sign_in: KeyRound, dialog: AlertCircle, file: Upload };

function needTitle(need: BrowserPageNeed, agent: string, locale: Locale) {
  if (need === "dialog") return m.browser_agent_needs_you_to_answer_a_dialog({ agent }, { locale });
  if (need === "file") return m.browser_agent_needs_you_to_choose_a_file({ agent }, { locale });
  return m.browser_agent_needs_you_to_sign_in({ agent }, { locale });
}

function PagesThatNeedYou(props: StartProps) {
  const locale = useLocale();

  const [expanded, setExpanded] = useState(false);
  const needs = props.tabs.flatMap(tab => (tab.need ? [{ ...tab, need: tab.need }] : []));
  const now = useRelativeTick(needs.map(tab => tab.deadline ?? "").join());
  return (
    <>
      {needs.length > 0 && (
        <ListGroup
          label={m.browser_needs_you({}, { locale })}
          count={needs.length}
          actions={
            needs.length > 3 && (
              <Button size="sm" variant="ghost" onClick={() => setExpanded(!expanded)}>
                {expanded
                  ? m.browser_show_less({}, { locale })
                  : m.browser_show_all_count({ count: needs.length }, { locale })}
              </Button>
            )
          }
        >
          {needs.slice(0, expanded ? undefined : 3).map(tab => {
            const NeedIcon = NEED_ICONS[tab.need];
            return (
              <ListingRow key={tab.id} interactive={false} className="flex-nowrap bg-attn-tint">
                <ListingRow.Icon>
                  <NeedIcon className="size-4 text-attn" />
                </ListingRow.Icon>
                <ListingRow.Main>
                  <ListingRow.Title className="whitespace-normal">
                    {needTitle(tab.need, tab.session || m.browser_an_agent({}, { locale }), locale)}
                  </ListingRow.Title>
                  <ListingRow.Description className="whitespace-normal">
                    {tab.deadline
                      ? m.browser_host_expires_time(
                          {
                            host: browserLocation(tab.url).host,
                            time: formatRelativeTime(tab.deadline, now, locale),
                          },
                          { locale }
                        )
                      : browserLocation(tab.url).host}
                  </ListingRow.Description>
                </ListingRow.Main>
                <ListingRow.Trail className="flex items-center gap-2">
                  {tab.project && <Pill size="xs">{tab.project}</Pill>}
                  <Button size="sm" onClick={() => props.onOpenTab(tab.id)}>
                    {m.browser_open_tab({}, { locale })}
                  </Button>
                </ListingRow.Trail>
              </ListingRow>
            );
          })}
        </ListGroup>
      )}
    </>
  );
}
function EngineNotice(props: StartProps) {
  const locale = useLocale();

  if (props.readOnly)
    return (
      <Alert variant="info">
        <AlertTitle>
          {m.browser_all_profiles_is_read_only_choose_a_profile({}, { locale })}
        </AlertTitle>
        {props.profileAction ?? (
          <Button
            variant="secondary"
            size="sm"
            className="justify-self-start"
            onClick={props.onChoose}
          >
            {m.browser_choose_profile({}, { locale })}
          </Button>
        )}
      </Alert>
    );
  if (props.limit) return null;
  if (props.setup) return <HostSetup command={props.setup} cause={props.error} />;
  if (props.error)
    return (
      <Alert variant="destructive">
        <AlertCircle />
        <AlertTitle>{m.browser_browser_is_unavailable({}, { locale })}</AlertTitle>
        <AlertDescription>{props.error}</AlertDescription>
        <AlertActions className="justify-start">
          <Button size="sm" variant="secondary" onClick={props.onRetry}>
            {m.browser_retry({}, { locale })}
          </Button>
          <Button size="sm" variant="ghost" onClick={props.onSettings}>
            {m.browser_open_settings({}, { locale })}
          </Button>
        </AlertActions>
      </Alert>
    );
  if (props.installing)
    return (
      <Alert role="status">
        <EngineProgress {...props.installing} />
        {props.queued && (
          <AlertDescription>
            {m.browser_opens_when_the_browser_is_ready({}, { locale })}
          </AlertDescription>
        )}
      </Alert>
    );
  if (props.desktopDisconnected)
    return (
      <Alert variant="info" role="status">
        <AlertDescription>{m.browser_desktop_socket_unavailable({}, { locale })}</AlertDescription>
      </Alert>
    );
  return null;
}
function StartResults(props: StartProps & { first: boolean }) {
  const locale = useLocale();

  if (props.loading)
    return (
      <ListGroup label={m.browser_open_tabs({}, { locale })}>
        <ListingRowSkeleton count={3} />
      </ListGroup>
    );
  const failures = props.closeFailures ?? 0;
  const blank = props.first && !props.readOnly && !props.error && !props.installing && !props.setup;
  return (
    <>
      {props.listError && (
        <Alert variant="destructive">
          <AlertCircle />
          <AlertTitle>{m.browser_tabs_could_not_load({}, { locale })}</AlertTitle>
          <AlertActions className="justify-start">
            <Button size="sm" variant="secondary" onClick={props.onReload}>
              {m.browser_retry({}, { locale })}
            </Button>
          </AlertActions>
        </Alert>
      )}
      {props.limit && (
        <Alert variant="warning">
          <AlertTitle>{m.browser_tab_limit_reached_close_a_tab_to_open({}, { locale })}</AlertTitle>
        </Alert>
      )}
      {props.tabs.length > 0 && (
        <BrowserStartTabs {...props}>
          {failures > 0 && (
            <Alert variant="warning">
              <AlertTitle>
                {failures === 1
                  ? m.browser_1_tab_could_not_close({}, { locale })
                  : m.browser_count_tabs_could_not_close({ count: failures }, { locale })}
              </AlertTitle>
            </Alert>
          )}
        </BrowserStartTabs>
      )}
      {blank && props.servers.length + props.recent.length === 0 && (
        <p className="text-center text-small-body text-muted-foreground">
          {m.browser_open_a_page_or_let_an_agent_open({}, { locale })}
        </p>
      )}
    </>
  );
}
