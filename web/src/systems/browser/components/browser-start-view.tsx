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
  useTopbarSlot,
} from "@compozy/ui";
import { Globe, History, Settings } from "@compozy/ui/icons";
import { useStartController } from "../hooks/use-browser-start-controller";
import { browserLocation, browserPageTitle } from "../lib/browser-address";
import { BrowserApiError } from "../adapters/browser-http";
import type { BrowserWindowAppProps, BrowserTab, BrowserLoginRequest } from "../types";
import { BrowserStartPage } from "./browser-start-page";
import type { StartTab } from "./browser-start-tabs";

const ProfileChoice = lazy(() =>
  import("./browser-start-profile-choice").then(module => ({
    default: module.BrowserStartProfileChoice,
  }))
);

function idleStatus(
  protection: StartTab["protection"],
  lastActivity?: string,
  locale: Locale = getLocale()
) {
  if (protection)
    return protection === "Monitored"
      ? m.browser_monitored({}, { locale })
      : m.browser_background({}, { locale });
  return lastActivity
    ? m.browser_idle_time({ time: formatRelativeTime(lastActivity, undefined, locale) }, { locale })
    : m.browser_idle({}, { locale });
}

function startTab(
  tab: BrowserTab,
  props: BrowserWindowAppProps,
  profile?: string,
  request?: BrowserLoginRequest,
  locale: Locale = getLocale()
): StartTab {
  const owner = tab.control.owner;
  const session = props.sessions?.find(s =>
    request ? s.id === request.session_id : "agent:" + s.id === owner
  )?.title;
  const deadline = request?.deadline_at;
  const agent = owner.startsWith("agent:");
  const driving = tab.viewer?.driving ?? owner === "human:operator";
  const protection: StartTab["protection"] = tab.monitor_pinned
    ? "Monitored"
    : tab.origin?.background
      ? "Background"
      : undefined;
  const changing =
    tab.state === "closing"
      ? m.browser_closing({}, { locale })
      : tab.state === "switching"
        ? m.browser_switching_browser({}, { locale })
        : tab.state === "attaching"
          ? m.browser_connecting_label({}, { locale })
          : undefined;
  const page = {
    id: tab.tab_id,
    project:
      props.workspaceId === "global" && tab.workspace_id
        ? browserOwnerName(tab.workspace_id, props.projectNames, locale)
        : undefined,
    url: tab.url,
    title: browserPageTitle(tab.title, tab.url, locale),
    icon: tab.favicon_url,
    profile,
    private: tab.browser_profile === "incognito",
    protection,
    canClose: !props.readOnly && !changing && (tab.viewer?.can_close ?? true),
  };
  if (tab.state === "dormant")
    return { ...page, group: "Dormant", status: m.browser_dormant({}, { locale }), tone: "faint" };
  const idle = owner === "unclaimed" && !changing && !driving;
  const login = Boolean(deadline || tab.control.login_req_id);
  return {
    ...page,
    session,
    deadline,
    idle: idle && !protection,
    group: login ? "Needs you" : agent ? "Agents driving" : driving ? "Yours" : "Idle",
    status:
      changing ??
      (login
        ? m.browser_needs_sign_in({}, { locale })
        : agent
          ? m.browser_agent_is_driving_label({}, { locale }) + (session ? " · " + session : "")
          : driving
            ? m.browser_you_are_driving({}, { locale })
            : idle
              ? idleStatus(protection, tab.last_activity_at, locale)
              : m.browser_another_person_is_driving_label({}, { locale })),
    tone: login ? "attn" : agent ? "info" : driving ? "success" : "faint",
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
      detail: formatRelativeTime(row.visited_at, undefined, locale),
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
    ].includes(code ?? "")
      ? code === "browser_navigation_blocked"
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

export function BrowserStartView(
  props: BrowserWindowAppProps & { focused?: boolean; onChooseProject?: () => void }
) {
  const locale = useLocale();

  useTopbarSlot({
    glyph: <Globe />,
    crumb: m.browser_browser({}, { locale }),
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
    closing,
    status,
    installing,
    queued,
  } = controller;
  const { links, visits } = startLinks(controller, props, locale);
  return (
    <BrowserStartPage
      tabs={tabs.tabs.map(tab =>
        startTab(
          tab,
          props,
          tab.browser_profile === "default"
            ? undefined
            : choices.find(p => p.id === tab.browser_profile)?.name,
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
      closing={closing}
      noProject={!props.workspaceId}
      onChoose={props.onChooseProject}
      {...startErrors(controller, locale)}
      profileAction={props.readOnly && <ProfileAction />}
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
