import { useCallback, useContext, useEffect, useEffectEvent, useRef, useState } from "react";
import { useSelector } from "@xstate/store-react";

import {
  BrowserWireClient,
  type BrowserWireEvent,
  type BrowserWireOptions,
  type BrowserWireInput,
  type BrowserStreamState,
  type StreamDisplay,
} from "../lib/browser-wire-client";
import { pageClose } from "../lib/browser-closing-pages";
import { browserTabKey, browserTabViewStore } from "../stores/browser-tab-view-store";
import { BrowserPageContext } from "./use-browser-page-events";
import type { BrowserPageStream } from "./use-browser-passive-actions";

/** The keyboard is in this document, or in the guest page that a desktop window embeds in it. */
function documentInUse() {
  return document.hasFocus() || document.activeElement?.localName === "webview";
}

export function useBrowserTabStream({
  scope: { workspaceId, computerId, profile },
  tabId,
  life,
  readOnly,
  onFrame,
  onEvent,
  onTabMissing,
  onReconnect,
  display,
  paused = false,
  visible = false,
  loading = false,
  dialogOpen = false,
  enabled = true,
}: Omit<BrowserWireOptions, "onStatus" | "wake"> & {
  /** The life of the tab. It names the Reopen that this stream can belong to. */
  life?: number;
  paused?: boolean;
  /** The page is the selected page of a window on screen. */
  visible?: boolean;
  /** The tab waits for its site. */
  loading?: boolean;
  /** A dialog of the page waits for an answer. */
  dialogOpen?: boolean;
  /** The stream is back. The events of the time without it are lost. */
  onReconnect?: () => void;
  enabled?: boolean;
  display?: StreamDisplay;
}) {
  const [status, setStatus] = useState<{ state: BrowserStreamState; reason?: string }>({
    state: "connecting",
  });
  const [features, setFeatures] = useState<Omit<BrowserPageStream, "send" | "connected">>();
  const client = useRef<BrowserWireClient | null>(null);
  const page = useContext(BrowserPageContext);
  const focused = page?.focused ?? false;
  const connect = page?.connect;
  const key = browserTabKey({ computerId }, tabId);
  const reopened = useSelector(
    browserTabViewStore,
    state => life !== undefined && state.context.reopened[key] === life
  );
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
  const reconnected = useEffectEvent(() => onReconnect?.());
  const attached = useEffectEvent(() => page?.attached?.());
  const report = useEffectEvent((connection: BrowserWireClient) => {
    connection.setLoading(loading);
    connection.setDialogOpen(dialogOpen);
    connection.pause(document.hidden || paused);
    connection.setOnScreen(!document.hidden && visible, focused && documentInUse());
  });
  // The life whose Reopen already asked for the page. A second request could repeat with no end.
  const asked = useRef<number>(undefined);
  const start = useEffectEvent((connection: BrowserWireClient) => {
    if (reopened) asked.current = life;
    connection.start(reopened ? { takeover: true } : undefined);
  });
  useEffect(() => {
    if (!enabled) return;
    let started = false;
    let lost = false;
    let fresh = true;
    const connection = new BrowserWireClient({
      scope: { workspaceId, computerId, profile },
      tabId,
      readOnly,
      onEvent: message => {
        // The first message of each stream comes before the state that the daemon repeats.
        if (fresh && message.type === "control") {
          fresh = false;
          attached();
        }
        event(message);
        if (!lost || message.type !== "control") return;
        lost = false;
        reconnected();
      },
      onTabMissing: () => tabMissing(),
      onFrame: (jpeg, signal, viewport) => frame(jpeg, signal, viewport),
      onStatus: (state, reason) => {
        if (state === "connecting" || state === "reconnecting") {
          fresh = true;
          setFeatures(undefined);
        }
        if (started && state !== "live" && state !== "degraded") lost = true;
        started = true;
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
    start(connection);
    return () => {
      listening.abort();
      client.current = null;
      const close = pageClose(key);
      if (close) connection.closeAfter(close);
      else connection.close();
    };
  }, [workspaceId, computerId, profile, tabId, key, readOnly, enabled]);
  useEffect(() => {
    if (!reopened) return;
    // Another window was faster. The page belongs where the operator reopened it.
    if (status.state === "elsewhere" && asked.current !== life) {
      asked.current = life;
      client.current?.start({ takeover: true });
    } else if (status.state === "elsewhere" || features)
      browserTabViewStore.trigger.reopenSettled({ key });
  }, [reopened, status.state, features, key, life]);
  useEffect(() => {
    if (client.current) report(client.current);
  }, [focused, paused, visible, loading, dialogOpen]);
  useEffect(() => {
    if (display) client.current?.setDisplay(display);
  }, [display, workspaceId, computerId, profile, tabId, readOnly, enabled]);
  const send = useCallback((input: BrowserWireInput) => client.current?.send(input) ?? false, []);
  const connected = status.state !== "elsewhere" && status.state !== "error";
  useEffect(() => {
    if (!enabled || !features || !connect) return;
    connect({ send, connected, ...features });
    return () => connect(undefined);
  }, [connect, connected, enabled, send, features]);
  return {
    ...status,
    /** The daemon answered on the current connection. Its first picture can still be on the way. */
    attached: features !== undefined,
    send,
    retry: () => client.current?.start(),
    showHere: () => client.current?.start({ takeover: true }),
    setFrameCap: (fps: number) => client.current?.setFrameCap(fps),
  };
}
