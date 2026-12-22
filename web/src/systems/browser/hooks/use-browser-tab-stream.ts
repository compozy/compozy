import { useCallback, useContext, useEffect, useEffectEvent, useRef, useState } from "react";
import {
  BrowserWireClient,
  type BrowserWireEvent,
  type BrowserWireOptions,
  type BrowserWireInput,
  type BrowserStreamState,
  type StreamDisplay,
} from "../lib/browser-wire-client";
import { BrowserPageContext } from "./use-browser-page-events";
import type { BrowserPageStream } from "./use-browser-passive-actions";

/** The keyboard is in this document, or in the guest page that a desktop window embeds in it. */
function documentInUse() {
  return document.hasFocus() || document.activeElement?.localName === "webview";
}

export function useBrowserTabStream({
  scope: { workspaceId, computerId, profile },
  tabId,
  readOnly,
  onFrame,
  onEvent,
  onTabMissing,
  display,
  paused = false,
  visible = false,
  loading = false,
  enabled = true,
}: Omit<BrowserWireOptions, "onStatus" | "wake"> & {
  paused?: boolean;
  /** The page is the selected page of a window on screen. */
  visible?: boolean;
  /** The tab waits for its site. */
  loading?: boolean;
  enabled?: boolean;
  display?: StreamDisplay;
}) {
  const [status, setStatus] = useState<{ state: BrowserStreamState; reason?: string }>({
    state: "connecting",
  });
  const [features, setFeatures] = useState<Omit<BrowserPageStream, "send">>();
  const client = useRef<BrowserWireClient | null>(null);
  const page = useContext(BrowserPageContext);
  const focused = page?.focused ?? false;
  const connect = page?.connect;
  const frame = useEffectEvent(onFrame);
  const event = useEffectEvent((message: BrowserWireEvent) => {
    if (message.type === "control") {
      const offered = message.features ?? [];
      const passive = offered.includes("passive_action");
      const menu = offered.includes("context_menu");
      const opener = offered.includes("opener_tab_id");
      setFeatures(old =>
        old?.passive === passive && old.menu === menu && old.opener === opener
          ? old
          : { passive, menu, opener }
      );
    }
    onEvent(message);
  });
  const tabMissing = useEffectEvent(() => onTabMissing?.());
  const report = useEffectEvent((connection: BrowserWireClient) => {
    connection.setLoading(loading);
    connection.pause(document.hidden || paused);
    connection.setOnScreen(!document.hidden && visible, focused && documentInUse());
  });
  useEffect(() => {
    if (!enabled) return;
    const connection = new BrowserWireClient({
      scope: { workspaceId, computerId, profile },
      tabId,
      readOnly,
      onEvent: message => event(message),
      onTabMissing: () => tabMissing(),
      onFrame: (jpeg, signal, viewport) => frame(jpeg, signal, viewport),
      onStatus: (state, reason) => {
        if (state === "connecting" || state === "reconnecting") setFeatures(undefined);
        setStatus(previous =>
          previous.state === state && previous.reason === reason ? previous : { state, reason }
        );
      },
    });
    client.current = connection;
    const listening = new AbortController();
    const { signal } = listening;
    const update = () => report(connection);
    update();
    document.addEventListener("visibilitychange", update, { signal });
    document.addEventListener("focusin", update, { signal });
    window.addEventListener("focus", update, { signal });
    window.addEventListener("blur", update, { signal });
    connection.start();
    return () => {
      listening.abort();
      client.current = null;
      connection.close();
    };
  }, [workspaceId, computerId, profile, tabId, readOnly, enabled]);
  useEffect(() => {
    if (client.current) report(client.current);
  }, [focused, paused, visible, loading]);
  useEffect(() => {
    if (display) client.current?.setDisplay(display);
  }, [display, workspaceId, computerId, profile, tabId, readOnly, enabled]);
  const send = useCallback((input: BrowserWireInput) => client.current?.send(input) ?? false, []);
  useEffect(() => {
    if (!enabled || !features || !connect) return;
    connect({ send, ...features });
    return () => connect(undefined);
  }, [connect, enabled, send, features]);
  return {
    ...status,
    send,
    retry: () => client.current?.start(),
    showHere: () => client.current?.start({ takeover: true }),
    setFrameCap: (fps: number) => client.current?.setFrameCap(fps),
  };
}
