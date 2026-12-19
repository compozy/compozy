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

function idleStatus(protection: StartTab["protection"], lastActivity?: string) {
  if (protection) return protection;
  return lastActivity ? "Idle · " + formatRelativeTime(lastActivity) : "Idle";
}

function startTab(
  tab: BrowserTab,
  props: BrowserWindowAppProps,
  profile?: string,
  request?: BrowserLoginRequest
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
      ? "Closing"
      : tab.state === "switching"
        ? "Switching browser"
        : tab.state === "attaching"
          ? "Connecting"
          : undefined;
  const page = {
    id: tab.tab_id,
    url: tab.url,
    title: browserPageTitle(tab.title, tab.url),
    icon: tab.favicon_url,
    profile,
    private: tab.browser_profile === "incognito",
    protection,
    canClose: !props.readOnly && !changing && (tab.viewer?.can_close ?? true),
  };
  if (tab.state === "dormant")
    return { ...page, group: "Dormant", status: "Dormant", tone: "faint" };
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
        ? "Needs sign-in"
        : agent
          ? "Agent is driving" + (session ? " · " + session : "")
          : driving
            ? "You are driving"
            : idle
              ? idleStatus(protection, tab.last_activity_at)
              : "Another person is driving"),
    tone: login ? "attn" : agent ? "info" : driving ? "success" : "faint",
  };
}

function StartActions(props: Pick<BrowserWindowAppProps, "onOpenJournal" | "onOpenSettings">) {
  return (
    <>
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label="Journal"
              onClick={() => props.onOpenJournal()}
            >
              <History />
            </Button>
          }
        />
        <TooltipContent>Journal</TooltipContent>
      </Tooltip>
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label="Browser settings"
              onClick={props.onOpenSettings}
            >
              <Settings />
            </Button>
          }
        />
        <TooltipContent>Settings</TooltipContent>
      </Tooltip>
    </>
  );
}

function ProfileAction() {
  return (
    <Suspense
      fallback={
        <Button variant="secondary" size="sm" disabled>
          Choose profile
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
  sessions: BrowserWindowAppProps["sessions"]
) {
  const seen = new Set(tabs.tabs.map(tab => browserLocation(tab.url).href));
  function unused({ url }: { url: string }) {
    const { href } = browserLocation(url);
    if (!href || seen.has(href)) return false;
    seen.add(href);
    return true;
  }
  const links = (servers.data?.servers ?? []).flatMap(server => {
    if (!unused(server)) return [];
    const { host, port } = browserLocation(server.url);
    return {
      url: server.url,
      title:
        (port ? ":" + port : host) +
        (server.label && server.label !== server.url ? " · " + server.label : ""),
      detail: sessions?.find(s => s.id === server.session_id)?.title ?? "",
    };
  });
  const visits = (recent.data?.visits ?? [])
    .filter(unused)
    .slice(0, 6)
    .map(row => ({
      url: row.url,
      title: browserPageTitle(row.title, row.url),
      detail: formatRelativeTime(row.visited_at),
    }));
  return { links, visits };
}

function startErrors({ tabs, engine, status, send }: Controller) {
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
        ? "This address is blocked. Enter another address."
        : "Could not open this page. Check the address and try again."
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
        (status?.state === "failed" ? "Chromium could not install." : undefined)),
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
  useTopbarSlot({
    glyph: <Globe />,
    crumb: "Browser",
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
  const { links, visits } = startLinks(controller, props.sessions);
  return (
    <BrowserStartPage
      tabs={tabs.tabs.map(tab =>
        startTab(
          tab,
          props,
          tab.browser_profile === "default"
            ? undefined
            : choices.find(p => p.id === tab.browser_profile)?.name,
          logins.requests.find(r => r.tab_id === tab.tab_id && r.status === "pending")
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
      {...startErrors(controller)}
      profileAction={props.readOnly && <ProfileAction />}
      queued={queued}
      installing={installing ? status : undefined}
      onReload={() => void tabs.refetch()}
      onOpen={open}
      onClose={close}
      onJournal={props.onOpenJournal}
      onSettings={props.onOpenSettings}
      onOpenTab={props.onOpenTab}
    />
  );
}
