import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { toast } from "@compozy/ui";
import { browserDownloadsStore } from "../stores/browser-downloads-store";
import { browserTabKey } from "../stores/browser-tab-view-store";
import { subscribeToBrowser, type BrowserDesktopBridge } from "./browser-desktop";
import type { BrowserDownloadRow } from "./browser-download";

function bytes(value: unknown) {
  const count = Number(value);
  return count > 0 ? count : undefined;
}

function reportFile(
  bridge: BrowserDesktopBridge,
  { id, name, status, reason }: BrowserDownloadRow
) {
  const locale = getLocale();
  const options = { id: "browser-download-" + id, duration: 8000 };
  if (status === "failed") {
    toast.error(
      reason === "expired"
        ? m.browser_download_expired({}, { locale })
        : m.browser_could_not_save_filename_to_downloads({ filename: name }, { locale }),
      options
    );
    return;
  }
  toast.success(m.browser_saved_filename_to_downloads({ filename: name }, { locale }), {
    ...options,
    action: {
      label: m.browser_show_in_folder({}, { locale }),
      onClick: () => {
        void bridge
          .showDownload(id)
          .catch(() => toast.error(m.browser_could_not_show_the_file({}, { locale: getLocale() })));
      },
    },
  });
}

/** Puts the files that the app saves in the downloads list of their tab. */
export function subscribeDesktopDownloads(bridge: BrowserDesktopBridge, tab: string) {
  // The app shows only the tabs of its own computer.
  const key = browserTabKey({}, tab);
  const active = new Set<string>();
  let released = false;
  const unsubscribe = subscribeToBrowser(bridge, tab, "download", data => {
    const { download_id: id, filename: name, state } = data;
    if (typeof id !== "string" || typeof name !== "string") return;
    if (released && !active.has(id)) return;
    const size = bytes(data.total);
    if (state === "progressing") {
      active.add(id);
      browserDownloadsStore.trigger.fileChanged({
        key,
        row: { id, name, size, received: bytes(data.received) ?? 0, status: "progress" },
      });
      return;
    }
    active.delete(id);
    if (state === "cancelled") {
      // The operator asked for this end, so there is no result to report.
      browserDownloadsStore.trigger.fileRemoved({ key, id });
      if (released && !active.size) unsubscribe();
      return;
    }
    const row: BrowserDownloadRow = {
      id,
      name,
      size,
      status: state === "completed" ? "done" : state === "kept" ? "kept" : "failed",
    };
    if (state === "failed" && data.reason === "expired") {
      row.reason = data.reason;
    }
    browserDownloadsStore.trigger.fileChanged({ key, row });
    // A closed tab has no list.
    if (released && row.status !== "kept") reportFile(bridge, row);
    if (released && !active.size) unsubscribe();
  });
  // Electron can complete a download after its tab closes.
  return () => {
    released = true;
    if (!active.size) unsubscribe();
  };
}
