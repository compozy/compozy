import { getLocale, type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { createContext, useContext, useEffect, useRef, useState, type RefObject } from "react";
import { toast } from "@compozy/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { browserApi } from "../adapters/browser-api";
import { browserAddress, browserLocation } from "../lib/browser-address";
import { saveBrowserFile } from "../lib/browser-download";
import { refreshBrowserCatalog } from "../lib/query-catalog";
import { browserFeatureUnavailable, browserQueries } from "../lib/query-options";
import { browserKeys } from "../lib/query-keys";
import type { BrowserWireEvent } from "../lib/browser-wire-client";
import type { BrowserScope, BrowserTab, BrowserWindowAppProps } from "../types";
import { useBrowserTabs } from "./use-browser-tabs";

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
type PopupNotice = { kind: "popup"; url: string; tabId?: string };
type PageNotice =
  | PopupNotice
  | { kind: "clipboard"; text: string }
  | { kind: "pdf"; name: string; open: () => void };
interface DownloadRow {
  id: string;
  name: string;
  size?: number;
}
interface PageEvents {
  /** The page's window is the one in use in this client's shell. */
  focused?: boolean;
  annotationEnded?: (id: string, documentSeq: number) => void;
  notify: (notice: PageNotice) => void;
  download: (file: DownloadRow) => void;
}
export const BrowserPageContext = createContext<PageEvents | null>(null);

export function useBrowserPageFocus(take: () => Promise<boolean>, guestId?: string) {
  const page = useRef<HTMLDivElement>(null);
  async function takeControl() {
    const trigger = document.activeElement;
    if (!(await take()) || !page.current || page.current.closest("[inert]")) return;
    if (document.activeElement !== trigger && document.activeElement !== document.body) return;
    // The native guest stays in its own stage when its window changes panes.
    const target = guestId
      ? document.querySelector<HTMLElement>(`[data-browser-guest="${CSS.escape(guestId)}"] webview`)
      : page.current.querySelector("canvas");
    target?.focus({ preventScroll: true });
  }
  return { page, takeControl };
}

export function useBrowserPageEvents({
  tabId,
  canvas,
  readOnly,
  interactive,
  redacted,
  onPopup,
}: BrowserPageEventsProps) {
  const inbox = useContext(BrowserPageContext);
  const [pdf, setPdf] = useState<{ id: string; name: string }>();
  function receivePopup(event: Extract<BrowserWireEvent, { type: "popup" }>) {
    const child = "tab_id" in event ? event.tab_id : undefined;
    const opener = "opener_tab_id" in event ? event.opener_tab_id : undefined;
    if (child === undefined && opener === undefined) return onPopup(event.url);
    if (opener !== tabId || typeof child !== "string" || !child || child === tabId) return;
    inbox?.notify({ kind: "popup", tabId: child, url: event.url });
  }
  function onPageEvent(event: BrowserWireEvent) {
    if (event.type === "annotation_ended") {
      inbox?.annotationEnded?.(event.annotation_session_id, event.document_seq);
      return;
    }
    if (redacted || readOnly) return;
    if (event.type === "popup") return receivePopup(event);
    if (event.type === "clipboard" && interactive && event.text)
      inbox?.notify({ kind: "clipboard", text: event.text });
    if (event.type !== "download") return;
    const { download_id, doc_id, filename } = event;
    if (download_id) {
      inbox?.download({ id: download_id, name: filename || "download" });
    } else if (doc_id) {
      const name = filename || "document.pdf";
      inbox?.notify({
        kind: "pdf",
        name,
        open: () => {
          if (canvas.current) setPdf({ id: doc_id, name });
        },
      });
    }
  }
  return { onPageEvent, pdf, closePdf: () => setPdf(undefined) };
}

function enqueueNotice(notices: PageNotice[], notice: PageNotice) {
  // Each registered child needs its own decision, even when two popups have the same URL.
  if (notice.kind === "popup" && notice.tabId) {
    if (notices.some(item => item.kind === "popup" && item.tabId === notice.tabId)) return notices;
    return [...notices, notice];
  }
  const rest = notices.filter(
    item => item.kind !== notice.kind || (item.kind === "popup" && item.tabId)
  );
  return [...rest, notice];
}

function noticeMatchesPage(notice: PageNotice, from: string, to: string) {
  if (from === to) return true;
  // A fragment change leaves the registered child open until the operator decides.
  if (!from || !to || notice.kind !== "popup" || !notice.tabId) return false;
  return from.split("#", 1)[0] === to.split("#", 1)[0];
}

function popupPrompt(url: string, locale: Locale = getLocale()) {
  const { host } = browserLocation(url);
  return host
    ? m.browser_this_page_wants_to_open_a_new_tab({ host }, { locale })
    : m.browser_this_page_wants_to_open_a_new_tab_label({}, { locale });
}

export function useBrowserPageInbox(
  app: BrowserWindowAppProps & { visible?: boolean },
  tab: BrowserTab,
  interactive: boolean
) {
  const locale = useLocale();

  const client = useQueryClient();
  const { open } = useBrowserTabs(app, false);
  const close = useMutation({
    mutationFn: (tabId: string) => browserApi.closeTab(app, { tab_id: tabId }),
    onSuccess: (_, tabId) => {
      client.removeQueries({ queryKey: browserKeys.tab(app, tabId), type: "inactive" });
      void refreshBrowserCatalog(client, app);
    },
  });
  const blocked = Boolean(app.readOnly || tab.vault_tainted);
  const downloads = useDownloads(app, tab, blocked);
  const [inbox, setInbox] = useState<{ page: string; notices: PageNotice[] }>({
    page: tab.url,
    notices: [],
  });
  const [copyFailed, setCopyFailed] = useState(false);
  const page = blocked ? "" : tab.url;
  if (inbox.page !== page) {
    setInbox({
      page,
      notices: inbox.notices.filter(item => noticeMatchesPage(item, inbox.page, page)),
    });
    setCopyFailed(false);
  }
  function notify(notice: PageNotice) {
    if (blocked) return;
    if (app.visible === false && notice.kind !== "clipboard" && app.onReveal) {
      const reveal = app.onReveal;
      toast.info(tab.title || m.browser_browser({}, { locale }), {
        description:
          notice.kind === "popup"
            ? m.browser_this_page_wants_to_open_a_tab({}, { locale })
            : m.browser_pdf_ready({}, { locale }),
        action: { label: m.browser_show_tab({}, { locale }), onClick: () => void reveal() },
      });
    }
    setInbox(previous => {
      if (!noticeMatchesPage(notice, page, previous.page)) return previous;
      return { ...previous, notices: enqueueNotice(previous.notices, notice) };
    });
  }
  const item = inbox.notices[0];
  function dismiss() {
    setInbox(previous => ({
      ...previous,
      notices: previous.notices.filter(entry => entry !== item),
    }));
    setCopyFailed(false);
    open.reset();
    close.reset();
  }
  function openPopup(value: string) {
    const url = /^https?:\/\//i.test(value) && browserAddress(value);
    if (url) notify({ kind: "popup", url });
  }
  const popupPending = open.isPending || close.isPending || !interactive || blocked;
  function finishChild() {
    void client.invalidateQueries({ queryKey: browserKeys.tabs(app) });
    dismiss();
  }
  function blockPopup({ tabId }: PopupNotice) {
    if (popupPending) return;
    if (!tabId) return dismiss();
    close.mutate(tabId, { onSuccess: finishChild });
  }
  function allowPopup({ tabId, url }: PopupNotice) {
    if (popupPending) return;
    if (tabId) {
      finishChild();
      app.onOpenTab(tabId);
      return;
    }
    open.mutate(
      {
        url,
        session_id: tab.home_session_id || undefined,
        browser_profile: tab.browser_profile,
        ephemeral: tab.browser_profile === "incognito",
        reuse_existing: false,
        reveal: true,
        runtime: tab.runtime,
        viewport: tab.viewport,
      },
      {
        onSuccess: result => {
          dismiss();
          if ("tab_id" in result) app.onOpenTab(result.tab_id);
          else app.onOpenStart?.();
        },
      }
    );
  }
  function currentNotice() {
    if (!item || blocked || inbox.page !== page) return;
    switch (item.kind) {
      case "popup": {
        const closeFailed = close.isError && close.variables === item.tabId;
        return {
          text: closeFailed
            ? m.browser_could_not_close_the_popup_try_again({}, { locale })
            : (open.error?.message ?? popupPrompt(item.url, locale)),
          label: m.browser_allow({}, { locale }),
          pending: popupPending,
          action: () => allowPopup(item),
          dismissLabel: m.browser_block({}, { locale }),
          dismiss: () => blockPopup(item),
        };
      }
      case "pdf":
        return {
          text: m.browser_pdf_ready_name({ name: item.name }, { locale }),
          label: m.browser_open({}, { locale }),
          action: () => {
            item.open();
            dismiss();
          },
          dismiss,
        };
      case "clipboard":
        return {
          text: copyFailed
            ? m.browser_could_not_copy_the_page_text({}, { locale })
            : m.browser_copy_the_page_s_selected_text({}, { locale }),
          label: copyFailed ? m.browser_retry({}, { locale }) : m.browser_copy({}, { locale }),
          pending: !interactive,
          action: async () => {
            try {
              await navigator.clipboard.writeText(item.text);
              dismiss();
            } catch {
              setCopyFailed(true);
            }
          },
          dismiss,
        };
    }
  }
  return {
    openPopup,
    notice: currentNotice(),
    pageEvents: { notify, download: downloads.receive },
    downloads: downloads.view,
  };
}

async function clearDownloads(
  scope: BrowserScope,
  id: string,
  items: DownloadRow[],
  signal: AbortSignal
): Promise<void> {
  if (!items.length || signal.aborted) return;
  const batch = await Promise.allSettled(
    items.slice(0, 4).map(item => browserApi.dismissDownload(scope, id, item.id, signal))
  );
  if (batch.some(result => result.status === "rejected" || !result.value.ok))
    throw new Error(m.browser_could_not_clear_all_downloads_try_again({}, { locale: getLocale() }));
  return clearDownloads(scope, id, items.slice(4), signal);
}

function useDownloads(scope: BrowserScope, tab: BrowserTab, blocked: boolean) {
  const locale = useLocale();

  const id = tab.tab_id;
  const client = useQueryClient();
  const options = browserQueries.downloads(scope, id);
  const list = useQuery({
    ...options,
    enabled: query =>
      !blocked &&
      Boolean(tab.viewer && scope.workspaceId) &&
      !browserFeatureUnavailable(query.state.error),
    retry: false,
  });
  const supported = Boolean(tab.viewer) && !browserFeatureUnavailable(list.error);
  const [legacy, setLegacy] = useState<DownloadRow[]>([]);
  const operation = useRef<AbortController | null>(null);
  useEffect(() => () => operation.current?.abort(), [id, blocked]);
  const items = blocked
    ? []
    : supported
      ? (list.data?.downloads ?? [])
          .map(file => ({ id: file.download_id, name: file.filename, size: file.size }))
          .reverse()
      : legacy;
  const refresh = () =>
    void client.invalidateQueries({ queryKey: browserKeys.downloads(scope, id) });
  function receive(row: DownloadRow) {
    if (blocked) return;
    // A stream can replay a download while the first list request is still in flight.
    if (!supported || list.isPending)
      setLegacy(prev => [row, ...prev.filter(file => file.id !== row.id)].slice(0, 100));
    if (supported) refresh();
  }
  const mutation = useMutation({
    mutationFn: async (file: DownloadRow | null) => {
      if (blocked || operation.current) return;
      const controller = new AbortController();
      operation.current = controller;
      try {
        if (file) {
          const blob = await browserApi.download(scope, id, file.id, controller.signal);
          if (controller.signal.aborted) return;
          saveBrowserFile(blob, file.name);
          if (supported) {
            const result = await browserApi.dismissDownload(scope, id, file.id, controller.signal);
            if (!result.ok)
              throw new Error(m.browser_the_file_was_saved_clear_the_list_to({}, { locale }));
          } else setLegacy(previous => previous.filter(row => row.id !== file.id));
        } else if (supported) {
          await clearDownloads(scope, id, items, controller.signal);
        } else setLegacy([]);
      } finally {
        operation.current = null;
      }
    },
    onSettled: () => {
      if (supported) refresh();
    },
  });
  return {
    receive,
    view: {
      items,
      onSave: (item: DownloadRow) => mutation.mutate(item),
      onClear: () => mutation.mutate(null),
      busy: mutation.isPending,
      error: mutation.error?.message ?? (supported ? list.error?.message : undefined),
    },
  };
}
