import { useEffect, useEffectEvent, useState } from "react";
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from "@tanstack/react-query";
import { toast } from "@compozy/ui";
import { browserApi } from "../adapters/browser-api";
import { BrowserApiError } from "../adapters/browser-http";
import type { BrowserDesktopBridge } from "../lib/browser-desktop";
import { browserKeys } from "../lib/query-keys";
import { browserQueries } from "../lib/query-options";
import type { BrowserScope, BrowserTab } from "../types";
import type { BrowserAnnotationEditor } from "./use-browser-annotations";
import { useBrowserTabs } from "./use-browser-tabs";
import type { BrowserWindowOptions } from "./use-browser-window";

interface WindowActions {
  props: BrowserWindowOptions;
  tab: BrowserTab;
  bridge: BrowserDesktopBridge | undefined;
  editor: BrowserAnnotationEditor;
  locked: boolean;
  refresh: () => void;
}

function showError(error: Error) {
  if (error.name !== "AbortError") toast.error(error.message);
}

type ClearPreview = Awaited<ReturnType<typeof browserApi.previewProfileClear>>;
type ClearResult = Awaited<ReturnType<typeof browserApi.clearProfile>>;

function blockerMessage(blocker: string) {
  switch (blocker) {
    case "transition":
      return "Wait for the tab to finish moving.";
    case "login":
      return "Finish or cancel the pending sign-in.";
    case "monitor":
      return "Stop the active browser monitor.";
    case "purge_unavailable":
      return "Browser data removal is unavailable.";
    default:
      return "Blocker code " + blocker + ".";
  }
}

export function useProfileActionScope(
  scope: BrowserScope & { tabId?: string },
  id: string,
  clear: boolean
) {
  const pages = useBrowserTabs(scope, !clear);
  const preview = useQuery(browserQueries.clearPreview(scope, clear ? id : ""));
  // Settings can clear an unused profile. A tab must count itself in its preview.
  return clear
    ? clearPreviewScope(id, preview, scope.tabId ? 1 : 0)
    : switchProfileScope(id, pages);
}

function clearPreviewScope(id: string, preview: UseQueryResult<ClearPreview>, minimum: number) {
  if (preview.isPending || preview.isFetching) return { count: undefined };
  const result = preview.data;
  const count = result?.affected_tabs;
  if (
    preview.isError ||
    result?.id !== id ||
    count == null ||
    count < minimum ||
    !Number.isSafeInteger(count)
  )
    return {
      count: undefined,
      error:
        "Could not verify the affected tabs. Update CompozyOS on this computer before you clear browser data.",
    };
  return { count, error: result.blockers?.map(blockerMessage).join(" ") || undefined };
}

function switchProfileScope(id: string, pages: ReturnType<typeof useBrowserTabs>) {
  if (pages.isPending || pages.isFetching) return { count: undefined };
  const count = pages.tabs.filter(page => page.browser_profile === id).length;
  if (pages.isError || pages.hasNextPage || !count)
    return {
      count: undefined,
      error: "Could not verify the profile and its tabs. Close this dialog and try again.",
    };
  return { count };
}

function clearSummary(result: ClearResult) {
  const tabs = (count: number) => count + (count === 1 ? " tab" : " tabs");
  return [
    result.affected_tabs != null && tabs(result.affected_tabs) + " affected.",
    result.closed_tabs != null && tabs(result.closed_tabs) + " closed.",
    ...(result.blockers ?? []).map(blockerMessage),
  ]
    .filter(Boolean)
    .join(" ");
}

async function clearBrowserData(scope: BrowserScope, profile: string) {
  let result: ClearResult;
  try {
    result = await browserApi.clearProfile(scope, profile);
  } catch (error) {
    if (!(error instanceof BrowserApiError) || !error.clearResult) throw error;
    result = error.clearResult;
  }
  const description = clearSummary(result);
  if (result.partial || !result.cleared) {
    const title = result.partial
      ? "Browser data was only partially cleared."
      : "Browser data was not cleared.";
    // A partial clear can close the tab that owns the confirmation dialog.
    if (result.partial) toast.error(title, { description, duration: Infinity });
    throw new Error([title, description].filter(Boolean).join(" "));
  }
  toast.success("Browser data cleared", { description });
}

export function useWindowActions({ props, tab, bridge, editor, locked, refresh }: WindowActions) {
  const client = useQueryClient();
  const { workspaceId, computerId, profile } = props;
  const scope = { workspaceId, computerId, profile };
  const id = tab.tab_id;
  const desktop = tab.runtime === "desktop";
  const incognito = tab.browser_profile === "incognito";
  const [device, setDevice] = useState(false);
  const [drawer, setDrawer] = useState(false);
  const [find, setFind] = useState(false);
  const [confirm, setConfirm] = useState<"switch" | "clear">();
  const profileAction = useMutation({
    mutationFn: async (action: "switch" | "clear") => {
      if (action === "clear") {
        await clearBrowserData(scope, tab.browser_profile);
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
    onSettled: () => {
      const prefix = browserKeys.all(scope);
      void client.invalidateQueries({
        queryKey: prefix,
        predicate: query => {
          const kind = query.queryKey[prefix.length];
          return kind === "tab" || kind === "tabs" || kind === "profiles" || kind === "login";
        },
      });
    },
  });
  const screenshot = useMutation({
    mutationFn: () => browserApi.screenshot(scope, id),
    onSuccess: result => {
      toast.success("Screenshot saved", {
        description: result.screenshot_path,
        action: { label: "Journal", onClick: () => props.onOpenJournal(id, "save_screenshot") },
      });
      void client.invalidateQueries({ queryKey: browserKeys.journal(scope, {}) });
      void client.invalidateQueries({ queryKey: browserKeys.facets(scope) });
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
  return {
    more,
    find,
    setFind,
    device,
    setDevice,
    drawer,
    setDrawer,
    confirm,
    setConfirm,
    profileAction,
  };
}
