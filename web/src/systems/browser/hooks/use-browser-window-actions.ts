import { getLocale, type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useEffect, useEffectEvent, useState } from "react";
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from "@tanstack/react-query";
import { toast } from "@compozy/ui";
import { browserApi } from "../adapters/browser-api";
import { BrowserApiError } from "../adapters/browser-http";
import type { BrowserDesktopBridge } from "../lib/browser-desktop";
import { browserKeys } from "../lib/query-keys";
import { browserQueries } from "../lib/query-options";
import type { BrowserProfileScope, BrowserScope, BrowserTab } from "../types";
import type { BrowserAnnotationEditor } from "./use-browser-annotations";
import { useBrowserTabs } from "./use-browser-tabs";
import type { BrowserWindowOptions } from "./use-browser-window";

interface WindowActions {
  props: BrowserWindowOptions;
  tab: BrowserTab;
  bridge: BrowserDesktopBridge | undefined;
  editor: BrowserAnnotationEditor;
  locked: boolean;
  /** Find works while an agent has control. */
  passive: boolean;
  refresh: () => void;
}

function showError(error: Error) {
  if (error.name !== "AbortError") toast.error(error.message);
}

type ClearPreview = Awaited<ReturnType<typeof browserApi.previewProfileClear>>;
type ClearResult = Awaited<ReturnType<typeof browserApi.clearProfile>>;

function blockerMessage(blocker: string, locale: Locale = getLocale()) {
  switch (blocker) {
    case "transition":
      return m.browser_wait_for_the_tab_to_finish_moving({}, { locale });
    case "login":
      return m.browser_finish_or_cancel_the_pending_sign_in({}, { locale });
    case "monitor":
      return m.browser_stop_the_active_browser_monitor({}, { locale });
    case "purge_unavailable":
      return m.browser_browser_data_removal_is_unavailable({}, { locale });
    default:
      return m.browser_blocker_code_code({ code: blocker }, { locale });
  }
}

export function useProfileActionScope(
  scope: BrowserProfileScope & { tabId?: string },
  id: string,
  clear: boolean
) {
  const locale = useLocale();

  const pages = useBrowserTabs({ ...scope, workspaceId: "global" }, !clear);
  const preview = useQuery(browserQueries.clearPreview(scope, clear ? id : ""));
  // Settings can clear an unused profile. A tab must count itself in its preview.
  return clear
    ? clearPreviewScope(id, preview, scope.tabId ? 1 : 0, locale)
    : switchProfileScope(id, pages, locale);
}

function clearPreviewScope(
  id: string,
  preview: UseQueryResult<ClearPreview>,
  minimum: number,
  locale: Locale = getLocale()
) {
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
      error: m.browser_could_not_verify_the_affected_tabs_update_compozyos({}, { locale }),
    };
  return {
    count,
    error: result.blockers?.map(blocker => blockerMessage(blocker, locale)).join(" ") || undefined,
  };
}

function switchProfileScope(
  id: string,
  pages: ReturnType<typeof useBrowserTabs>,
  locale: Locale = getLocale()
) {
  if (pages.isPending || pages.isFetching) return { count: undefined };
  const count = pages.tabs.filter(page => page.browser_profile === id).length;
  if (pages.isError || pages.hasNextPage || !count)
    return {
      count: undefined,
      error: m.browser_could_not_verify_the_profile_and_its_tabs({}, { locale }),
    };
  return { count };
}

function clearSummary(result: ClearResult, locale: Locale = getLocale()) {
  return [
    result.affected_tabs != null &&
      (result.affected_tabs === 1
        ? m.browser_count_tab_affected({ count: result.affected_tabs }, { locale })
        : m.browser_count_tabs_affected({ count: result.affected_tabs }, { locale })),
    result.closed_tabs != null &&
      (result.closed_tabs === 1
        ? m.browser_count_tab_closed({ count: result.closed_tabs }, { locale })
        : m.browser_count_tabs_closed({ count: result.closed_tabs }, { locale })),
    ...(result.blockers ?? []).map(blocker => blockerMessage(blocker, locale)),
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
  const description = clearSummary(result, getLocale());
  if (result.partial || !result.cleared) {
    const title = result.partial
      ? m.browser_browser_data_was_only_partially_cleared({}, { locale: getLocale() })
      : m.browser_browser_data_was_not_cleared({}, { locale: getLocale() });
    // A partial clear can close the tab that owns the confirmation dialog.
    if (result.partial) toast.error(title, { description, duration: Infinity });
    throw new Error([title, description].filter(Boolean).join(" "));
  }
  toast.success(m.browser_browser_data_cleared({}, { locale: getLocale() }), { description });
}

export function useWindowActions({
  props,
  tab,
  bridge,
  editor,
  locked,
  passive,
  refresh,
}: WindowActions) {
  const locale = useLocale();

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
      void client.invalidateQueries({ queryKey: browserKeys.profile(scope) });
    },
  });
  const screenshot = useMutation({
    mutationFn: () => browserApi.screenshot(scope, id),
    onSuccess: result => {
      toast.success(m.browser_screenshot_saved({}, { locale }), {
        description: result.screenshot_path,
        action: {
          label: m.browser_journal({}, { locale }),
          onClick: () => props.onOpenJournal(id, "save_screenshot"),
        },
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
    // An image of the page needs no control.
    if (action === "screenshot" && !props.readOnly && !screenshot.isPending) screenshot.mutate();
    if (action === "find" && !tab.vault_tainted && (!locked || passive)) setFind(prev => !prev);
    if (locked) return;
    if (action === "annotate") {
      setFind(false);
      setDevice(false);
      editor.start();
    }
    if (!incognito && (action === "switch" || action === "clear")) {
      profileAction.reset();
      setConfirm(action);
    }
    if (action === "device") setDevice(prev => !prev);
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
