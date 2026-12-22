import { useCallback, useEffect, useEffectEvent, useRef, useState } from "react";
import {
  BrowserWireClient,
  type BrowserWireOptions,
  type BrowserWireInput,
  type BrowserStreamState,
  type StreamDisplay,
} from "../lib/browser-wire-client";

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
  enabled = true,
}: Omit<BrowserWireOptions, "onStatus" | "wake"> & {
  paused?: boolean;
  /** The page is the selected page of a window on screen. */
  visible?: boolean;
  enabled?: boolean;
  display?: StreamDisplay;
}) {
  const [status, setStatus] = useState<{ state: BrowserStreamState; reason?: string }>({
    state: "connecting",
  });
  const client = useRef<BrowserWireClient | null>(null);
  const frame = useEffectEvent(onFrame);
  const event = useEffectEvent(onEvent);
  const tabMissing = useEffectEvent(() => onTabMissing?.());
  const report = useEffectEvent((connection: BrowserWireClient) => {
    connection.pause(document.hidden || paused);
    connection.setOnScreen(!document.hidden && visible);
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
      onStatus: (state, reason) =>
        setStatus(previous =>
          previous.state === state && previous.reason === reason ? previous : { state, reason }
        ),
    });
    client.current = connection;
    const visibility = () => report(connection);
    visibility();
    document.addEventListener("visibilitychange", visibility);
    connection.start();
    return () => {
      document.removeEventListener("visibilitychange", visibility);
      client.current = null;
      connection.close();
    };
  }, [workspaceId, computerId, profile, tabId, readOnly, enabled]);
  useEffect(() => {
    if (client.current) report(client.current);
  }, [paused, visible]);
  useEffect(() => {
    if (display) client.current?.setDisplay(display);
  }, [display, workspaceId, computerId, profile, tabId, readOnly, enabled]);
  const send = useCallback((input: BrowserWireInput) => client.current?.send(input) ?? false, []);
  return {
    ...status,
    send,
    retry: () => client.current?.start(),
    showHere: () => client.current?.start({ takeover: true }),
    setFrameCap: (fps: number) => client.current?.setFrameCap(fps),
  };
}
