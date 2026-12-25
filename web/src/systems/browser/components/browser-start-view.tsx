import { browserOwnerName } from "../lib/browser-owner";
import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { lazy, Suspense } from "react";
import {
  Button,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  formatRelativeTime,
  useRelativeTick,
  useTopbarSlot,
} from "@compozy/ui";
import { Globe, History, Settings } from "@compozy/ui/icons";
import { useBrowserLoginImport } from "../hooks/use-browser-login-import";
import { useStartController } from "../hooks/use-browser-start-controller";
import { useDesktopOutage } from "../hooks/use-desktop-outage";
import { browserLocation, browserPageTitle } from "../lib/browser-address";
import { browserProfileName } from "../lib/browser-profile-name";
import { BrowserApiError, LOGIN_REMOVAL_PENDING } from "../adapters/browser-http";
import { browserGroupName, browserPageTab } from "../lib/browser-tab-groups";
import { desktopDisconnected } from "../lib/query-options";
import { browserKeys } from "../lib/query-keys";
import type {
  BrowserLoginRequest,
  BrowserProfileScope,
  BrowserTab,
  BrowserWindowAppProps,
} from "../types";
import { BrowserLoginImportCard } from "./browser-login-import-card";
import { BrowserStartPage } from "./browser-start-page";
import type { StartTab } from "./browser-start-tabs";

const ProfileChoice = lazy(() =>
  import("./browser-start-profile-choice").then(module => ({
    default: module.BrowserStartProfileChoice,
  }))
);

function startTab(
  tab: BrowserTab,
  props: BrowserWindowAppProps,
  profile?: string,
  request?: BrowserLoginRequest,
  locale: Locale = getLocale()
): StartTab {
  const page = browserPageTab(tab, { readOnly: props.readOnly }, locale);
  const requester = props.sessions?.find(session => session.id === request?.session_id)?.title;
  return {
    ...page,
    need: request ? "sign_in" : page.need,
    project:
      props.workspaceId === "global" && tab.workspace_id
        ? browserOwnerName(tab.workspace_id, props.projectNames, locale)
        : undefined,
    profile,
    private: tab.browser_profile === "incognito",
    session: requester || browserGroupName(tab.group, locale) || undefined,
    deadline: request?.deadline_at,
  };
}

function StartActions(props: Pick<BrowserWindowAppProps, "onOpenJournal" | "onOpenSettings">) {
  const locale = useLocale();

  return (
    <>
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={m.browser_journal({}, { locale })}
              onClick={() => props.onOpenJournal()}
            >
              <History />
            </Button>
          }
        />
        <TooltipContent>{m.browser_journal({}, { locale })}</TooltipContent>
      </Tooltip>
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={m.browser_browser_settings({}, { locale })}
              onClick={props.onOpenSettings}
            >
              <Settings />
            </Button>
          }
        />
        <TooltipContent>{m.browser_settings({}, { locale })}</TooltipContent>
      </Tooltip>
    </>
  );
}

function ProfileAction() {
  const locale = useLocale();

  return (
    <Suspense
      fallback={
        <Button variant="secondary" size="sm" disabled>
          {m.browser_choose_profile({}, { locale })}
        </Button>
      }
    >
      <ProfileChoice />
    </Suspense>
  );
}

type Controller = ReturnType<typeof useStartController>;

function startLinks(
  { tabs, servers, recent }: Controller,
  props: BrowserWindowAppProps,
  now: number,
  locale: Locale = getLocale()
) {
  const seen = new Set(tabs.tabs.map(tab => browserLocation(tab.url).href));
  function unused({ url }: { url: string }) {
    const { href } = browserLocation(url);
    if (!href || seen.has(href)) return false;
    seen.add(href);
    return true;
  }
  const links = (servers.data?.servers ?? []).flatMap(server => {
    if (props.workspaceId !== "global" && !unused(server)) return [];
    const { host, port } = browserLocation(server.url);
    return {
      url: server.url,
      owner: server.workspace_id,
      project:
        props.workspaceId === "global" && server.workspace_id
          ? browserOwnerName(server.workspace_id, props.projectNames, locale)
          : undefined,
      title:
        (port ? ":" + port : host) +
        (server.label && server.label !== server.url ? " · " + server.label : ""),
      detail: props.sessions?.find(s => s.id === server.session_id)?.title ?? "",
    };
  });
  const visits = (recent.data?.visits ?? [])
    .filter(unused)
    .slice(0, 6)
    .map(row => ({
      url: row.url,
      title: browserPageTitle(row.title, row.url, locale),
      detail: formatRelativeTime(row.visited_at, now, locale),
    }));
  return { links, visits };
}

function startErrors({ tabs, engine, status, send }: Controller, locale: Locale = getLocale()) {
  const error = tabs.open.error ?? engine.install.error ?? engine.error;
  const code = error instanceof BrowserApiError ? error.code : undefined;
  const openError =
    tabs.open.error &&
    ![
      "browser_host_setup_required",
      "browser_tab_limit_reached",
      "browser_disabled",
      "browser_unsupported_platform",
      LOGIN_REMOVAL_PENDING,
    ].includes(code ?? "")
      ? error instanceof BrowserApiError && error.desktopCause === "not_connected"
        ? m.browser_desktop_socket_unavailable({}, { locale })
        : code === "browser_navigation_blocked"
          ? m.browser_this_address_is_blocked_enter_another_address({}, { locale })
          : m.browser_could_not_open_this_page_check_the_address({}, { locale })
      : undefined;
  return {
    openError,
    onEdit: openError ? tabs.open.reset : undefined,
    limit: code === "browser_tab_limit_reached",
    setup:
      code === "browser_host_setup_required" && error instanceof BrowserApiError
        ? error.remediation || "compozy browser setup"
        : undefined,
    error: openError
      ? undefined
      : (error?.message ??
        (status?.state === "failed"
          ? m.browser_chromium_could_not_install({}, { locale })
          : undefined)),
    onRetry() {
      if (tabs.open.error && tabs.open.variables) send(tabs.open.variables);
      else if (engine.error) void engine.refetch();
      else engine.install.mutate();
    },
  };
}

function StartLoginImport({
  onSettings,
  ...scope
}: BrowserProfileScope & { onSettings: () => void }) {
  return <BrowserLoginImportCard login={useBrowserLoginImport(scope)} onSettings={onSettings} />;
}

export function BrowserStartView(
  props: BrowserWindowAppProps & {
    visible?: boolean;
    focused?: boolean;
    onChooseProject?: () => void;
  }
) {
  const locale = useLocale();

  useTopbarSlot({
    glyph: <Globe />,
    crumb: m.browser_browser({}, { locale }),
    tabLabel: props.windowTitle,
    actions: (
      <StartActions onOpenJournal={props.onOpenJournal} onOpenSettings={props.onOpenSettings} />
    ),
  });
  const controller = useStartController(props);
  const {
    tabs,
    logins,
    choices,
    profile,
    chooseProfile,
    open,
    close,
    closeFailures,
    status,
    installing,
    queued,
  } = controller;
  const now = useRelativeTick(controller.recent.data?.visits?.[0]?.visited_at ?? "");
  const { links, visits } = startLinks(controller, props, now, locale);
  const outage = useDesktopOutage(
    desktopDisconnected(props, controller.engine.data?.desktop_bridge)
  );
  return (
    <BrowserStartPage
      tabs={tabs.tabs.map(tab =>
        startTab(
          tab,
          props,
          tab.browser_profile === "default"
            ? undefined
            : browserProfileName(
                tab.browser_profile,
                choices.find(p => p.id === tab.browser_profile)?.name,
                locale
              ),
          logins.requests.find(r => r.tab_id === tab.tab_id && r.status === "pending"),
          locale
        )
      )}
      recent={visits}
      servers={links}
      profiles={choices}
      profile={profile}
      onProfile={chooseProfile}
      readOnly={props.readOnly}
      initialUrl={props.initialUrl}
      searchUrl={props.searchUrl}
      focused={props.focused}
      loading={tabs.isPending || (tabs.hasNextPage && !tabs.isError)}
      listError={tabs.isError}
      opening={tabs.open.isPending}
      closeFailures={closeFailures}
      noProject={!props.workspaceId}
      onChoose={props.onChooseProject}
      {...startErrors(controller, locale)}
      desktopDisconnected={outage}
      profileAction={props.readOnly && <ProfileAction />}
      loginImport={
        !props.readOnly && (
          <StartLoginImport
            key={JSON.stringify(browserKeys.profile(props))}
            computerId={props.computerId}
            profile={props.profile}
            onSettings={props.onOpenSettings}
          />
        )
      }
      queued={queued}
      installing={installing ? status : undefined}
      onReload={() => void tabs.refetch()}
      onOpen={open}
      onClose={close}
      onJournal={props.onOpenJournal}
      onSettings={props.onOpenSettings}
      onOpenTab={id => {
        if (props.workspaceId !== "global") return props.onOpenTab(id);
        const owner = tabs.tabs.find(tab => tab.tab_id === id)?.workspace_id;
        if (owner) props.onOpenTab(id, owner);
      }}
    />
  );
}
