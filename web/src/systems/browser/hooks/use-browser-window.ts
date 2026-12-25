import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useContext, useEffect, useEffectEvent, useRef, useState } from "react";
import { hashKey, useMutation, useQueryClient } from "@tanstack/react-query";
import { isImeKey, toast } from "@compozy/ui";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { browserApi } from "../adapters/browser-api";
import type { BrowserScope, BrowserTab, BrowserViewport, BrowserWindowAppProps } from "../types";
import { fixedBrowserShortcuts, type BrowserShortcutLabels } from "../lib/browser-shortcut-labels";
import { browserDesktopBridge } from "../lib/browser-desktop";
import { showBrowserError } from "../lib/browser-error";
import { AGENTS_BROWSER_PROFILE, browserProfileName } from "../lib/browser-profile-name";
import { BrowserShellContext } from "../lib/browser-shell-keys";
import { browserKeys } from "../lib/query-keys";
import { useWindowActions } from "./use-browser-window-actions";
import { useBrowserPageInbox } from "./use-browser-page-events";
import { useBrowserProfiles } from "./use-browser-profiles";
import { useBrowserAnnotations } from "./use-browser-annotations";
import { useBrowserNavigation } from "./use-browser-navigation";
import { useBrowserOpenPage } from "./use-browser-open-page";
import { useBrowserPageMenu } from "./use-browser-page-menu";
import { useBrowserPassiveActions } from "./use-browser-passive-actions";
import { nextBrowserZoom } from "../lib/browser-zoom";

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
    agentControls,
    blocked,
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
  const { address, loading, navigate, reload, stop, back, forward, ...load } = useBrowserNavigation(
    scope,
    tab
  );
  const resize = useMutation({
    scope: viewportScope,
    mutationFn: (viewport: BrowserViewport) => browserApi.resize(scope, id, viewport),
    onSuccess: refresh,
    onError: showBrowserError,
  });
  const display = useMutation({
    mutationFn: (change: { zoom: number } | { color_scheme: string }) =>
      browserApi.act(scope, id, { action: "set_appearance", ...change }),
    onSettled: refresh,
    onError: showBrowserError,
  });
  const passive = useBrowserPassiveActions(scope, tab, blocked);
  const { more, ...panels } = useWindowActions({
    props,
    tab,
    bridge,
    editor,
    locked,
    passive: passive.active,
    refresh,
  });
  const { open, openPage } = useBrowserOpenPage(props, tab, passive.stream?.opener);
  const notices = useBrowserPageInbox(props, tab, { interactive: !locked, open, openPage });
  const menu = useBrowserPageMenu(props, tab, {
    passive,
    openPage,
    bridge: desktop ? bridge : undefined,
    history: { back, forward, reload },
  });
  return {
    ...load,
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
    agentControls,
    passive,
    menu,
    locked,
    desktop,
    remote,
    zoom,
    ...panels,
    ...notices,
    pageEvents: {
      ...notices.pageEvents,
      connect: passive.connect,
      menu: menu.receive,
      annotationEnded: editor.annotationEnded,
      focused: props.focused,
    },
    refresh,
    resize,
    chrome: {
      url: address,
      favicon: tab.favicon_url,
      desktop,
      // The pages of the agents' profile always stream, for the operator too.
      canUseDesktop: Boolean(bridge) && tab.browser_profile !== AGENTS_BROWSER_PROFILE,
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
      passive: passive.active,
      loading,
      active: true,
      drawer: panels.drawer,
      device: panels.device,
      annotating: Boolean(editor.session),
      devtools: tab.control.devtools,
      zoom,
      // Zoom does not take control. An older daemon changes it only for the owner of the page.
      setZoom: (value: number) => {
        if (!passive.zoom(value / 100)) display.mutate({ zoom: value / 100 });
      },
      appearance,
      setAppearance: (mode: string) => display.mutate({ color_scheme: mode.toLowerCase() }),
      back,
      forward,
      reload,
      stop,
      navigate,
      more,
      shortcuts: { ...fixedBrowserShortcuts, ...props.shortcuts },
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
    },
    onError: error => {
      if (error.name !== "AbortError")
        toast.error(m.browser_could_not_change_control_of_this_tab_try({}, { locale }));
    },
    // A transfer that failed can still have changed the control of the tab.
    onSettled: refresh,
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
    blocked,
    /** An agent has control, and the operator can take it. */
    agentControls: agent && !blocked,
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

function useProfileLabel(scope: BrowserScope, tab: BrowserTab, readOnly: boolean) {
  const locale = useLocale();

  const incognito = tab.browser_profile === "incognito";
  const builtIn = ["default", "incognito", AGENTS_BROWSER_PROFILE].includes(tab.browser_profile);
  const profiles = useBrowserProfiles(scope, !builtIn && !readOnly);
  const profileName = incognito
    ? m.browser_incognito({}, { locale })
    : tab.browser_profile === "default"
      ? undefined
      : browserProfileName(
          tab.browser_profile,
          profiles.profiles.find(item => item.id === tab.browser_profile)?.name,
          locale
        );
  return { incognito, profileName };
}
function hasOwnCopy(target: EventTarget | null) {
  const field = 'input,textarea,[contenteditable]:not([contenteditable="false"])';
  return (
    (target instanceof Element && Boolean(target.closest(field))) ||
    Boolean(window.getSelection()?.toString())
  );
}
export function useBrowserShortcuts(
  app: BrowserWindowOptions,
  tab: BrowserTab,
  view: BrowserWindowState
) {
  const addressRef = useRef<HTMLInputElement>(null);
  const findOrigin = useRef<HTMLElement | null>(null);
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
    const origin = panel === "find" ? findOrigin.current : null;
    const opener =
      pane?.querySelector<HTMLElement>('[data-browser-action="' + panel + '"]') ??
      pane?.querySelector<HTMLElement>('[data-browser-action="more"]');
    return () => {
      findOrigin.current = null;
      const target = origin?.isConnected ? origin : opener;
      if (
        target?.isConnected &&
        (document.activeElement === document.body || pane?.contains(document.activeElement))
      )
        target.focus({ preventScroll: true });
    };
  }, [panel, app.focused]);
  const { match } = useContext(BrowserShellContext);
  const shortcut = useEffectEvent((event: KeyboardEvent) => {
    const bound = match(event);
    // The shell takes its own tab, window and desktop keys. The page gets the others first.
    if (bound && bound.kind !== "back") return;
    if (
      event.defaultPrevented ||
      isImeKey(event) ||
      (event.altKey && !bound) ||
      app.focused === false ||
      app.visible === false
    )
      return;
    if (
      event.target instanceof Element &&
      event.target.closest('[role="dialog"],[role="menu"],[role="listbox"]')
    )
      return;
    const key = bound ? "[" : event.key.toLowerCase();
    const chrome = view.chrome;
    if (key === "escape") {
      if (event.target === addressRef.current) return;
      if (view.find) view.setFind(false);
      else if (view.editor.session && !view.editor.busy) view.editor.cancel();
      else if (view.device) view.setDevice(false);
      else if (view.drawer) view.setDrawer(false);
      else return;
    } else {
      if (!bound && (!(event.metaKey || event.ctrlKey) || (event.shiftKey && key !== "+"))) return;
      if (key === "c") {
        // The operator's own selection and fields keep the copy of their browser.
        if (hasOwnCopy(event.target) || !view.passive.active || !view.passive.copy()) return;
      } else if (key === "w") {
        // A desktop page sends the key alone, which no chord of the keymap can match.
        if (event.code) return;
      } else if (!["l", "r", "f", "[", "]", "=", "+", "-", "0"].includes(key)) return;
      if (key === "l") {
        addressRef.current?.focus();
        addressRef.current?.select();
      } else if (key === "w") app.onClose?.();
      else if (!view.locked || view.passive.active) {
        if (key === "f" && !tab.vault_tainted && !view.find) {
          const active = document.activeElement;
          const pane = addressRef.current?.closest("[data-window-id]");
          findOrigin.current =
            active instanceof HTMLElement && pane?.contains(active) ? active : null;
          view.setFind(true);
        }
        if (!view.locked) {
          if (key === "r" && !chrome.loading) chrome.reload();
          if (key === "[") chrome.back?.();
          if (key === "]") chrome.forward?.();
        }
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
