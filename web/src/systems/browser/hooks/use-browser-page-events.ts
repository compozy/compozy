import { useState, type RefObject } from "react";
import { toast } from "@compozy/ui";
import { browserApi } from "../adapters/browser-api";
import { saveBrowserFile } from "../lib/browser-download";
import type { BrowserWireEvent } from "../lib/browser-wire-client";
import type { BrowserScope } from "../types";

interface BrowserPageEventsProps {
  scope: BrowserScope;
  tabId: string;
  canvas: RefObject<HTMLCanvasElement | null>;
  readOnly: boolean;
  interactive: boolean;
  redacted: boolean;
  onPopup: (url: string) => void;
  onReveal?: () => Promise<void>;
}

export function useBrowserPageEvents({
  scope,
  tabId,
  canvas,
  readOnly,
  interactive,
  redacted,
  onPopup,
  onReveal,
}: BrowserPageEventsProps) {
  const [pdf, setPdf] = useState<{ id: string; name: string }>();
  function onPageEvent(event: BrowserWireEvent) {
    switch (event.type) {
      case "popup":
        if (!readOnly) onPopup(event.url);
        break;
      case "download": {
        const { download_id, doc_id, filename } = event;
        if (redacted) break;
        if (download_id) {
          toast.info(filename || "Download available", {
            id: tabId + "-" + download_id,
            action: {
              label: "Save",
              onClick: () => {
                void browserApi
                  .download(scope, tabId, download_id)
                  .then(blob => saveBrowserFile(blob, filename || "download"))
                  .catch(() => toast.error("Download failed."));
              },
            },
          });
        } else if (doc_id) {
          const name = filename || "document.pdf";
          toast.info(name, {
            id: tabId + "-pdf",
            action: {
              label: "Open",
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
          toast.info("Page text available", {
            action: {
              label: "Copy",
              onClick: () =>
                void navigator.clipboard
                  .writeText(event.text)
                  .catch(() => toast.error("Clipboard unavailable.")),
            },
          });
        break;
    }
  }
  return { onPageEvent, pdf, closePdf: () => setPdf(undefined) };
}
