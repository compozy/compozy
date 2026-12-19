import { toast } from "@compozy/ui";
import { subscribeToBrowser, type BrowserDesktopBridge } from "./browser-desktop";

function progress(received: number, total: number) {
  if (total > 0) return Math.min(99, Math.floor((received / total) * 100)) + "%";
  return received.toLocaleString() + " bytes";
}

export function subscribeDesktopDownloads(bridge: BrowserDesktopBridge, tab: string) {
  const active = new Set<string>();
  let released = false;
  const unsubscribe = subscribeToBrowser(bridge, tab, "download", data => {
    const { download_id: download, filename, state } = data;
    if (typeof download !== "string" || typeof filename !== "string") return;
    if (released && !active.has(download)) return;
    const id = "browser-download-" + download;
    if (state === "progressing") {
      active.add(download);
      toast.info(`Downloading ${filename}`, {
        id,
        description: progress(Number(data.received), Number(data.total)),
        duration: Infinity,
      });
      return;
    }
    active.delete(download);
    if (released && !active.size) unsubscribe();
    if (state === "completed") {
      toast.success(`Saved ${filename} to Downloads`, {
        id,
        description: null,
        duration: 8000,
        action: {
          label: "Show in folder",
          onClick: () => {
            void bridge.showDownload(download).catch(() => toast.error("Could not show the file."));
          },
        },
      });
    } else {
      toast.error(`Could not save ${filename} to Downloads.`, {
        id,
        description: null,
        duration: 8000,
      });
    }
  });
  // Electron can complete a download after its tab closes.
  return () => {
    released = true;
    if (!active.size) unsubscribe();
  };
}
