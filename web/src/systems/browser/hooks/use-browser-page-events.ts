import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { createContext, useContext, useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { browserApi } from "../adapters/browser-api";
import type { BrowserNotice } from "../components/browser-infobar";
import { browserAddress, browserLocation } from "../lib/browser-address";
import { browserClientId } from "../lib/browser-client-id";
import type { BrowserPageMenuEvent } from "../lib/browser-context-menu";
import type { BrowserDownloadRow } from "../lib/browser-download";
import type { BrowserWireEvent } from "../lib/browser-wire-client";
import { desktopGuestElement } from "../lib/desktop-guest-layer";
import { refreshBrowserCatalog } from "../lib/query-catalog";
import { browserKeys } from "../lib/query-keys";
import type { BrowserScope, BrowserTab, BrowserWindowAppProps } from "../types";
import { useBrowserBlockedPopups } from "./use-browser-blocked-popups";
import { useBrowserDownloads } from "./use-browser-downloads";
import type { useBrowserOpenPage } from "./use-browser-open-page";
import type { BrowserPageStream } from "./use-browser-passive-actions";

type PopupEvent = Extract<BrowserWireEvent, { type: "popup" }>;
type DownloadEvent = Extract<BrowserWireEvent, { type: "download" }>;
/** A page that an older daemon or app opens only after the operator allows it. */
interface PopupRequest {
  url: string;
  /** The tab that already exists for the page. */
  tabId?: string;
}
interface PageEvents {
  /** The page's window is the one in use in this client's shell. */
  focused?: boolean;
  /** Gives the window the stream of the page on screen. */
  connect?: (stream: BrowserPageStream | undefined) => void;
  /** A stream of the page starts. The daemon repeats its state next. */
  attached?: () => void;
  annotationEnded?: (id: string, documentSeq: number) => void;
  /** Asks the operator about a page of an older daemon. */
  ask: (request: PopupRequest) => void;
  popup?: (event: PopupEvent) => void;
  copy?: (text: string) => void;
  download: (file: BrowserDownloadRow, autoSave?: boolean) => void;
  transfer?: (event: DownloadEvent) => void;
  menu?: (event: BrowserPageMenuEvent) => void;
}
export const BrowserPageContext = createContext<PageEvents | null>(null);

export function useBrowserPageFocus(
  scope: BrowserScope,
  tab: BrowserTab,
  take: () => Promise<boolean>,
  guestId?: string
) {
  const client = useQueryClient();
  const page = useRef<HTMLDivElement>(null);
  async function takeControl() {
    const trigger = document.activeElement;
    if (!(await take()) || !page.current || page.current.closest("[inert]")) return;
    if (document.activeElement !== trigger && document.activeElement !== document.body) return;
    const current = client.getQueryData<BrowserTab>(browserKeys.tab(scope, tab.tab_id)) ?? tab;
    // The prompt of a native page opens only after this change of control. Electron confirms the
    // focus of a webview later, and takes the keyboard from the prompt.
    if (guestId && (current.pending_dialog || current.pending_file_choosers?.length)) return;
    const target = guestId
      ? desktopGuestElement(guestId)
      : page.current.querySelector<HTMLElement>("canvas");
    target?.focus({ preventScroll: true });
  }
  return { page, takeControl };
}

/** The effects of a page that are the same in both runtimes. */
export function dispatchPageEvent(page: PageEvents | null, tabId: string, event: BrowserWireEvent) {
  switch (event.type) {
    case "popup":
      // Without `blocked`, an older daemon waits for the answer of the operator.
      if (event.blocked !== undefined && event.opener_tab_id === tabId) page?.popup?.(event);
      break;
    case "clipboard":
      if (event.text) page?.copy?.(event.text);
      break;
    case "download":
      if (event.transfer_id) page?.transfer?.(event);
      if (event.download_id)
        page?.download(
          { id: event.download_id, name: event.filename || "download", size: event.size },
          event.auto_save
        );
      break;
    case "context_menu":
      page?.menu?.(event);
      break;
  }
}

/** The PDF documents that the operator closed. A new stream names the last one again. */
const closedDocuments = new Set<string>();
// Two computers can give the same id to different documents.
const documentKey = (tabId: string, id: string) => tabId + "\n" + id;

export function useBrowserPageEvents({
  tabId,
  url,
  readOnly,
  redacted,
  onPopup,
}: {
  tabId: string;
  url: string;
  readOnly: boolean;
  redacted: boolean;
  onPopup: (url: string) => void;
}) {
  const page = useContext(BrowserPageContext);
  const [pdf, setPdf] = useState<{ id: string; name: string; page: string }>();
  function askAboutPopup({ url: address, tab_id: child, opener_tab_id: opener }: PopupEvent) {
    if (child === undefined && opener === undefined) return onPopup(address);
    if (opener !== tabId || typeof child !== "string" || !child || child === tabId) return;
    page?.ask({ tabId: child, url: address });
  }
  function onPageEvent(event: BrowserWireEvent) {
    if (event.type === "annotation_ended") {
      page?.annotationEnded?.(event.annotation_session_id, event.document_seq);
      return;
    }
    if (redacted || readOnly) return;
    if (event.type === "popup" && event.blocked === undefined) return askAboutPopup(event);
    if (event.type === "download" && event.doc_id && !event.download_id) {
      if (!closedDocuments.has(documentKey(tabId, event.doc_id)))
        setPdf({ id: event.doc_id, name: event.filename || "document.pdf", page: url });
      return;
    }
    dispatchPageEvent(page, tabId, event);
  }
  function closePdf() {
    if (pdf) closedDocuments.add(documentKey(tabId, pdf.id));
    setPdf(undefined);
  }
  // The document stays over the page that opened it. A navigation ends both.
  return { onPageEvent, pdf: pdf?.page === url ? pdf : undefined, closePdf };
}

function addRequest(requests: PopupRequest[], request: PopupRequest) {
  // Each registered child needs its own decision, even when two popups have the same URL.
  if (request.tabId)
    return requests.some(item => item.tabId === request.tabId) ? requests : [...requests, request];
  return [...requests.filter(item => item.tabId), request];
}

function requestMatchesPage(request: PopupRequest, from: string, to: string) {
  if (from === to) return true;
  // A fragment change leaves the registered child open until the operator decides.
  if (!from || !to || !request.tabId) return false;
  return from.split("#", 1)[0] === to.split("#", 1)[0];
}

function popupPrompt(url: string, locale: Locale) {
  const { host } = browserLocation(url);
  return host
    ? m.browser_this_page_wants_to_open_a_new_tab({ host }, { locale })
    : m.browser_this_page_wants_to_open_a_new_tab_label({}, { locale });
}

type OpenPage = ReturnType<typeof useBrowserOpenPage>;
interface InboxOptions extends OpenPage {
  interactive: boolean;
}

/** The Allow or Block question of older daemons and apps. It leaves with v0.10.0. */
function usePopupRequests(
  app: BrowserWindowAppProps,
  page: string,
  blocked: boolean,
  { interactive, open, openPage }: InboxOptions
) {
  const locale = useLocale();
  const client = useQueryClient();
  const close = useMutation({
    mutationFn: (tabId: string) => browserApi.closeTab(app, { tab_id: tabId }),
    onSuccess: (_, tabId) => {
      client.removeQueries({ queryKey: browserKeys.tab(app, tabId), type: "inactive" });
      void refreshBrowserCatalog(client, app);
    },
  });
  const [inbox, setInbox] = useState<{ page: string; requests: PopupRequest[] }>({
    page,
    requests: [],
  });
  if (inbox.page !== page)
    setInbox({
      page,
      requests: inbox.requests.filter(item => requestMatchesPage(item, inbox.page, page)),
    });
  function ask(request: PopupRequest) {
    if (blocked) return;
    setInbox(previous =>
      requestMatchesPage(request, page, previous.page)
        ? { ...previous, requests: addRequest(previous.requests, request) }
        : previous
    );
  }
  const [failure, setFailure] = useState<{ request: PopupRequest; message: string }>();
  const item = inbox.page === page && !blocked ? inbox.requests[0] : undefined;
  const pending = open.isPending || close.isPending || !interactive;
  function dismiss() {
    setInbox(previous => ({
      ...previous,
      requests: previous.requests.filter(entry => entry !== item),
    }));
    close.reset();
  }
  function finishChild() {
    void client.invalidateQueries({ queryKey: browserKeys.tabs(app) });
    dismiss();
  }
  function block({ tabId }: PopupRequest) {
    if (!tabId) return dismiss();
    close.mutate(tabId, { onSuccess: finishChild });
  }
  function allow(request: PopupRequest) {
    const { tabId, url } = request;
    if (!tabId) {
      setFailure(undefined);
      // The question stays on screen and shows the failure, so no other message is necessary.
      const onFailed = ({ message }: Error) => setFailure({ request, message });
      return openPage(url, { onOpened: dismiss, onFailed });
    }
    finishChild();
    app.onOpenTab(tabId);
  }
  function notice(): BrowserNotice | undefined {
    if (!item) return;
    const closeFailed = close.isError && close.variables === item.tabId;
    return {
      text: closeFailed
        ? m.browser_could_not_close_the_popup_try_again({}, { locale })
        : failure?.request === item
          ? failure.message
          : popupPrompt(item.url, locale),
      label: m.browser_allow({}, { locale }),
      pending,
      action: () => {
        if (!pending) allow(item);
      },
      dismissLabel: m.browser_block({}, { locale }),
      dismiss: () => {
        if (!pending) block(item);
      },
    };
  }
  return { ask, notice: notice() };
}

/** Text that the page copied and that the operator's browser did not accept. */
function useRefusedCopy(page: string) {
  const [refused, setRefused] = useState<{ page: string; text: string }>();
  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      setRefused(undefined);
    } catch {
      setRefused({ page, text });
    }
  }
  return {
    copy,
    refusedCopy:
      refused && refused.page === page
        ? { onCopy: () => void copy(refused.text), onDismiss: () => setRefused(undefined) }
        : undefined,
  };
}

export function useBrowserPageInbox(
  app: BrowserWindowAppProps,
  tab: BrowserTab,
  options: InboxOptions
) {
  const blocked = Boolean(app.readOnly || tab.vault_tainted);
  const page = blocked ? "" : tab.url;
  const { ask, notice } = usePopupRequests(app, page, blocked, options);
  const downloads = useBrowserDownloads(app, tab, blocked);
  const { popups, addPopup, removePopup } = useBrowserBlockedPopups(page);
  const { copy, refusedCopy } = useRefusedCopy(page);
  async function receivePopup(event: PopupEvent) {
    if (blocked) return;
    if (event.blocked) return addPopup(event.url);
    // Each client gets the event. Only the client of the gesture goes to the new page.
    if (!event.tab_id || !event.foreground || event.client_id !== (await browserClientId())) return;
    if (app.onOpenPopup) app.onOpenPopup(event.tab_id, tab.tab_id);
    else app.onOpenTab(event.tab_id);
  }
  return {
    openPopup(value: string) {
      const url = /^https?:\/\//i.test(value) && browserAddress(value);
      if (url) ask({ url });
    },
    notice,
    refusedCopy,
    popups: {
      items: popups,
      onOpen: (popup: (typeof popups)[number]) =>
        options.openPage(popup.url, { onOpened: () => removePopup(popup) }),
    },
    pageEvents: {
      ask,
      popup: (event: PopupEvent) => void receivePopup(event),
      copy: (text: string) => {
        if (!blocked) void copy(text);
      },
      download: downloads.receive,
      transfer: downloads.transfer,
      attached: downloads.attached,
    },
    downloads: downloads.view,
  };
}
