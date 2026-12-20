import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { useEffect, useEffectEvent, useRef, useState } from "react";
import { toast } from "@compozy/ui";
import { subscribeToBrowser, type BrowserDesktopBridge } from "../lib/browser-desktop";
import type { ElectronBrowserHostProps } from "../components/electron-browser-host";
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

export function useDesktopPage({
  bridge,
  tab,
  annotationSessionId,
  onPick,
  onDevTools,
  onPopup,
}: ElectronBrowserHostProps & { bridge: BrowserDesktopBridge }) {
  const host = useRef<HTMLDivElement>(null);
  const id = tab.tab_id;
  const [cursor, setCursor] = useState<BrowserPoint>();
  const [failure, setFailure] = useState("");
  const [generation, retry] = useState(0);
  const [turn, setTurn] = useState(false);
  const popup = useEffectEvent(onPopup);
  const pick = useEffectEvent((point: BrowserPoint, sid: unknown) => {
    if (annotationSessionId && annotationSessionId === sid) onPick?.(point);
  });
  const tools = useEffectEvent((open: boolean) => onDevTools?.(open));
  useEffect(() => {
    const el = host.current;
    if (!el) return;
    let active = true;
    const guest = document.createElement("webview");
    let crashed = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const restart = () => {
      if (!active) return;
      active = false;
      clearTimeout(timer);
      setFailure("");
      retry(value => value + 1);
    };
    const scheduleRestart = (delay: number) => {
      clearTimeout(timer);
      timer = setTimeout(restart, delay);
    };
    const guestGone = () => {
      // Let a crash notification for this guest apply its retry delay or limit.
      if (!active || crashed || timer !== undefined) return;
      scheduleRestart(0);
    };
    const listen = (
      name: Parameters<BrowserDesktopBridge["on"]>[0],
      callback: (data: Record<string, unknown>) => void
    ) => subscribeToBrowser(bridge, id, name, callback);
    const unsubscribe = [
      listen("open_tab", restart),
      listen("popup", data => {
        if (typeof data.url === "string") popup(data.url);
      }),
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
      listen("crash", data => {
        if (!active) return;
        crashed = true;
        setFailure(
          data.exhausted
            ? m.browser_the_tab_stopped_responding({}, { locale: getLocale() })
            : m.browser_reconnecting({}, { locale: getLocale() })
        );
        if (data.exhausted) clearTimeout(timer);
        else scheduleRestart(Math.max(0, Number(data.delay)));
      }),
    ];
    guest.addEventListener("destroyed", guestGone);
    guest.addEventListener("close", guestGone);
    if (active)
      void bridge
        .authorize(id)
        .then(({ src, partition }) => {
          if (!active) return;
          guest.className = "flex size-full";
          guest.setAttribute("partition", partition);
          guest.setAttribute("src", src);
          el.replaceChildren(guest);
        })
        .catch(() => {
          if (active)
            setFailure(m.browser_could_not_attach_the_desktop_tab({}, { locale: getLocale() }));
        });
    return () => {
      active = false;
      clearTimeout(timer);
      for (const off of unsubscribe) off();
      guest.removeEventListener("destroyed", guestGone);
      guest.removeEventListener("close", guestGone);
      el.replaceChildren();
    };
  }, [bridge, id, generation]);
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
  }, [bridge, id, annotationSessionId, generation]);
  return { host, cursor, turn, failure, setFailure, retry };
}
