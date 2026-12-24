import { getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import {
  leaseDesktopGuest,
  retryDesktopGuest,
  type DesktopGuestFailure,
} from "../lib/desktop-guest-layer";
import {
  createContext,
  useContext,
  useLayoutEffect,
  useEffect,
  useEffectEvent,
  useRef,
  useState,
} from "react";
import { useQueryClient } from "@tanstack/react-query";
import { toast, useOverlayContainer } from "@compozy/ui";
import { useDocumentVisible } from "@/hooks/use-document-visible";
import { browserKeys } from "../lib/query-keys";
import { BrowserPageContext, dispatchPageEvent } from "./use-browser-page-events";
import { useBrowserTabStream } from "./use-browser-tab-stream";
import {
  acceptsDesktopInput,
  subscribeToBrowser,
  type BrowserDesktopBridge,
} from "../lib/browser-desktop";
import type { ElectronBrowserHostProps } from "../components/electron-browser-host";
import type { BrowserContextMenuEvent } from "../lib/browser-context-menu";
import { browserEventError, COPY_TOO_LARGE } from "../lib/browser-stream-error";
import type { BrowserPoint } from "../lib/browser-wire-client";

export function useDesktopPickCancellation(
  bridge: BrowserDesktopBridge | undefined,
  tabId: string,
  sessionId: string | undefined,
  onCancel: () => void
) {
  const cancel = useEffectEvent((id: unknown) => {
    if (sessionId && id === sessionId) onCancel();
  });
  useEffect(() => {
    if (!bridge || !sessionId) return;
    return subscribeToBrowser(bridge, tabId, "pick_cancelled", data => {
      cancel(data.annotation_session_id);
    });
  }, [bridge, tabId, sessionId]);
}

/** The pane whose modals open in a layer above the native page. */
export const DesktopOverlaysContext = createContext<HTMLElement | null>(null);

const guestFailures = {
  reconnecting: m.browser_reconnecting,
  unresponsive: m.browser_the_tab_stopped_responding,
  attach: m.browser_could_not_attach_the_desktop_tab,
};

function useDesktopGuest(bridge: BrowserDesktopBridge, tab: ElectronBrowserHostProps["tab"]) {
  const locale = useLocale();
  const host = useRef<HTMLDivElement>(null);
  const id = tab.tab_id;
  const preview = tab.viewport.mode === "fill" ? undefined : tab.viewport;
  const width = preview?.width;
  const height = preview?.height;
  const [failure, setFailure] = useState<DesktopGuestFailure>();
  const pane = useContext(DesktopOverlaysContext);
  const layer = useOverlayContainer();
  useLayoutEffect(() => {
    const element = host.current;
    if (element)
      return leaseDesktopGuest(bridge, id, {
        element,
        failure: setFailure,
        ready: !tab.control.draining,
        preview: width && height ? { width, height } : undefined,
        zoom: tab.zoom ?? 1,
        overlays: pane && layer ? { layer, pane } : undefined,
      });
  }, [bridge, id, tab.control.draining, width, height, tab.zoom, pane, layer]);
  return {
    host,
    failure: failure ? guestFailures[failure]({}, { locale }) : undefined,
    retry: () => retryDesktopGuest(id),
  };
}

export function useDesktopPage({
  bridge,
  scope,
  visible = true,
  tab,
  interactive,
  annotationSessionId,
  onPick,
  onDevTools,
  onPopup,
}: ElectronBrowserHostProps & { bridge: BrowserDesktopBridge }) {
  const guest = useDesktopGuest(bridge, tab);
  const locked = !acceptsDesktopInput(tab, interactive, annotationSessionId);
  const id = tab.tab_id;
  const client = useQueryClient();
  const page = useContext(BrowserPageContext);
  const documentVisible = useDocumentVisible();
  const refresh = () =>
    void client.invalidateQueries({ queryKey: browserKeys.tab(scope, id), exact: true });
  // The guest paints the page. The read viewer only signals changes to the operator's tab.
  useBrowserTabStream({
    scope,
    tabId: id,
    life: tab.life,
    enabled: visible && documentVisible && !tab.control.draining,
    readOnly: true,
    paused: true,
    visible,
    onFrame: () => {},
    onTabMissing: refresh,
    onEvent(event) {
      switch (event.type) {
        case "control":
        case "navigation":
        case "dialog":
        case "file_chooser":
          refresh();
          break;
        case "error":
          if (event.code === COPY_TOO_LARGE) toast.error(browserEventError(event));
          refresh();
          break;
        case "annotation_ended":
          page?.annotationEnded?.(event.annotation_session_id, event.document_seq);
          break;
        case "popup":
        case "clipboard":
        case "download":
        case "context_menu":
          if (!tab.vault_tainted) dispatchPageEvent(page, id, event);
          break;
      }
    },
  });
  const [cursor, setCursor] = useState<BrowserPoint>();
  const [turn, setTurn] = useState(false);
  const popup = useEffectEvent(onPopup);
  const pick = useEffectEvent((point: BrowserPoint, sid: unknown) => {
    if (annotationSessionId && annotationSessionId === sid) onPick?.(point);
  });
  const menu = useEffectEvent((data: Record<string, unknown>) => {
    if (tab.vault_tainted) return;
    const client = { x: Number(data.x), y: Number(data.y) };
    page?.menu?.({ ...(data as BrowserContextMenuEvent), client });
  });
  const tools = useEffectEvent((open: boolean) => onDevTools?.(open));
  useEffect(() => {
    const listen = (
      name: Parameters<BrowserDesktopBridge["on"]>[0],
      callback: (data: Record<string, unknown>) => void
    ) => subscribeToBrowser(bridge, id, name, callback);
    const unsubscribe = [
      listen("popup", data => {
        if (typeof data.url === "string") popup(data.url);
      }),
      listen("context_menu", data => menu(data)),
      listen("devtools", data => tools(Boolean(data.open))),
      listen("turn", data => {
        setTurn(Boolean(data.active));
        if (!data.active) setCursor(undefined);
      }),
      listen("pick", data =>
        pick({ x: Number(data.x), y: Number(data.y) }, data.annotation_session_id)
      ),
      listen("pointer", data => {
        const p = data.params as Partial<BrowserPoint> | undefined;
        if (typeof p?.x === "number" && typeof p.y === "number") setCursor({ x: p.x, y: p.y });
      }),
    ];
    return () => {
      for (const off of unsubscribe) off();
    };
  }, [bridge, id]);
  useEffect(() => {
    if (!annotationSessionId) return;
    void bridge
      .pick(id, annotationSessionId)
      .catch(() =>
        toast.error(m.browser_element_selection_is_unavailable({}, { locale: getLocale() }))
      );
    return () => {
      void bridge.pick(id, null).catch(() => undefined);
    };
  }, [bridge, id, annotationSessionId]);
  return { ...guest, locked, cursor: turn ? cursor : undefined };
}
