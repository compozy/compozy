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
import { useBrowserPageInbox } from "./use-browser-page-events";
import { useBrowserProfiles } from "./use-browser-profiles";
import { useBrowserAnnotations } from "./use-browser-annotations";

const showError = (error: Error) => {
  if (error.name !== "AbortError") toast.error(error.message);
};
export type BrowserWindowOptions = Omit<BrowserWindowAppProps, "onOpenJournal"> & {
  journalKind?: string;
  onOpenJournal: (tabId?: string, kind?: string) => void;
  focused?: boolean;
  visible?: boolean;
  resolvedTheme?: "light" | "dark";
  onClose?: () => void;
  stale?: boolean;
  onCreateSession?: () => void;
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
  const {
    control,
    controlPending,
    staleViewer,
    driving,
    agentName,
    locked,
    pausedAgent,
    interactive,
    onFirstPress,
  } = useBrowserControl(
    props,
    tab,
    Boolean(editor.session) ||
      editor.busy ||
      Boolean(props.stale) ||
      Boolean(tab.state && tab.state !== "ready"),
    refresh
  );
  const { nav, navigate, reload, stop } = useBrowserNavigation(
    scope,
    tab,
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
      if (action === "clear") {
        const result = await browserApi.clearProfile(scope, tab.browser_profile);
        if (!result.cleared) throw new Error("The browser did not clear all profile data.");
      } else {
        const result = await browserApi.runtime(scope, id, {
          scope: "profile",
          runtime: desktop ? "headless" : "desktop",
        });
        for (const warning of result.warnings ?? []) toast.info(warning);
      }
    },
    onSuccess: () => {
      setConfirm(undefined);
    },
    onSettled: invalidateBrowser,
  });
  const screenshot = useMutation({
    mutationFn: () => browserApi.screenshot(scope, id),
    onSuccess: result => {
      toast.success("Screenshot saved", {
        description: result.screenshot_path,
        action: { label: "Journal", onClick: () => props.onOpenJournal(id, "save_screenshot") },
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
    if (
      action === "devtools" &&
      bridge &&
      desktop &&
      !editor.session &&
      !props.stale &&
      (!locked || tab.control.devtools)
    )
      void bridge.toggleDevTools(id).then(refresh).catch(showError);
    if (locked) return;
    if (action === "annotate") {
      setFind(false);
      setDevice(false);
      editor.start();
    }
    if (action === "find" && !tab.vault_tainted) setFind(prev => !prev);
    if (!incognito && (action === "switch" || action === "clear")) {
      profileAction.reset();
      setConfirm(action);
    }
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
  const notices = useBrowserPageInbox(props, tab, !locked);
  return {
    navigationError:
      nav.isPending || tab.loading
        ? undefined
        : tab.load_error?.code ||
          (nav.error?.name === "AbortError"
            ? undefined
            : nav.error?.message || (nav.data?.url === tab.url ? nav.data.load_error : undefined)),
    retryNavigation: () => {
      if (tab.load_error?.url) navigate(tab.load_error.url);
      else nav.mutate(nav.variables ?? { reload: true });
    },
    editor,
    interactive,
    onFirstPress,
    control,
    controlPending,
    staleViewer,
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
      favicon: tab.favicon_url,
      desktop,
      canUseDesktop: Boolean(bridge),
      remote,
      profile: profileName,
      incognito,
      onClose: props.onClose,
      protectedPage: tab.vault_tainted,
      viewer: readOnly,
      locked,
      loading: nav.isPending || Boolean(tab.loading),
      active: true,
      drawer,
      device,
      annotating: Boolean(editor.session),
      devtools: tab.control.devtools,
      zoom,
      setZoom: (value: number) => display.mutate({ zoom: value / 100 }),
      appearance,
      setAppearance: (mode: string) => display.mutate({ color_scheme: mode.toLowerCase() }),
      back:
        tab.can_go_back === true || (!tab.state && tab.can_go_back === undefined)
          ? () => nav.mutate({ direction: "back" })
          : undefined,
      forward:
        tab.can_go_forward === true || (!tab.state && tab.can_go_forward === undefined)
          ? () => nav.mutate({ direction: "forward" })
          : undefined,
      reload,
      stop,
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
  const owner = tab.control.owner;
  const human = owner.startsWith("human:");
  const [handoff, setHandoff] = useState({ owner, paused: "" });
  if (handoff.owner !== owner) {
    setHandoff({ owner, paused: human && handoff.owner.startsWith("agent:") ? handoff.owner : "" });
  }
  // A stream control event updates the owner, but only a tab snapshot identifies this viewer.
  const staleViewer =
    tab.viewer && (human ? !tab.viewer.driving && tab.viewer.can_drive : tab.viewer.driving);
  const refreshViewer = useEffectEvent(refresh);
  useEffect(() => {
    if (staleViewer) refreshViewer();
  }, [staleViewer, tab.control.epoch]);
  const driving =
    !readOnly &&
    human &&
    (tab.viewer?.driving ?? (owner === "human:operator" || Boolean(actor && owner === actor)));
  const free = owner === "unclaimed";
  const agent = owner.startsWith("agent:");
  const takeover = useRef<Promise<boolean> | null>(null);
  const agentName =
    sessions?.find(s => "agent:" + s.id === (handoff.paused || owner))?.title || "Agent";
  const controlPending = tab.control.draining || annotating || tab.control.annotating;
  const blocked =
    readOnly || controlPending || tab.control.devtools || tab.viewer?.can_drive === false;
  const locked = blocked || (!driving && !free);
  const control = useMutation({
    mutationFn: (action: "take" | "release") => browserApi.control(scope, id, { action }),
    onSuccess: (result, action) => {
      setActor(result.control.owner.startsWith("human:") ? result.control.owner : "");
      client.setQueryData<BrowserTab>(browserKeys.tab(scope, id), current =>
        current && result.control.epoch >= current.control.epoch
          ? {
              ...current,
              control: result.control,
              viewer: current.viewer && {
                ...current.viewer,
                driving: action === "take" && result.control.owner.startsWith("human:"),
              },
            }
          : current
      );
      refresh();
    },
    onError: showError,
  });
  const interactive = !blocked && (driving || free || agent);
  function onFirstPress() {
    if (takeover.current) return takeover.current;
    if (driving || !interactive || control.isPending) return Promise.resolve(driving);
    takeover.current = control
      .mutateAsync("take")
      .then(
        result => result.control.owner.startsWith("human:"),
        () => false
      )
      .finally(() => {
        takeover.current = null;
      });
    return takeover.current;
  }
  return {
    interactive,
    onFirstPress,
    control,
    controlPending,
    staleViewer,
    driving,
    agentName,
    locked,
    pausedAgent: driving && handoff.paused ? agentName : undefined,
  };
}

function useBrowserNavigation(
  scope: BrowserScope,
  tab: BrowserTab,
  searchUrl: string | undefined,
  invalidateBrowser: () => void
) {
  const id = tab.tab_id;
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
  const stop = useMutation({
    mutationFn: async (request: AbortController | null) => {
      // A pending navigation can start before the first loading snapshot arrives.
      const current = tab.loading
        ? tab
        : await browserApi.get(scope, id, AbortSignal.timeout(3000));
      if (request !== abort.current || request?.signal.aborted || !current.loading) return;
      const generation = current.navigation_id;
      if (!generation) throw new Error("This browser cannot stop the current navigation.");
      const command: BrowserNavigateRequest = {
        direction: "stop",
        navigation_id: generation,
        url: "",
        readiness: "",
        timeout_ms: 3000,
        reload: false,
      };
      await browserApi.navigate(scope, id, command, AbortSignal.timeout(5000));
      if (request === abort.current) {
        request?.abort();
        abort.current = null;
        nav.reset();
      }
    },
    onSettled: invalidateBrowser,
    onError: showError,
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
    reload: () => nav.mutate({ reload: true }),
    stop:
      !stop.isPending && (tab.navigation_id || nav.isPending)
        ? () => stop.mutate(abort.current)
        : undefined,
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
