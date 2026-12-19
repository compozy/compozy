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
  const [device, setDevice] = useState(false);
  const [drawer, setDrawer] = useState(false);
  const [find, setFind] = useState(false);
  const [confirm, setConfirm] = useState<"switch" | "clear">();
  const zoom = tab.zoom == null ? (props.defaultZoom ?? 100) : Math.round(tab.zoom * 100);
  const scheme = tab.color_scheme;
  const appearance = scheme
    ? scheme.charAt(0).toUpperCase() + scheme.slice(1)
    : (props.defaultAppearance ?? "System");
  const remote = isRemoteComputerId(computerId);
  const desktop = tab.runtime === "desktop";
  const bridge = !remote && !readOnly ? browserDesktopBridge() : undefined;
  // Finish a pending resize before the daemon freezes the viewport for annotation.
  const viewportScope = { id: hashKey(browserKeys.tab(scope, id)) };
  const editor = useBrowserAnnotations(props, tab, viewportScope, desktop ? bridge : undefined);
  const refresh = () => void client.invalidateQueries({ queryKey: browserKeys.tab(scope, id) });
  const invalidateBrowser = () =>
    void client.invalidateQueries({ queryKey: browserKeys.all(scope) });
  const { control, controlPending, driving, agentName, locked } = useBrowserControl(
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
  const openPopup = (url: string) => {
    if (readOnly || !/^https?:\/\//i.test(url) || !browserAddress(url)) return;
    toast.info("Page requested a new tab", {
      description: url,
      action: {
        label: "Open",
        onClick: () => {
          void browserApi
            .open(scope, {
              url,
              browser_profile: tab.browser_profile,
              ephemeral: tab.browser_profile === "incognito",
              reuse_existing: false,
              reveal: true,
              runtime: tab.runtime,
              viewport: tab.viewport,
            })
            .then(result => {
              if ("tab_id" in result) props.onOpenTab(result.tab_id);
              else toast.info("Chromium is installing.");
              invalidateBrowser();
            })
            .catch(showError);
        },
      },
    });
  };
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
    openPopup,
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
  const owner = tab.control.owner;
  const driving = !readOnly && (owner === "human:operator" || Boolean(actor && owner === actor));
  const agentName = sessions?.find(s => "agent:" + s.id === owner)?.title || "Agent";
  const controlPending = tab.control.draining || annotating || tab.control.annotating;
  const locked =
    readOnly || controlPending || (!driving && owner !== "unclaimed") || tab.control.devtools;
  const control = useMutation({
    mutationFn: (action: "take" | "release") => browserApi.control(scope, id, { action }),
    onSuccess: result => {
      setActor(result.control.owner.startsWith("human:") ? result.control.owner : "");
      client.setQueryData<BrowserTab>(
        browserKeys.tab(scope, id),
        current => current && { ...current, control: result.control }
      );
      refresh();
    },
    onError: showError,
  });
  return { control, controlPending, driving, agentName, locked };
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
