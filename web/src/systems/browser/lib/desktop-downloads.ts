import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { toast } from "@compozy/ui";
import { subscribeToBrowser, type BrowserDesktopBridge } from "./browser-desktop";

function progress(received: number, total: number, locale: Locale = getLocale()) {
  if (total > 0) return Math.min(99, Math.floor((received / total) * 100)) + "%";
  return m.browser_size_bytes({ size: received.toLocaleString(locale) }, { locale });
}

export function subscribeDesktopDownloads(bridge: BrowserDesktopBridge, tab: string) {
  const active = new Set<string>();
  let released = false;
  const unsubscribe = subscribeToBrowser(bridge, tab, "download", data => {
    const { download_id: download, filename, state } = data;
    if (typeof download !== "string" || typeof filename !== "string") return;
    if (released && !active.has(download)) return;
    const locale = getLocale();
    const id = "browser-download-" + download;
    if (state === "progressing") {
      active.add(download);
      toast.info(m.browser_downloading_filename({ filename }, { locale }), {
        id,
        description: progress(Number(data.received), Number(data.total), locale),
        duration: Infinity,
      });
      return;
    }
    active.delete(download);
    if (released && !active.size) unsubscribe();
    if (state === "completed") {
      toast.success(m.browser_saved_filename_to_downloads({ filename }, { locale }), {
        id,
        description: null,
        duration: 8000,
        action: {
          label: m.browser_show_in_folder({}, { locale }),
          onClick: () => {
            void bridge
              .showDownload(download)
              .catch(() =>
                toast.error(m.browser_could_not_show_the_file({}, { locale: getLocale() }))
              );
          },
        },
      });
    } else {
      toast.error(m.browser_could_not_save_filename_to_downloads({ filename }, { locale }), {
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
