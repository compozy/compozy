import { useEffect, useEffectEvent, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "@compozy/ui";
import { browserApi } from "../adapters/browser-api";
import type { BrowserDesktopBridge } from "../lib/browser-desktop";
import type { BrowserTab } from "../types";
import type { BrowserAnnotationEditor } from "./use-browser-annotations";
import type { BrowserWindowOptions } from "./use-browser-window";

interface WindowActions {
  props: BrowserWindowOptions;
  tab: BrowserTab;
  bridge: BrowserDesktopBridge | undefined;
  editor: BrowserAnnotationEditor;
  locked: boolean;
  refresh: () => void;
  invalidateBrowser: () => void;
}

function showError(error: Error) {
  if (error.name !== "AbortError") toast.error(error.message);
}

export function useWindowActions({
  props,
  tab,
  bridge,
  editor,
  locked,
  refresh,
  invalidateBrowser,
}: WindowActions) {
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
