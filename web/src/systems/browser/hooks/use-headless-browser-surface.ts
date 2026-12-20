import { getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "@compozy/ui";
import { browserApi } from "../adapters/browser-api";
import { useBrowserTabStream } from "../hooks/use-browser-tab-stream";
import { installBrowserInput } from "../lib/browser-input";
import { browserKeys } from "../lib/query-keys";
import { saveBrowserFile } from "../lib/browser-download";
import type { BrowserWireEvent, BrowserPoint } from "../lib/browser-wire-client";
import type { BrowserScope, BrowserTab } from "../types";
export interface BrowserSurfaceProps {
  scope: BrowserScope;
  tab: BrowserTab;
  readOnly: boolean;
  interactive: boolean;
  agentName: string;
  onPopup: (url: string) => void;
  onReveal?: () => Promise<void>;
}
async function renderFrame(canvas: HTMLCanvasElement, jpeg: ArrayBuffer, signal: AbortSignal) {
  const bitmap = await createImageBitmap(new Blob([jpeg], { type: "image/jpeg" }));
  try {
    if (signal.aborted || !canvas.isConnected) return;
    if (canvas.width !== bitmap.width) canvas.width = bitmap.width;
    if (canvas.height !== bitmap.height) canvas.height = bitmap.height;
    const context = canvas.getContext("2d", { alpha: false });
    if (!context) throw new Error(m.browser_canvas_unavailable({}, { locale: getLocale() }));
    context.drawImage(bitmap, 0, 0);
  } finally {
    bitmap.close();
  }
}

export function useHeadlessBrowserSurface({
  scope,
  tab,
  readOnly,
  interactive,
  onPopup,
  onReveal,
}: BrowserSurfaceProps) {
  const locale = useLocale();

  const canvas = useRef<HTMLCanvasElement>(null);
  const client = useQueryClient();
  const tabId = tab.tab_id;
  const queryKey = browserKeys.tab(scope, tabId);
  const [cursor, setCursor] = useState<BrowserPoint>();
  const [pdf, setPdf] = useState<{ id: string; name: string }>();
  const [menu, setMenu] = useState<Extract<BrowserWireEvent, { type: "select_menu" }>>();
  const refresh = () => void client.invalidateQueries({ queryKey });
  const redacted = tab.vault_tainted;
  function onEvent(event: BrowserWireEvent) {
    switch (event.type) {
      case "control": {
        const { owner, draining, devtools, epoch, annotating, login_req_id } = event;
        if (typeof owner === "string")
          client.setQueryData<BrowserTab>(queryKey, old =>
            old && epoch >= old.control.epoch
              ? { ...old, control: { owner, epoch, draining, devtools, annotating, login_req_id } }
              : old
          );
        if (!owner?.startsWith("agent:")) setCursor(undefined);
        break;
      }
      case "viewport":
        if (event.viewport?.width && event.viewport.height)
          client.setQueryData<BrowserTab>(
            queryKey,
            old => old && { ...old, viewport: event.viewport }
          );
        break;
      case "pointer":
        if (event.active === false) setCursor(undefined);
        else if (typeof event.x === "number" && typeof event.y === "number")
          setCursor({ x: event.x, y: event.y });
        break;
      case "file_chooser":
      case "dialog":
      case "login_request":
      case "host_setup":
      case "gone":
        refresh();
        break;
      case "popup":
        if (!readOnly) onPopup(event.url);
        break;
      case "select_menu":
        if (interactive) setMenu(event);
        break;
      case "download": {
        const { download_id, doc_id, filename } = event;
        if (redacted) break;
        if (download_id) {
          toast.info(filename || m.browser_download_available({}, { locale }), {
            id: tabId + "-" + download_id,
            action: {
              label: m.browser_save({}, { locale }),
              onClick: () => {
                void browserApi
                  .download(scope, tabId, download_id)
                  .then(blob => saveBrowserFile(blob, filename || "download"))
                  .catch(() => toast.error(m.browser_download_failed({}, { locale })));
              },
            },
          });
        } else if (doc_id) {
          const name = filename || "document.pdf";
          toast.info(name, {
            id: tabId + "-pdf",
            action: {
              label: m.browser_open({}, { locale }),
              onClick: async () => {
                // The toast is global, but the dialog belongs to this window.
                if (!canvas.current) return;
                await onReveal?.();
                if (canvas.current) setPdf({ id: doc_id, name });
              },
            },
          });
        }
        break;
      }
      case "clipboard":
        if (interactive && event.text && !redacted)
          toast.info(m.browser_page_text_available({}, { locale }), {
            action: {
              label: m.browser_copy({}, { locale }),
              onClick: () =>
                void navigator.clipboard
                  .writeText(event.text)
                  .catch(() => toast.error(m.browser_clipboard_unavailable({}, { locale }))),
            },
          });
        break;
      case "error":
        toast.error(event.message || event.code || m.browser_browser_action_failed({}, { locale }));
        break;
    }
  }
  const stream = useBrowserTabStream({
    scope,
    tabId,
    readOnly,
    onEvent,
    paused: redacted,
    onFrame: (jpeg, signal) => {
      if (canvas.current && !redacted) return renderFrame(canvas.current, jpeg, signal);
    },
  });
  const canInput =
    interactive &&
    !readOnly &&
    !redacted &&
    (stream.state === "live" || stream.state === "degraded");
  const { send } = stream;
  const viewport = tab.viewport;
  useEffect(() => {
    const el = canvas.current;
    if (el && canInput) return installBrowserInput(el, viewport, send);
  }, [canInput, viewport, send]);
  return {
    stream,
    canvas,
    cursor,
    menu,
    setMenu,
    pdf,
    closePdf: () => setPdf(undefined),
    redacted,
    canInput,
    refresh,
    send,
    viewport,
  };
}
