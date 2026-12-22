import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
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
import { browserAddress, browserLocation } from "../lib/browser-address";
import type { BrowserShortcutLabels } from "../lib/browser-shortcut-labels";
import { browserDesktopBridge } from "../lib/browser-desktop";
import { browserKeys } from "../lib/query-keys";
import { useWindowActions } from "./use-browser-window-actions";
import { useBrowserPageInbox } from "./use-browser-page-events";
import { useBrowserProfiles } from "./use-browser-profiles";
import { useBrowserAnnotations } from "./use-browser-annotations";
import { nextBrowserZoom } from "../lib/browser-zoom";

const showError = (error: Error) => {
  if (error.name !== "AbortError") toast.error(error.message);
};
export type BrowserWindowOptions = Omit<BrowserWindowAppProps, "onOpenJournal"> & {
  /** The page on screen in this client. An agent can show one without a change of the route. */
  activeTabId?: string;
  onSelectTab?: (tabId: string) => void;
  onNewTab?: () => void;
  /** Closes pages for good, and shows the next one when the active page is among them. */
  onCloseTabs?: (tabs: readonly BrowserTab[]) => void;
  onReopenLast?: () => void;
  /** Shows a page in a second window beside this one. */
  onOpenInSplit?: (tab: BrowserTab) => void;
  /** The keys of the tab commands, from the shell's effective keymap. */
  shortcuts?: BrowserShortcutLabels;
  journalKind?: string;
  tabSessions?: BrowserWindowAppProps["sessions"];
  onOpenJournal: (tabId?: string, kind?: string) => void;
  focused?: boolean;
  visible?: boolean;
  resolvedTheme?: "light" | "dark";
  /** Closes the page on screen, and the window with its last page. */
  onClose?: () => void;
  stale?: boolean;
  onCreateSession?: () => void;
  onAnnotationPanelChange?: (tabId: string | undefined) => void;
};
export type BrowserWindowState = ReturnType<typeof useBrowserWindow>;
export function useBrowserWindow(props: BrowserWindowOptions, tab: BrowserTab) {
  const { computerId, workspaceId, profile, readOnly = false } = props;
  const scope = { computerId, workspaceId, profile };
  const client = useQueryClient();
  const id = tab.tab_id;
  const { incognito, profileName } = useProfileLabel(scope, tab, readOnly);
  const { zoom, appearance, remote, desktop, bridge } = browserDisplay(props, tab);
  // Finish a pending resize before the daemon freezes the viewport for annotation.
  const viewportScope = { id: hashKey(browserKeys.tab(scope, id)) };
  const editor = useBrowserAnnotations(props, tab, viewportScope, desktop ? bridge : undefined);
  const { onAnnotationPanelChange, visible } = props;
  useEffect(() => {
    if (!editor.session || visible === false || !onAnnotationPanelChange) return;
    onAnnotationPanelChange(id);
    return () => onAnnotationPanelChange(undefined);
  }, [editor.session, id, visible, onAnnotationPanelChange]);
  const refresh = () => void client.invalidateQueries({ queryKey: browserKeys.tab(scope, id) });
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
    takeControl,
  } = useBrowserControl(
    props,
    tab,
    Boolean(editor.session) ||
      editor.busy ||
      Boolean(props.stale) ||
      Boolean(tab.state && tab.state !== "ready"),
    refresh
  );
  const { address, nav, navigate, reload, stop, back, forward, navigationError, retryNavigation } =
    useBrowserNavigation(scope, tab, props.searchUrl);
  const resize = useMutation({
    scope: viewportScope,
    mutationFn: (viewport: BrowserViewport) => browserApi.resize(scope, id, viewport),
    onSuccess: refresh,
    onError: showError,
  });
  const display = useMutation({
    mutationFn: (change: { zoom: number } | { color_scheme: string }) =>
      browserApi.act(scope, id, { action: "set_appearance", ...change }),
    onSettled: refresh,
    onError: showError,
  });
  const { more, ...panels } = useWindowActions({
    props,
    tab,
    bridge,
    editor,
    locked,
    refresh,
  });
  const notices = useBrowserPageInbox(props, tab, !locked);
  return {
    navigationError,
    retryNavigation,
    editor,
    interactive,
    onFirstPress,
    takeControl,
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
    ...panels,
    ...notices,
    pageEvents: {
      ...notices.pageEvents,
      annotationEnded: editor.annotationEnded,
      focused: props.focused,
    },
    refresh,
    resize,
    chrome: {
      url: address,
      favicon: tab.favicon_url,
      desktop,
      canUseDesktop: Boolean(bridge),
      remote,
      profile: profileName,
      incognito,
      onClose: props.onClose,
      onRelease: driving
        ? () => {
            if (!control.isPending) control.mutate("release");
          }
        : undefined,
      protectedPage: tab.vault_tainted,
      viewer: readOnly,
      locked,
      loading: nav.isPending || Boolean(tab.loading),
      active: true,
      drawer: panels.drawer,
      device: panels.device,
      annotating: Boolean(editor.session),
      devtools: tab.control.devtools,
      zoom,
      setZoom: (value: number) => display.mutate({ zoom: value / 100 }),
      appearance,
      setAppearance: (mode: string) => display.mutate({ color_scheme: mode.toLowerCase() }),
      back,
      forward,
      reload,
      stop,
      navigate,
      more,
    },
  };
}

function useBrowserViewer(tab: BrowserTab, readOnly: boolean, refresh: () => void) {
  const [actor, setActor] = useState("");
  const owner = tab.control.owner;
  const human = owner.startsWith("human:");
  // A stream control event updates the owner, but only a tab snapshot identifies this viewer.
  const staleViewer =
    tab.viewer && (human ? !tab.viewer.driving && tab.viewer.can_drive : tab.viewer.driving);
  const refreshViewer = useEffectEvent(refresh);
  useEffect(() => {
    if (staleViewer) refreshViewer();
  }, [staleViewer, tab.control.epoch]);
  const driving =
    !readOnly && human && (tab.viewer?.driving ?? (owner === "human:operator" || owner === actor));
  return { staleViewer, driving, setActor };
}

function useBrowserHandoff(
  owner: string,
  sessions: BrowserWindowAppProps["sessions"],
  driving: boolean
) {
  const locale = useLocale();

  const [handoff, setHandoff] = useState({ owner, title: "", paused: "" });
  const title = sessions?.find(s => "agent:" + s.id === (handoff.paused || owner))?.title;
  if (handoff.owner !== owner) {
    // The scoped title can arrive after the operator takes control.
    const paused =
      owner.startsWith("human:") && handoff.owner.startsWith("agent:") ? handoff.owner : "";
    setHandoff({ owner, title: paused ? handoff.title : "", paused });
  } else if (title && handoff.title !== title) {
    setHandoff({ ...handoff, title });
  }
  const agentName = title || (handoff.paused && handoff.title) || m.browser_agent({}, { locale });
  return { agentName, pausedAgent: driving && handoff.paused ? agentName : undefined };
}

function useBrowserControl(
  props: BrowserWindowOptions,
  tab: BrowserTab,
  annotating: boolean,
  refresh: () => void
) {
  const locale = useLocale();

  const { readOnly = false, sessions, workspaceId, computerId, profile } = props;
  const scope = { workspaceId, computerId, profile };
  const client = useQueryClient();
  const id = tab.tab_id;
  const owner = tab.control.owner;
  const { staleViewer, driving, setActor } = useBrowserViewer(tab, readOnly, refresh);
  const { agentName, pausedAgent } = useBrowserHandoff(
    owner,
    props.tabSessions ?? sessions,
    driving
  );
  const free = owner === "unclaimed";
  const agent = owner.startsWith("agent:");
  const takeover = useRef<Promise<boolean> | null>(null);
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
    onError: error => {
      if (error.name !== "AbortError")
        toast.error(m.browser_could_not_change_control_of_this_tab_try({}, { locale }));
    },
  });
  function takeControl() {
    if (blocked || (!free && !agent)) return Promise.resolve(driving);
    if (takeover.current) return takeover.current;
    if (control.isPending) return Promise.resolve(false);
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
    interactive: !locked,
    onFirstPress: () => (free ? takeControl() : Promise.resolve(driving)),
    takeControl,
    control,
    controlPending,
    staleViewer,
    driving,
    agentName,
    locked,
    pausedAgent,
  };
}

function useBrowserNavigation(scope: BrowserScope, tab: BrowserTab, searchUrl: string | undefined) {
  const locale = useLocale();

  const client = useQueryClient();
  const id = tab.tab_id;
  const queryKey = browserKeys.tab(scope, id);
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
    onSettled: () => void client.invalidateQueries({ queryKey }),
  });
  const stop = useMutation({
    mutationFn: async (request: AbortController | null) => {
      // A pending navigation can start before the first loading snapshot arrives.
      const current = tab.loading
        ? tab
        : await browserApi.get(scope, id, AbortSignal.timeout(3000));
      if (request !== abort.current || request?.signal.aborted || !current.loading) return;
      const generation = current.navigation_id;
      if (!generation)
        throw new Error(m.browser_this_browser_cannot_stop_the_current_navigation({}, { locale }));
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
    onSettled: () => void client.invalidateQueries({ queryKey }),
    onError: showError,
  });
  const navigate = (input: string) => {
    const url = browserAddress(input, searchUrl);
    if (!url) {
      toast.error(m.browser_enter_an_http_or_https_address({}, { locale }));
      return;
    }
    nav.mutate({ url });
  };
  const historyAction = (direction: "back" | "forward", allowed?: boolean) =>
    allowed === true || (!tab.state && allowed === undefined)
      ? () => nav.mutate({ direction })
      : undefined;
  // A failed link can leave the previous page active. Only the local operator gets the full URL.
  const retryUrl = tab.load_error?.retry_url && browserLocation(tab.load_error.retry_url).href;
  return {
    address: retryUrl || tab.load_error?.url || tab.url,
    back: historyAction("back", tab.can_go_back),
    forward: historyAction("forward", tab.can_go_forward),
    navigationError:
      nav.isPending || tab.loading
        ? undefined
        : tab.load_error?.code ||
          (nav.error?.name === "AbortError"
            ? undefined
            : nav.error?.message || (nav.data?.url === tab.url ? nav.data.load_error : undefined)),
    retryNavigation: () => {
      if (!tab.load_error) return nav.mutate(nav.variables ?? { reload: true });
      nav.mutate(retryUrl ? { url: retryUrl } : { reload: true });
    },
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
  const locale = useLocale();

  const incognito = tab.browser_profile === "incognito";
  const profiles = useBrowserProfiles(
    scope,
    !incognito && tab.browser_profile !== "default" && !readOnly
  );
  const profileName = incognito
    ? m.browser_incognito({}, { locale })
    : tab.browser_profile === "default"
      ? undefined
      : profiles.profiles.find(item => item.id === tab.browser_profile)?.name;
  return { incognito, profileName };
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
