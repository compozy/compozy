import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useEffectEvent, useState } from "react";
import {
  Button,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  formatRelativeTime,
  toast,
  useTopbarSlot,
} from "@compozy/ui";
import { Globe, History, Settings } from "@compozy/ui/icons";
import { useBrowserTabs } from "../hooks/use-browser-tabs";
import { useBrowserProfiles } from "../hooks/use-browser-profiles";
import { useBrowserDevServers } from "../hooks/use-browser-dev-servers";
import { useBrowserEngine } from "../hooks/use-browser-engine";
import { useBrowserJournal } from "../hooks/use-browser-journal";
import { useBrowserLoginRequests } from "../hooks/use-browser-login-requests";
import { browserLocation, browserPageTitle } from "../lib/browser-address";
import { browserKeys } from "../lib/query-keys";
import { BrowserApiError } from "../adapters/browser-http";
import type {
  BrowserStatus,
  BrowserWindowAppProps,
  BrowserTab,
  BrowserOpenRequest,
} from "../types";
import { BrowserStartPage } from "./browser-start-page";
import type { StartTab } from "./browser-start-tabs";

function startTab(
  tab: BrowserTab,
  props: BrowserWindowAppProps,
  profile?: string,
  deadline?: string
): StartTab {
  const owner = tab.control.owner;
  const session = props.sessions?.find(s => "agent:" + s.id === owner)?.title;
  const agent = owner.startsWith("agent:");
  const driving = owner === "human:operator";
  const login = Boolean(deadline || tab.control.login_req_id);
  return {
    id: tab.tab_id,
    url: tab.url,
    title: browserPageTitle(tab.title, tab.url),
    session,
    profile,
    deadline,
    private: tab.browser_profile === "incognito",
    canClose: !props.readOnly,
    group: login ? "Needs you" : agent ? "Agents driving" : driving ? "Yours" : "Idle",
    status: login
      ? "Needs sign-in"
      : agent
        ? "Agent is driving" + (session ? " · " + session : "")
        : driving
          ? "You are driving"
          : owner === "unclaimed"
            ? "Idle"
            : "Another person is driving",
    tone: login ? "attn" : agent ? "info" : driving ? "success" : "faint",
  };
}

function storedProfile(key: string) {
  try {
    return localStorage.getItem(key) ?? "default";
  } catch {
    return "default";
  }
}

export function BrowserStartView(
  props: BrowserWindowAppProps & { focused?: boolean; onChooseProfile?: () => void }
) {
  useTopbarSlot({
    glyph: <Globe />,
    crumb: "Browser",
    actions: (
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
    ),
  });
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
    engine,
    queued,
    send,
    servers,
    recent,
  } = useStartController(props);
  const seen = new Set(tabs.tabs.map(tab => tab.url));
  function unused({ url }: { url: string }) {
    if (seen.has(url) || !browserLocation(url).host) return false;
    seen.add(url);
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
      detail: props.sessions?.find(s => s.id === server.session_id)?.title ?? "",
    };
  });
  const visits = recent.entries
    .filter(unused)
    .slice(0, 6)
    .map(row => ({
      url: row.url,
      title: browserPageTitle("", row.url),
      detail: formatRelativeTime(row.created_at),
    }));
  const error = tabs.open.error ?? engine.install.error ?? engine.error;
  const code = error instanceof BrowserApiError ? error.code : undefined;
  return (
    <BrowserStartPage
      tabs={tabs.tabs.map(tab =>
        startTab(
          tab,
          props,
          tab.browser_profile === "default"
            ? undefined
            : choices.find(p => p.id === tab.browser_profile)?.name,
          logins.requests.find(r => r.tab_id === tab.tab_id && r.status === "pending")?.deadline_at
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
      onChoose={props.onChooseProfile}
      queued={Boolean(queued)}
      installing={installing ? status : undefined}
      limit={code === "browser_tab_limit_reached"}
      setup={
        code === "browser_host_setup_required" && error instanceof BrowserApiError
          ? error.remediation || "compozy browser setup"
          : undefined
      }
      error={
        error?.message ?? (status?.state === "failed" ? "Chromium could not install." : undefined)
      }
      onRetry={() => {
        if (tabs.open.error && tabs.open.variables) send(tabs.open.variables);
        else if (engine.error) void engine.refetch();
        else engine.install.mutate();
      }}
      onReload={() => void tabs.refetch()}
      onOpen={open}
      onClose={close}
      onJournal={props.onOpenJournal}
      onSettings={props.onOpenSettings}
      onOpenTab={props.onOpenTab}
    />
  );
}

function useStartController(props: BrowserWindowAppProps) {
  const key = JSON.stringify([...browserKeys.all(props), "start-profile"]);
  const [selected, setSelected] = useState(() => storedProfile(key));
  const engine = useBrowserEngine(props);
  const tabs = useBrowserTabs(props);
  const profiles = useBrowserProfiles(props, !props.readOnly);
  const servers = useBrowserDevServers(props, !props.readOnly);
  const recent = useBrowserJournal(props, { limit: 30 }, !props.readOnly);
  const logins = useBrowserLoginRequests(props, tabs.tabs);
  const choices = [
    { id: "default", name: "Default" },
    ...profiles.profiles.filter(p => !["default", "incognito"].includes(p.id)),
    { id: "incognito", name: "Incognito" },
  ];
  const profile = choices.some(p => p.id === selected) ? selected : "default";
  function chooseProfile(id: string) {
    setSelected(id);
    try {
      localStorage.setItem(key, id);
    } catch {
      /* The selection still applies to this window. */
    }
  }
  const [queued, setQueued] = useState<BrowserOpenRequest>();
  const client = useQueryClient();
  const status = engine.data?.engine;
  const installing = status?.state === "installing";
  function send(request: BrowserOpenRequest) {
    if (tabs.open.isPending || props.readOnly) return;
    setQueued(undefined);
    tabs.open.mutate(request, {
      onSuccess: result => {
        if ("tab_id" in result) props.onOpenTab(result.tab_id);
        else setQueued(request);
      },
    });
  }
  function open(url: string) {
    const request = {
      url,
      browser_profile: profile,
      ephemeral: profile === "incognito",
      reuse_existing: true,
      reveal: true,
      runtime: props.defaultRuntime ?? "",
      viewport: props.defaultViewport ?? { mode: "", width: 0, height: 0 },
    };
    if (installing) setQueued(request);
    else send(request);
  }
  const resume = useEffectEvent(send);
  useEffect(() => {
    if (!queued) return;
    const cache = client.getQueryCache();
    const engineQuery = cache.find({ queryKey: browserKeys.engine(props), exact: true });
    let sent = false;
    function ready() {
      if (sent) return;
      if (
        client.getQueryData<BrowserStatus>(browserKeys.engine(props))?.engine.state === "installed"
      ) {
        sent = true;
        resume(queued!);
      }
    }
    ready();
    return cache.subscribe(event => {
      if (event.type === "updated" && event.query === engineQuery) ready();
    });
  }, [client, queued, props]);
  const [closing, setClosing] = useState(false);
  async function close(ids: string[]) {
    if (props.readOnly || closing) return;
    setClosing(true);
    const failed = await tabs.closeBatch(ids);
    setClosing(false);
    if (failed.length)
      toast.error(
        failed.length === 1
          ? "Could not close the tab."
          : "Could not close " + failed.length + " tabs.",
        { action: { label: "Retry", onClick: () => void close(failed) } }
      );
  }
  return {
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
    engine,
    queued,
    send,
    servers,
    recent,
  };
}
