import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { useState } from "react";
import { BrowserInfobar } from "@/systems/browser/components/browser-infobar";
import { BrowserScene } from "../browser-ux-shared/browser-scene";
import { useBrowser } from "../browser-ux-shared/hooks/use-browser";
import { BACKGROUND, type Page } from "../browser-ux-shared/model";
import { Downloads, type DownloadItem } from "./downloads";
import { PdfPage } from "./pdf-page";

export const meta = definePrototype({
  title: "Downloads, copy and PDF",
  spec: "browser-ux",
  surface: "S11",
  route: "/browser/$tabId",
  roles: ["operator"],
  states: [
    { id: "progress", label: "A file downloads" },
    { id: "done", label: "Saved without a question" },
    { id: "failed", label: "The disk is full" },
    { id: "agent", label: "A file from an agent waits for you" },
    { id: "unknown", label: "The cause of the download is not known" },
    { id: "clipboard", label: "The host refused the clipboard" },
    { id: "pdf", label: "A PDF opens in the page area" },
  ],
});

const RECEIPT: DownloadItem = {
  id: "receipt",
  name: "receipt-4102.pdf",
  size: "184 KB",
  status: "done",
};

const ORDERS: DownloadItem = {
  id: "orders",
  name: "orders-2026-12.csv",
  size: "24 MB",
  status: "progress",
  progress: 62,
};

const ITEMS: Record<string, readonly DownloadItem[]> = {
  progress: [ORDERS, RECEIPT],
  done: [{ ...ORDERS, status: "done" }, RECEIPT],
  failed: [{ ...ORDERS, status: "failed", note: "Not enough disk space" }, RECEIPT],
  agent: [
    {
      id: "report",
      name: "contrast-report.html",
      size: "42 KB",
      status: "kept",
      note: "From Accessibility reviewer",
    },
    RECEIPT,
  ],
  unknown: [
    { id: "export", name: "export.zip", size: "3.1 MB", status: "kept", note: "Not saved yet" },
    RECEIPT,
  ],
};

const PDF: Page = {
  id: "pdf",
  title: "receipt-4102.pdf",
  url: "http://localhost:5173/receipt/4102.pdf",
  site: "store",
};

function Scene({ state }: { state: string }) {
  const pdf = state === "pdf";
  const browser = useBrowser(
    pdf ? { ...BACKGROUND, pages: [PDF, ...BACKGROUND.pages], activeId: PDF.id } : BACKGROUND
  );
  const [items, setItems] = useState(ITEMS[state] ?? []);
  const [refused, setRefused] = useState(state === "clipboard");
  const change = (id: string, fields: Partial<DownloadItem> | null) =>
    setItems(
      items.flatMap(item => (item.id !== id ? [item] : fields ? [{ ...item, ...fields }] : []))
    );
  return (
    <BrowserScene
      browser={browser}
      toolbarProps={{
        downloads:
          items.length > 0 ? (
            <Downloads
              items={items}
              defaultOpen={state in ITEMS}
              onChange={change}
              onClear={() => setItems(items.filter(item => item.status === "progress"))}
            />
          ) : undefined,
      }}
      notices={
        refused ? (
          <BrowserInfobar
            text="Your browser refused access to the clipboard."
            label="Copy"
            action={() => setRefused(false)}
            dismiss={() => setRefused(false)}
          />
        ) : null
      }
    >
      {browser.activeId === PDF.id ? <PdfPage onDownload={() => setItems([RECEIPT])} /> : undefined}
    </BrowserScene>
  );
}

export default function Prototype({ state }: PrototypeProps) {
  return <Scene key={state} state={state} />;
}
