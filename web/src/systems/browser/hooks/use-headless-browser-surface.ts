import { getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import {
  useContext,
  useEffect,
  useEffectEvent,
  useLayoutEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "@compozy/ui";
import { useBrowserPageEvents } from "./use-browser-page-events";
import { useBrowserTabStream } from "./use-browser-tab-stream";
import { useDisplayScale, type BrowserDisplay } from "./use-display-scale";
import { usePageMarks } from "./use-page-marks";
import { browserCanvasSize, browserCursor, installBrowserInput } from "../lib/browser-input";
import { BrowserPageFirstKeys, BrowserShellContext } from "../lib/browser-shell-keys";
import { browserKeys } from "../lib/query-keys";
import { browserEventError } from "../lib/browser-stream-error";
import {
  PAGE_RESIZED,
  type BrowserFrameViewport,
  type BrowserWireEvent,
} from "../lib/browser-wire-client";
import type { BrowserHighlight, BrowserScope, BrowserTab } from "../types";
export interface BrowserSurfaceProps {
  scope: BrowserScope;
  tab: BrowserTab;
  readOnly: boolean;
  interactive: boolean;
  visible?: boolean;
  resolvedTheme?: "light" | "dark";
  highlight?: BrowserHighlight;
  onNavigation?: () => void;
  agentName: string;
  onPopup: (url: string) => void;
}
function sizePage(
  canvas: HTMLCanvasElement,
  wrapper: HTMLDivElement | null,
  { frame }: ReturnType<typeof browserCanvasSize>
) {
  if (wrapper) {
    wrapper.style.left = frame.left + "px";
    wrapper.style.top = frame.top + "px";
    wrapper.style.width = frame.width + "px";
    wrapper.style.height = frame.height + "px";
  }
  canvas.style.width = frame.width + "px";
  canvas.style.height = frame.height + "px";
}

/** Fits the canvas to the pane and keeps its pixels. */
function fitCanvas(
  canvas: HTMLCanvasElement,
  wrapper: HTMLDivElement | null,
  page: BrowserFrameViewport,
  { cssWidth: width, cssHeight: height, dpr }: BrowserDisplay
) {
  sizePage(canvas, wrapper, browserCanvasSize({ width, height }, page, dpr, canvas));
}

export async function renderFrame(
  canvas: HTMLCanvasElement,
  jpeg: ArrayBuffer,
  signal: AbortSignal,
  viewport: BrowserFrameViewport,
  display?: BrowserDisplay,
  tabZoom = 1,
  wrapper: HTMLDivElement | null = null
) {
  const bitmap = await createImageBitmap(new Blob([jpeg], { type: "image/jpeg" }));
  try {
    if (signal.aborted || !canvas.isConnected) return;
    const context = canvas.getContext("2d", { alpha: false });
    if (!context) throw new Error(m.browser_canvas_unavailable({}, { locale: getLocale() }));
    const box = display ? { width: display.cssWidth, height: display.cssHeight } : viewport;
    // Older daemons omit zoom. Keep the chosen value with this raster until the next paint.
    const page = viewport.zoom ? viewport : { ...viewport, zoom: tabZoom };
    const size = browserCanvasSize(box, page, display?.dpr ?? 1, bitmap);
    const { width, height, exact } = size;
    if (!width || !height)
      throw new Error(m.browser_the_browser_viewport_has_no_size({}, { locale: getLocale() }));
    // Commit CSS bounds and backing pixels in the same paint, after decode.
    if (canvas.width !== width) canvas.width = width;
    if (canvas.height !== height) canvas.height = height;
    sizePage(canvas, wrapper, size);
    if (!exact) {
      context.imageSmoothingEnabled = true;
      context.imageSmoothingQuality = "high";
      context.drawImage(bitmap, 0, 0, width, height);
    } else {
      // Keep text at 1:1. Clip extra pixels and extend the last row and column into any gap.
      const w = bitmap.width,
        h = bitmap.height;
      context.imageSmoothingEnabled = false;
      context.drawImage(bitmap, 0, 0, w, h);
      if (w < width) context.drawImage(bitmap, w - 1, 0, 1, h, w, 0, width - w, h);
      if (h < height) context.drawImage(bitmap, 0, h - 1, w, 1, 0, h, w, height - h);
      if (w < width && h < height)
        context.drawImage(bitmap, w - 1, h - 1, 1, 1, w, h, width - w, height - h);
    }
    return page;
  } finally {
    bitmap.close();
  }
}

export function acceptsStreamInput(
  tab: Pick<BrowserTab, "control" | "viewer">,
  interactive: boolean,
  readOnly: boolean
) {
  const { control, viewer } = tab;
  if (!interactive || readOnly || viewer?.can_drive === false) return false;
  if (control.draining || control.annotating || control.devtools) return false;
  return (
    control.owner === "unclaimed" ||
    (control.owner.startsWith("human:") && viewer?.driving !== false)
  );
}

/**
 * Whether a control event can end the annotation of a tab. The stream can deliver an event from
 * before the start after a tab read shows the annotation, and nothing orders events of one epoch.
 */
function mayEndAnnotation(
  { control }: BrowserTab,
  { owner, epoch, annotating }: Extract<BrowserWireEvent, { type: "control" }>
) {
  return control.annotating && !annotating && control.epoch === epoch && control.owner === owner;
}

/** The tab after a control event. A viewer that drives keeps its keys and its held button. */
function controlledTab(
  tab: BrowserTab,
  event: Extract<BrowserWireEvent, { type: "control" }>
): BrowserTab {
  const { owner, draining, devtools, epoch, login_req_id, driving } = event;
  if (epoch < tab.control.epoch) return tab;
  // Only a newer read of the tab ends the annotation within its epoch.
  const annotating = event.annotating || mayEndAnnotation(tab, event);
  const control = { owner, epoch, draining, devtools, annotating, login_req_id };
  // Without the field, only the next snapshot of the tab tells whether this viewer drives.
  if (driving === undefined || !tab.viewer) return { ...tab, control };
  const available = !draining && !devtools && !annotating;
  const canDrive = driving || owner === "unclaimed" ? available : tab.viewer.can_drive;
  return { ...tab, control, viewer: { ...tab.viewer, driving, can_drive: canDrive } };
}

function changesControl(old?: BrowserTab, next?: BrowserTab) {
  return (
    next?.control.epoch !== old?.control.epoch ||
    next?.control.annotating !== old?.control.annotating ||
    next?.viewer?.driving !== old?.viewer?.driving
  );
}

export function useHeadlessBrowserSurface({
  scope,
  tab,
  readOnly,
  interactive,
  visible = true,
  resolvedTheme,
  onPopup,
  onNavigation,
  highlight,
}: BrowserSurfaceProps) {
  const locale = useLocale();

  const canvas = useRef<HTMLCanvasElement>(null);
  const wrapper = useRef<HTMLDivElement>(null);
  const keyboard = useRef<HTMLTextAreaElement>(null);
  const [surface, setSurface] = useState<HTMLDivElement | null>(null);
  const [intersecting, setIntersecting] = useState(true);
  const [painted, setPainted] = useState<{ viewport: BrowserFrameViewport; signal: AbortSignal }>();
  const [pageCursor, setPageCursor] = useState("default");
  const pane = useRef<BrowserDisplay>(undefined);
  /** The page on the canvas. It can be newer than the last commit. */
  const drawnPage = useRef<BrowserFrameViewport>(undefined);
  const display = useDisplayScale(surface, next => {
    pane.current = next;
    if (canvas.current && drawnPage.current)
      fitCanvas(canvas.current, wrapper.current, drawnPage.current, next);
  });
  useEffect(() => {
    if (!surface || typeof IntersectionObserver === "undefined") return;
    const observer = new IntersectionObserver(([entry]) =>
      setIntersecting(Boolean(entry?.isIntersecting))
    );
    observer.observe(surface);
    return () => observer.disconnect();
  }, [surface]);
  const client = useQueryClient();
  const tabId = tab.tab_id;
  const queryKey = browserKeys.tab(scope, tabId);
  const marks = usePageMarks(tab, highlight);
  const [menu, setMenu] = useState<Extract<BrowserWireEvent, { type: "select_menu" }>>();
  const refresh = () => void client.invalidateQueries({ queryKey });
  const redacted = tab.vault_tainted;
  const paused = redacted || !visible || !intersecting;
  const { onPageEvent, pdf, closePdf } = useBrowserPageEvents({
    tabId,
    url: tab.url,
    readOnly,
    redacted,
    onPopup,
  });
  const [pageFirst] = useState(() => new BrowserPageFirstKeys());
  useEffect(() => () => pageFirst.clear(), [pageFirst, tabId]);
  const { match } = useContext(BrowserShellContext);
  const matchKey = useEffectEvent((event: KeyboardEvent) => match(event));
  function onEvent(event: BrowserWireEvent) {
    switch (event.type) {
      case "control": {
        const { owner } = event;
        if (typeof owner === "string") {
          const old = client.getQueryData<BrowserTab>(queryKey);
          const next = old && controlledTab(old, event);
          client.setQueryData(queryKey, next);
          // A snapshot in progress can be older than this change, so it starts again. An annotation
          // that starts after another one can leave the cache equal, but not the snapshot.
          const outdated =
            event.driving !== undefined &&
            (event.annotating || changesControl(old, next)) &&
            client.isFetching({ queryKey, exact: true });
          if (outdated || (old && mayEndAnnotation(old, event))) refresh();
        }
        if (event.features) pageFirst.setFeatures(event.features);
        if (owner?.startsWith("agent:")) pageFirst.clear();
        else marks.hidePointer();
        break;
      }
      case "viewport":
        if (event.viewport?.width && event.viewport.height)
          client.setQueryData<BrowserTab>(
            queryKey,
            old =>
              old && {
                ...old,
                viewport: event.viewport,
                scale: event.scale ?? old.scale,
                zoom: event.zoom ?? old.zoom,
              }
          );
        break;
      case "cursor":
        setPageCursor(browserCursor(event.css));
        break;
      case "pointer":
      case "find_result":
        marks.onEvent(event);
        break;
      case "key_report":
        pageFirst.report(event.shortcut_id, event.used);
        break;
      case "navigation":
        marks.clear();
        onNavigation?.();
        pageFirst.clear();
        setMenu(undefined);
        refresh();
        break;
      case "page_info":
      case "file_chooser":
      case "dialog":
      case "login_request":
      case "host_setup":
        refresh();
        break;
      case "select_menu":
        if (interactive) setMenu(event);
        break;
      case "annotation_ended":
      case "popup":
      case "download":
      case "clipboard":
      case "context_menu":
        onPageEvent(event);
        break;
      case "error":
        toast.error(browserEventError(event, locale));
        // This client can show a zoom that the daemon refused.
        refresh();
        break;
    }
  }
  // The page can open another document while the stream is away. No event reports it later.
  const resume = () => {
    marks.clear();
    onNavigation?.();
    refresh();
  };
  const stream = useBrowserTabStream({
    scope,
    tabId,
    life: tab.life,
    enabled: paused || !!display,
    readOnly,
    onEvent,
    onTabMissing: refresh,
    onReconnect: resume,
    display: display && { ...display, theme: resolvedTheme },
    paused,
    visible,
    loading: tab.loading,
    dialogOpen: Boolean(tab.pending_dialog),
    onFrame: async (jpeg, signal, next) => {
      const el = canvas.current;
      if (!el || redacted || signal.aborted) return;
      const result = await renderFrame(
        el,
        jpeg,
        signal,
        next ?? tab.viewport,
        pane.current ?? display,
        tab.zoom || 1,
        wrapper.current
      );
      if (result) drawnPage.current = result;
      if (result && !signal.aborted) {
        setPainted(old =>
          old?.signal === signal && old.viewport === result ? old : { viewport: result, signal }
        );
      }
    },
  });
  const viewport = painted?.viewport ?? tab.viewport;
  const paintSignal = painted?.signal;
  // The picture can end when no tab data changes, so its end starts the render.
  const pictureEnded = useSyncExternalStore(
    onEnd => {
      paintSignal?.addEventListener("abort", onEnd, { once: true });
      return () => paintSignal?.removeEventListener("abort", onEnd);
    },
    () => paintSignal?.aborted ?? true
  );
  const operates = !paused && acceptsStreamInput(tab, interactive, readOnly);
  // An open dialog stops the pictures, so its answer does not wait for one.
  const canAnswer = operates && stream.state !== "elsewhere";
  const canType =
    operates && stream.state === "live" && (!pictureEnded || paintSignal?.reason === PAGE_RESIZED);
  const canInput = canType && !pictureEnded;
  const { send } = stream;
  const { width, height, mode } = viewport;
  // Install the listeners before the browser paints the first interactive frame.
  useLayoutEffect(() => {
    const el = canvas.current;
    if (!el || !canType || !keyboard.current || !paintSignal || paintSignal.aborted) return;
    const dispose = installBrowserInput(el, { width, height, mode }, send, keyboard.current, {
      match: event => matchKey(event),
      pageFirst,
    });
    const pictureEnds = () => dispose({ resized: paintSignal.reason === PAGE_RESIZED });
    paintSignal.addEventListener("abort", pictureEnds, { once: true });
    return () => {
      paintSignal.removeEventListener("abort", pictureEnds);
      dispose();
    };
  }, [canType, width, height, mode, send, paintSignal, pageFirst]);
  return {
    mark: pictureEnded ? undefined : marks.highlight,
    stream,
    setSurface,
    keyboard,
    pageCursor,
    canvas,
    wrapper,
    cursor: stream.attached ? marks.pointer : undefined,
    menu,
    setMenu,
    pdf,
    closePdf,
    redacted,
    canInput,
    canAnswer,
    refresh,
    send,
    viewport,
  };
}
