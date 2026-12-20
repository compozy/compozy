import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { toast } from "@compozy/ui";
import { useBrowserTabs } from "./use-browser-tabs";
import { useBrowserProfiles } from "./use-browser-profiles";
import { useBrowserDevServers } from "./use-browser-dev-servers";
import { useBrowserEngine } from "./use-browser-engine";
import { browserQueries } from "../lib/query-options";
import { useBrowserLoginRequests } from "./use-browser-login-requests";
import { browserKeys } from "../lib/query-keys";
import type { BrowserOpenRequest, BrowserWindowAppProps, BrowserStatus } from "../types";
function storedProfile(key: string) {
  try {
    return localStorage.getItem(key) ?? "default";
  } catch {
    return "default";
  }
}

export function useStartController(props: BrowserWindowAppProps) {
  const locale = useLocale();

  const key = JSON.stringify([...browserKeys.profile(props), "start-profile"]);
  const [selected, setSelected] = useState(() => storedProfile(key));
  const engine = useBrowserEngine(props);
  const tabs = useBrowserTabs(props);
  const profiles = useBrowserProfiles(props, !props.readOnly);
  const servers = useBrowserDevServers(props, !props.readOnly);
  const recent = useQuery({
    ...browserQueries.recentVisits(props),
    enabled: Boolean(props.workspaceId) && !props.readOnly,
  });
  const logins = useBrowserLoginRequests(props, tabs.tabs);
  const choices = [
    { id: "default", name: m.browser_default({}, { locale }) },
    ...profiles.profiles.filter(p => !["default", "incognito"].includes(p.id)),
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
  const [closing, setClosing] = useState(false);
  async function close(ids: string[]) {
    if (props.readOnly || closing) return;
    setClosing(true);
    const failed = await tabs.closeBatch(ids);
    setClosing(false);
    if (failed.length < ids.length && tabs.open.isError) tabs.open.reset();
    if (failed.length)
      toast.error(
        failed.length === 1
          ? m.browser_could_not_close_the_tab({}, { locale })
          : m.browser_could_not_close_count_tabs({ count: failed.length }, { locale }),
        { action: { label: m.browser_retry({}, { locale }), onClick: () => void close(failed) } }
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
