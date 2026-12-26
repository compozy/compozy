import { useWindowQuery } from "@/hooks/use-window-query";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { useBrowserCloseFailure } from "./use-browser-close-failure";
import { useBrowserTabCommands } from "./use-browser-tab-commands";
import { useBrowserTabs } from "./use-browser-tabs";
import { useBrowserProfiles } from "./use-browser-profiles";
import { useBrowserDevServers } from "./use-browser-dev-servers";
import { useBrowserEngine } from "./use-browser-engine";
import { browserQueries } from "../lib/query-options";
import { useBrowserLoginRequests } from "./use-browser-login-requests";
import { browserProfileName } from "../lib/browser-profile-name";
import { browserKeys } from "../lib/query-keys";
import type { BrowserOpenRequest, BrowserWindowAppProps, BrowserStatus } from "../types";
function storedProfile(key: string) {
  try {
    return localStorage.getItem(key) ?? "default";
  } catch {
    return "default";
  }
}

export function useStartController(props: BrowserWindowAppProps & { visible?: boolean }) {
  const locale = useLocale();

  const key = JSON.stringify([...browserKeys.profile(props), "start-profile"]);
  const [selected, setSelected] = useState(() => storedProfile(key));
  const engine = useBrowserEngine(props);
  const home = props.home ?? "";
  const tabs = useBrowserTabs(props, true, home);
  const { closeTabs } = useBrowserTabCommands(props);
  const closeFailure = useBrowserCloseFailure(
    props,
    home,
    props.visible !== false && !props.readOnly,
    props.onOpenTab
  );
  const profiles = useBrowserProfiles(props, !props.readOnly);
  const servers = useBrowserDevServers(props, !props.readOnly);
  const recent = useWindowQuery({
    ...browserQueries.recentVisits(props),
    enabled: Boolean(props.workspaceId) && !props.readOnly,
  });
  const logins = useBrowserLoginRequests(props, tabs.tabs);
  const choices = [
    { id: "default", name: m.browser_default({}, { locale }) },
    ...profiles.profiles.flatMap(p =>
      ["default", "incognito"].includes(p.id)
        ? []
        : [{ id: p.id, name: browserProfileName(p.id, p.name, locale) }]
    ),
    { id: "incognito", name: m.browser_incognito({}, { locale }) },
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
  const [queued, setQueued] = useState(false);
  const stopWaiting = useRef<() => void>(undefined);
  useEffect(() => () => stopWaiting.current?.(), []);
  const client = useQueryClient();
  const status = engine.data?.engine;
  const installing = status?.state === "installing";
  function send(request: BrowserOpenRequest & { ownerWorkspaceId?: string }) {
    if (tabs.open.isPending || props.readOnly) return;
    stopWaiting.current?.();
    setQueued(false);
    tabs.open.mutate(request, {
      onSuccess: result => {
        if (!("tab_id" in result)) return waitForEngine(request);
        if (props.workspaceId === "global")
          props.onOpenTab(result.tab_id, request.ownerWorkspaceId ?? "@user");
        else props.onOpenTab(result.tab_id);
      },
    });
  }
  function open(url: string, ownerWorkspaceId?: string) {
    const request = {
      ownerWorkspaceId,
      url,
      session_id: home || undefined,
      browser_profile: profile,
      ephemeral: profile === "incognito",
      reuse_existing: true,
      reveal: true,
      runtime: props.defaultRuntime ?? "",
      viewport: props.defaultViewport ?? { mode: "", width: 0, height: 0 },
    };
    if (installing) waitForEngine(request);
    else send(request);
  }
  function waitForEngine(request: BrowserOpenRequest & { ownerWorkspaceId?: string }) {
    stopWaiting.current?.();
    setQueued(true);
    const cache = client.getQueryCache();
    const key = browserKeys.engine(props);
    const engineQuery = cache.find({ queryKey: key, exact: true });
    function ready() {
      if (client.getQueryData<BrowserStatus>(key)?.engine.state !== "installed") return;
      stopWaiting.current?.();
      send(request);
    }
    stopWaiting.current = cache.subscribe(event => {
      if (event.type === "updated" && event.query === engineQuery) ready();
    });
    ready();
  }
  function close(ids: string[]) {
    if (props.readOnly) return;
    const closing = new Set(ids);
    closeTabs(
      tabs.tabs.filter(tab => closing.has(tab.tab_id)),
      props.onOpenTab
    );
    if (tabs.open.isError) tabs.open.reset();
  }
  return {
    tabs,
    logins,
    choices,
    profile,
    chooseProfile,
    open,
    close,
    closeFailures: closeFailure?.tabs.length ?? 0,
    status,
    installing,
    engine,
    queued,
    send,
    servers,
    recent,
  };
}
