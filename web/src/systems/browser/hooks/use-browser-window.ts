import { useEffect, useEffectEvent, useRef, useState } from "react";
import { hashKey, useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "@compozy/ui";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { browserApi } from "../adapters/browser-api";
import type {
  BrowserNavigateRequest,
  BrowserScope,
  BrowserTab,
  BrowserViewport,
  BrowserWindowAppProps,
} from "../types";
import { browserAddress } from "../lib/browser-address";
import { browserDesktopBridge } from "../lib/browser-desktop";
import { browserKeys } from "../lib/query-keys";
import { useBrowserTabs } from "./use-browser-tabs";
import { useBrowserProfiles } from "./use-browser-profiles";
import { useBrowserAnnotations } from "./use-browser-annotations";

const showError = (error: Error) => {
  if (error.name !== "AbortError") toast.error(error.message);
};
export type BrowserWindowOptions = BrowserWindowAppProps & {
  focused?: boolean;
  visible?: boolean;
  onClose?: () => void;
  stale?: boolean;
};
export type BrowserWindowState = ReturnType<typeof useBrowserWindow>;
export function useBrowserWindow(props: BrowserWindowOptions, tab: BrowserTab) {
  const { computerId, workspaceId, profile, readOnly = false } = props;
  const scope = { computerId, workspaceId, profile };
  const client = useQueryClient();
  const id = tab.tab_id;
  const { incognito, profileName } = useProfileLabel(scope, tab, readOnly);
  const [device, setDevice] = useState(false);
  const [drawer, setDrawer] = useState(false);
  const [find, setFind] = useState(false);
  const [confirm, setConfirm] = useState<"switch" | "clear">();
  const { zoom, appearance, remote, desktop, bridge } = browserDisplay(props, tab);
  // Finish a pending resize before the daemon freezes the viewport for annotation.
  const viewportScope = { id: hashKey(browserKeys.tab(scope, id)) };
  const editor = useBrowserAnnotations(props, tab, viewportScope, desktop ? bridge : undefined);
  const refresh = () => void client.invalidateQueries({ queryKey: browserKeys.tab(scope, id) });
  const invalidateBrowser = () =>
    void client.invalidateQueries({ queryKey: browserKeys.all(scope) });
  const { control, controlPending, driving, agentName, locked, pausedAgent } = useBrowserControl(
    props,
    tab,
    Boolean(editor.session) || editor.busy || Boolean(props.stale),
    refresh
  );
  const { nav, navigate, reload } = useBrowserNavigation(
    scope,
    id,
    props.searchUrl,
    invalidateBrowser
  );
  const resize = useMutation({
    scope: viewportScope,
    mutationFn: (viewport: BrowserViewport) => browserApi.resize(scope, id, viewport),
    onSuccess: refresh,
    onError: showError,
  });
  const display = useMutation({
    mutationFn: (change: { zoom: number } | { color_scheme: string }) =>
      browserApi.act(scope, id, { action: "set_appearance", ...change }),
    onSettled: invalidateBrowser,
    onError: showError,
  });
  const profileAction = useMutation({
    mutationFn: async (action: "switch" | "clear") => {
      if (action === "clear") await browserApi.clearProfile(scope, tab.browser_profile);
      else {
        const result = await browserApi.runtime(scope, id, {
          scope: "profile",
          runtime: desktop ? "headless" : "desktop",
        });
        for (const warning of result.warnings ?? []) toast.info(warning);
      }
    },
    onSuccess: () => {
      setConfirm(undefined);
      invalidateBrowser();
    },
    onError: showError,
  });
  const screenshot = useMutation({
    mutationFn: () => browserApi.screenshot(scope, id),
    onSuccess: result => {
      toast.success("Screenshot saved", {
        description: result.screenshot_path,
        action: { label: "Journal", onClick: props.onOpenJournal },
      });
      invalidateBrowser();
    },
    onError: showError,
  });
  const more = (action: string) => {
    if (action === "settings") props.onOpenSettings();
    if (action === "journal") setDrawer(prev => !prev);
    if (action === "annotate" && editor.session) {
      editor.cancel();
      return;
    }
    if (action === "devtools" && bridge && desktop && !editor.session)
      void bridge.toggleDevTools(id).then(refresh).catch(showError);
    if (locked) return;
    if (action === "annotate") {
      setFind(false);
      setDevice(false);
      editor.start();
    }
    if (action === "find" && !tab.vault_tainted) setFind(prev => !prev);
    if (action === "switch" || action === "clear") setConfirm(action);
    if (action === "device") setDevice(prev => !prev);
    if (action === "screenshot" && !screenshot.isPending) screenshot.mutate();
  };
  const toggleAnnotation = useEffectEvent(() => more("annotate"));
  useEffect(() => {
    function onAnnotate(event: Event) {
      if (event instanceof CustomEvent && event.detail?.tabId === id) toggleAnnotation();
    }
    window.addEventListener("compozy:browser-annotate", onAnnotate);
    return () => window.removeEventListener("compozy:browser-annotate", onAnnotate);
  }, [id]);
  const notices = useBrowserPopup(props, tab);
  return {
    navigationError:
      nav.error?.name === "AbortError" ? undefined : nav.error?.message || nav.data?.load_error,
    retryNavigation: () => {
      if (nav.variables) nav.mutate(nav.variables);
    },
    editor,
    control,
    controlPending,
    agentName,
    pausedAgent,
    driving,
    locked,
    desktop,
    remote,
    zoom,
    find,
    setFind,
    device,
    setDevice,
    drawer,
    setDrawer,
    confirm,
    setConfirm,
    profileAction,
    ...notices,
    refresh,
    resize,
    chrome: {
      url: tab.url,
      desktop,
      canUseDesktop: Boolean(bridge),
      remote,
      profile: profileName,
      incognito,
      onClose: props.onClose,
      protectedPage: tab.vault_tainted,
      viewer: readOnly,
      locked,
      loading: nav.isPending,
      active: true,
      drawer,
      device,
      annotating: Boolean(editor.session),
      devtools: tab.control.devtools,
      zoom,
      setZoom: (value: number) => display.mutate({ zoom: value / 100 }),
      appearance,
      setAppearance: (mode: string) => display.mutate({ color_scheme: mode.toLowerCase() }),
      back: () => nav.mutate({ direction: "back" }),
      forward: () => nav.mutate({ direction: "forward" }),
      reload,
      navigate,
      more,
    },
  };
}

function useBrowserControl(
  props: BrowserWindowAppProps,
  tab: BrowserTab,
  annotating: boolean,
  refresh: () => void
) {
  const { readOnly = false, sessions, workspaceId, computerId, profile } = props;
  const scope = { workspaceId, computerId, profile };
  const client = useQueryClient();
  const id = tab.tab_id;
  const [actor, setActor] = useState("");
  const [pausedAgent, setPausedAgent] = useState<string>();
  const owner = tab.control.owner;
  const driving = !readOnly && (owner === "human:operator" || Boolean(actor && owner === actor));
  const agentName = sessions?.find(s => "agent:" + s.id === owner)?.title || "Agent";
  const controlPending = tab.control.draining || annotating || tab.control.annotating;
  const locked =
    readOnly || controlPending || (!driving && owner !== "unclaimed") || tab.control.devtools;
  const control = useMutation({
    mutationFn: (action: "take" | "release") => browserApi.control(scope, id, { action }),
    onSuccess: result => {
      setPausedAgent(owner.startsWith("agent:") ? agentName : undefined);
      setActor(result.control.owner.startsWith("human:") ? result.control.owner : "");
      client.setQueryData<BrowserTab>(
        browserKeys.tab(scope, id),
        current => current && { ...current, control: result.control }
      );
      refresh();
    },
    onError: showError,
  });
  return {
    control,
    controlPending,
    driving,
    agentName,
    locked,
    pausedAgent: driving ? pausedAgent : undefined,
  };
}

function useBrowserNavigation(
  scope: BrowserScope,
  id: string,
  searchUrl: string | undefined,
  invalidateBrowser: () => void
) {
  const abort = useRef<AbortController | null>(null);
  useEffect(() => () => abort.current?.abort(), []);
  const nav = useMutation({
    mutationFn: (options: Partial<BrowserNavigateRequest>) => {
      abort.current?.abort();
      abort.current = new AbortController();
      return browserApi.navigate(
        scope,
        id,
        { url: "", direction: "", readiness: "", timeout_ms: 30000, reload: false, ...options },
        abort.current.signal
      );
    },
    onSettled: invalidateBrowser,
  });
  const navigate = (input: string) => {
    const url = browserAddress(input, searchUrl);
    if (!url) {
      toast.error("Enter an HTTP or HTTPS address.");
      return;
    }
    nav.mutate({ url });
  };
  return {
    nav,
    navigate,
    reload: () => {
      if (nav.isPending) abort.current?.abort();
      else nav.mutate({ reload: true });
    },
  };
}

function useProfileLabel(scope: BrowserScope, tab: BrowserTab, readOnly: boolean) {
  const incognito = tab.browser_profile === "incognito";
  const profiles = useBrowserProfiles(
    scope,
    !incognito && tab.browser_profile !== "default" && !readOnly
  );
  const profileName = incognito
    ? "Incognito"
    : tab.browser_profile === "default"
      ? undefined
      : profiles.profiles.find(item => item.id === tab.browser_profile)?.name;
  return { incognito, profileName };
}
function useBrowserPopup(props: BrowserWindowOptions, tab: BrowserTab) {
  const { readOnly } = props;
  const scope = props;
  const incognito = tab.browser_profile === "incognito";
  const [popup, setPopup] = useState<{ url: string; page: string }>();
  const { open } = useBrowserTabs(scope, false);
  const openPopup = (url: string) => {
    if (readOnly || !/^https?:\/\//i.test(url) || !browserAddress(url) || tab.vault_tainted) return;
    setPopup({ url, page: tab.url });
  };
  const allowPopup = () => {
    if (!popup || popup.page !== tab.url || readOnly || open.isPending) return;
    open.mutate(
      {
        url: popup.url,
        browser_profile: tab.browser_profile,
        ephemeral: incognito,
        reuse_existing: false,
        reveal: true,
        runtime: tab.runtime,
        viewport: tab.viewport,
      },
      {
        onSuccess: result => {
          setPopup(current => (current === popup ? undefined : current));
          if ("tab_id" in result) props.onOpenTab(result.tab_id);
          else props.onOpenStart?.();
        },
      }
    );
  };
  return {
    openPopup,
    popup: popup?.page === tab.url && !tab.vault_tainted && !readOnly ? popup : undefined,
    popupError: open.error?.message,
    popupPending: open.isPending,
    allowPopup,
    blockPopup: () => {
      setPopup(undefined);
      open.reset();
    },
  };
}
const zoomSteps = [25, 33, 50, 67, 75, 80, 90, 100, 110, 125, 150, 175, 200, 250, 300, 400, 500];
export function nextBrowserZoom(zoom: number, direction: number) {
  if (direction === 0) return 100;
  return direction > 0
    ? zoomSteps.find(step => step > zoom)
    : zoomSteps.filter(step => step < zoom).at(-1);
}

export function useBrowserShortcuts(
  app: BrowserWindowOptions,
  tab: BrowserTab,
  view: BrowserWindowState
) {
  const addressRef = useRef<HTMLInputElement>(null);
  const panel = view.find
    ? "find"
    : view.editor.session
      ? "annotate"
      : view.device
        ? "device"
        : view.drawer
          ? "journal"
          : undefined;
  useEffect(() => {
    if (!panel || app.focused === false) return;
    const pane = addressRef.current?.closest("[data-window-id]");
    const opener =
      pane?.querySelector<HTMLElement>('[data-browser-action="' + panel + '"]') ??
      pane?.querySelector<HTMLElement>('[data-browser-action="more"]');
    return () => {
      if (
        opener?.isConnected &&
        (document.activeElement === document.body || pane?.contains(document.activeElement))
      )
        opener.focus({ preventScroll: true });
    };
  }, [panel, app.focused]);
  const shortcut = useEffectEvent((event: KeyboardEvent) => {
    if (
      event.defaultPrevented ||
      event.isComposing ||
      event.altKey ||
      app.focused === false ||
      app.visible === false
    )
      return;
    if (
      event.target instanceof Element &&
      event.target.closest('[role="dialog"],[role="menu"],[role="listbox"]')
    )
      return;
    const key = event.key.toLowerCase();
    const chrome = view.chrome;
    if (key === "escape") {
      if (event.target === addressRef.current) return;
      if (view.find) view.setFind(false);
      else if (view.editor.session && !view.editor.busy) view.editor.cancel();
      else if (view.device) view.setDevice(false);
      else if (view.drawer) view.setDrawer(false);
      else return;
    } else {
      if (!(event.metaKey || event.ctrlKey) || (event.shiftKey && key !== "+")) return;
      if (!["l", "r", "f", "[", "]", "=", "+", "-", "0", "w"].includes(key)) return;
      if (key === "l") {
        addressRef.current?.focus();
        addressRef.current?.select();
      } else if (key === "w") app.onClose?.();
      else if (!view.locked) {
        if (key === "r" && !chrome.loading) chrome.reload();
        if (key === "f" && !tab.vault_tainted) view.setFind(true);
        if (key === "[") chrome.back?.();
        if (key === "]") chrome.forward?.();
        if (["=", "+", "-", "0"].includes(key)) {
          const value = nextBrowserZoom(view.zoom, key === "0" ? 0 : key === "-" ? -1 : 1);
          if (value !== undefined) chrome.setZoom(value);
        }
      }
    }
    event.preventDefault();
    event.stopPropagation();
  });
  useEffect(() => {
    function listener(event: KeyboardEvent) {
      shortcut(event);
    }
    window.addEventListener("keydown", listener, true);
    return () => window.removeEventListener("keydown", listener, true);
  }, []);
  return addressRef;
}

function browserDisplay(props: BrowserWindowOptions, tab: BrowserTab) {
  const { computerId, readOnly } = props;
  const zoom = tab.zoom == null ? (props.defaultZoom ?? 100) : Math.round(tab.zoom * 100);
  const scheme = tab.color_scheme;
  const appearance = scheme
    ? scheme.charAt(0).toUpperCase() + scheme.slice(1)
    : (props.defaultAppearance ?? "System");
  const remote = isRemoteComputerId(computerId);
  const desktop = tab.runtime === "desktop";
  const bridge = !remote && !readOnly ? browserDesktopBridge() : undefined;
  return { zoom, appearance, remote, desktop, bridge };
}
