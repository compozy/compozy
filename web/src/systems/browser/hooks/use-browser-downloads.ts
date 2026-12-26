import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { toast } from "@compozy/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useSelector } from "@xstate/store-react";
import { useEffect, useRef } from "react";
import { browserApi } from "../adapters/browser-api";
import { browserDesktopBridge } from "../lib/browser-desktop";
import { saveBrowserFile, type BrowserDownloadRow } from "../lib/browser-download";
import type { BrowserWireEvent } from "../lib/browser-wire-client";
import { browserKeys } from "../lib/query-keys";
import { browserFeatureUnavailable, browserQueries } from "../lib/query-options";
import { browserDownloadsStore } from "../stores/browser-downloads-store";
import { browserTabKey } from "../stores/browser-tab-view-store";
import type { BrowserScope, BrowserTab } from "../types";

const noRows: readonly BrowserDownloadRow[] = [];

function transferError(reason: string | undefined) {
  const locale = getLocale();
  switch (reason) {
    case "expired":
      return m.browser_download_expired({}, { locale });
    case "stalled":
      return m.browser_the_site_stopped_sending_the_file({}, { locale });
    case "storage_full":
      return m.browser_download_storage_full({}, { locale });
    case "too_large":
      return m.browser_the_file_is_too_large_to_download({}, { locale });
    case "page_changed":
      return m.browser_the_page_changed_before_the_download_ended({}, { locale });
    case "queue_full":
      return m.browser_too_many_files_wait_for_download({}, { locale });
    default:
      return undefined;
  }
}

async function dismissFiles(
  scope: BrowserScope,
  id: string,
  files: readonly BrowserDownloadRow[],
  signal: AbortSignal
): Promise<void> {
  if (!files.length || signal.aborted) return;
  const batch = await Promise.allSettled(
    files.slice(0, 4).map(file => browserApi.dismissDownload(scope, id, file.id, signal))
  );
  if (batch.some(result => result.status === "rejected" || !result.value.ok))
    throw new Error(m.browser_could_not_clear_all_downloads_try_again({}, { locale: getLocale() }));
  return dismissFiles(scope, id, files.slice(4), signal);
}

function showFile({ id }: BrowserDownloadRow) {
  void browserDesktopBridge()
    ?.showDownload(id)
    .catch(() => toast.error(m.browser_could_not_show_the_file({}, { locale: getLocale() })));
}

/** The app removes the row. A file that ends at this moment keeps its row, which has the result. */
function cancelFile({ id }: BrowserDownloadRow) {
  void browserDesktopBridge()
    ?.cancelDownload?.(id)
    .catch(() => undefined);
}

/** A file that the app keeps, because the operator did not cause its download. */
async function saveAppFile({ id, name }: BrowserDownloadRow) {
  try {
    await browserDesktopBridge()?.saveDownload?.(id);
  } catch {
    // The file still waits, so the operator can try again.
    toast.error(
      m.browser_could_not_save_filename_to_downloads({ filename: name }, { locale: getLocale() })
    );
  }
}

/** The files of one tab: those that this client saved, then those that wait in the daemon. */
export function useBrowserDownloads(scope: BrowserScope, tab: BrowserTab, blocked: boolean) {
  const id = tab.tab_id;
  const key = browserTabKey(scope, id);
  const client = useQueryClient();
  const list = useQuery({
    ...browserQueries.downloads(scope, id),
    enabled: query =>
      !blocked &&
      Boolean(tab.viewer && scope.workspaceId) &&
      !browserFeatureUnavailable(query.state.error),
    retry: false,
  });
  // An older daemon has no list. Then this client keeps what the stream told it.
  const supported = Boolean(tab.viewer) && !browserFeatureUnavailable(list.error);
  const rows = useSelector(browserDownloadsStore, state => state.context.rows[key]) ?? noRows;
  const operation = useRef<AbortController | null>(null);
  useEffect(() => () => operation.current?.abort(), [id, blocked]);
  const own = supported ? rows.filter(row => row.status) : rows;
  // The daemon sends the newest file first, as the store of this client does.
  const listed = supported
    ? (list.data?.downloads ?? []).map(
        ({ download_id: file, filename: name, size }): BrowserDownloadRow => ({
          id: file,
          name,
          size,
        })
      )
    : noRows;
  const waiting = listed.filter(file => !own.some(row => row.id === file.id));
  const refresh = () =>
    void client.invalidateQueries({ queryKey: browserKeys.downloads(scope, id) });
  const show = (row: BrowserDownloadRow) => browserDownloadsStore.trigger.fileChanged({ key, row });

  /** The operator can go to another tab. The file still arrives, and its row stays. */
  async function save({ id: file, name, size }: BrowserDownloadRow) {
    const row = { id: file, name, size };
    show({ ...row, status: "progress" });
    try {
      saveBrowserFile(await browserApi.download(scope, id, file), name);
    } catch (error) {
      show({
        ...row,
        status: "failed",
        error: error instanceof Error ? error.message : undefined,
      });
      return;
    }
    show({ ...row, status: "done" });
    if (!supported) return;
    // The daemon can keep a saved file. The row of this client hides it.
    await browserApi.dismissDownload(scope, id, file).catch(() => undefined);
    refresh();
  }
  function receive(file: BrowserDownloadRow, autoSave = false) {
    if (blocked) return;
    // A stream can repeat a message before the next render. One gesture saves one file.
    const known = browserDownloadsStore
      .getSnapshot()
      .context.rows[key]?.some(row => row.id === file.id);
    if (autoSave) {
      if (!known) void save(file);
      return;
    }
    // A stream can replay a download while the first list request is still in flight.
    if ((!supported || list.isPending) && !known) show(file);
    if (supported) refresh();
  }
  /** The daemon receives the file of a page first. This row leaves when the file is ready. */
  function transfer(event: Extract<BrowserWireEvent, { type: "download" }>) {
    const { transfer_id: file, filename: name, state, size, received, reason } = event;
    if (blocked || !file) return;
    const row = { id: file, name: name || "download", size, transfer: true } as const;
    if (state === "failed") show({ ...row, status: "failed", error: transferError(reason) });
    else if (state === "ready") browserDownloadsStore.trigger.transferEnded({ key, id: file });
    else show({ ...row, received, status: "progress" });
  }
  const clear = useMutation({
    mutationFn: async () => {
      operation.current?.abort();
      const controller = new AbortController();
      operation.current = controller;
      // The daemon still has a file that failed here. Without its row it would wait again.
      const files = listed.filter(
        file => !own.some(row => row.id === file.id && row.status === "progress")
      );
      await dismissFiles(scope, id, files, controller.signal);
      return new Set(files.map(file => file.id));
    },
    onSuccess: dismissed => {
      client.setQueryData(
        browserQueries.downloads(scope, id).queryKey,
        current =>
          current && {
            ...current,
            downloads: current.downloads.filter(file => !dismissed.has(file.download_id)),
          }
      );
      browserDownloadsStore.trigger.filesCleared({ key });
    },
    onSettled: () => {
      if (supported) refresh();
    },
  });
  const bridge = tab.runtime === "desktop" ? browserDesktopBridge() : undefined;
  const native = Boolean(bridge);
  return {
    receive,
    transfer,
    /** A new stream names each file that is not ready, so an earlier row can be old. */
    attached: () => browserDownloadsStore.trigger.transferEnded({ key }),
    view: {
      items: blocked ? noRows : [...own, ...waiting],
      onSave: (file: BrowserDownloadRow) =>
        void (native && file.status === "kept" ? saveAppFile(file) : save(file)),
      onCancel: bridge?.cancelDownload ? cancelFile : undefined,
      // The app of the operator saves these files, and it cannot start one again.
      onRetry: native ? undefined : (file: BrowserDownloadRow) => void save(file),
      onShow: native ? showFile : undefined,
      onClear: () => clear.mutate(),
      busy: clear.isPending,
      error: clear.error?.message ?? (supported ? list.error?.message : undefined),
    },
  };
}
