import {
  Button,
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  Progress,
  toast,
  useTopbarSlot,
} from "@compozy/ui";
import { Lock } from "@compozy/ui/icons";
import {
  useBrowserWindow,
  type BrowserWindowOptions,
  type BrowserWindowState,
} from "../hooks/use-browser-window";
import { useBrowserLoginRequests } from "../hooks/use-browser-login-requests";
import type { BrowserTab } from "../types";
import { useEffect, useEffectEvent, useRef } from "react";
import { BrowserChromeBar, nextBrowserZoom } from "./browser-chrome-bar";
import { BrowserFindBar } from "./browser-find-bar";
import { BrowserDeviceToolbar } from "./browser-device-toolbar";
import { BrowserTabDrawer } from "./browser-tab-drawer";
import { BrowserAnnotationPanel } from "./browser-annotation-panel";
import { BrowserAnnotationOverlay } from "./browser-annotation-overlay";
import { ElectronBrowserHost } from "./electron-browser-host";

type WindowProps = { app: BrowserWindowOptions; tab: BrowserTab };
type ControlProps = WindowProps & { view: BrowserWindowState };
export function BrowserTabWindow({ app, tab }: WindowProps) {
  const view = useBrowserWindow(app, tab);
  const addressRef = useRef<HTMLInputElement>(null);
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
  useTopbarSlot({
    tabLabel: tab.title || "Browser",
    toolbar: <BrowserChromeBar {...view.chrome} addressRef={addressRef} />,
  });
  return (
    <>
      {view.chrome.loading && (
        <Progress
          aria-label="Loading page"
          value={null}
          className="relative z-10 -mb-0.5 shrink-0 [&_[data-slot=progress-track]]:h-0.5 [&_[data-slot=progress-indicator]]:w-full motion-safe:animate-pulse"
        />
      )}
      <ControlBanner view={view} app={app} tab={tab} />
      {view.navigationError && (
        <div
          role="alert"
          className="flex items-center gap-3 border-b border-line px-4 py-2 text-small-body"
        >
          <span className="min-w-0 flex-1 break-words">{view.navigationError}</span>
          <Button
            size="sm"
            variant="secondary"
            disabled={view.locked}
            onClick={view.retryNavigation}
          >
            Retry
          </Button>
        </div>
      )}
      <BrowserTabDrawer
        scope={app}
        tab={tab}
        readOnly={app.readOnly}
        open={view.drawer}
        onClose={() => view.setDrawer(false)}
        onOpenJournal={app.onOpenJournal}
      >
        <BrowserTabContent app={app} tab={tab} view={view} />
      </BrowserTabDrawer>
      <ProfileActionDialog view={view} />
    </>
  );
}

function BrowserTabContent({ app, tab, view }: ControlProps) {
  const { editor } = view;
  return (
    <div className="@container/annotation relative flex size-full min-h-0 min-w-0 overflow-hidden">
      <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
        <BrowserDeviceToolbar
          open={view.device}
          zoom={view.zoom}
          readOnly={view.locked || view.resize.isPending}
          viewport={tab.viewport}
          onResize={view.resize.mutate}
          autoFill={view.driving}
          onClose={() => view.setDevice(false)}
        >
          <ElectronBrowserHost
            scope={app}
            tab={tab}
            readOnly={Boolean(app.readOnly)}
            interactive={view.driving && !view.locked}
            agentName={view.agentName}
            onPopup={view.openPopup}
            onReveal={app.onReveal}
            onDevTools={view.refresh}
            annotationSessionId={
              editor.tool === "select" ? editor.session?.annotation_session_id : undefined
            }
            onPick={point => editor.select({ point })}
          />
          {editor.session && <BrowserAnnotationOverlay editor={editor} viewport={tab.viewport} />}
        </BrowserDeviceToolbar>
        {view.find && !view.locked && !tab.vault_tainted && (
          <BrowserFindBar scope={app} tabId={tab.tab_id} onClose={() => view.setFind(false)} />
        )}
      </div>
      {editor.session && <BrowserAnnotationPanel editor={editor} />}
    </div>
  );
}

function ProfileActionDialog({ view }: { view: BrowserWindowState }) {
  return (
    <Dialog
      open={Boolean(view.confirm)}
      onOpenChange={open => {
        if (!open) view.setConfirm(undefined);
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>
            {view.confirm === "clear"
              ? "Clear cookies and cache?"
              : "Switch runtime for this profile?"}
          </DialogTitle>
        </DialogHeader>
        <p className="text-small-body">
          {view.confirm === "clear"
            ? "This signs you out of sites in this profile."
            : "All tabs in this profile will reload. Unsaved page changes may be lost."}
        </p>
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={() => view.setConfirm(undefined)}>
            Cancel
          </Button>
          <Button
            disabled={view.profileAction.isPending || view.locked}
            onClick={() => {
              if (view.confirm) view.profileAction.mutate(view.confirm);
            }}
          >
            {view.confirm === "clear" ? "Clear data" : "Switch runtime"}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}

function ControlBanner({ app, tab, view }: ControlProps) {
  const login = useBrowserLoginRequests(
    app,
    tab.control.login_req_id && !app.readOnly ? [tab] : []
  );
  const request = login.requests[0];
  const agent = tab.control.owner.startsWith("agent:");
  if (!request && !agent && !app.readOnly && !tab.control.devtools && !tab.control.draining)
    return null;
  return (
    <div className="flex shrink-0 flex-wrap items-center gap-2 border-b border-line bg-sunken px-4 py-2 text-small-body">
      {request?.status === "pending" ? (
        <>
          <Lock className="size-4 text-attn" />
          <span className="max-w-sm truncate" title={request.reason}>
            {request.reason || "Sign in to continue"}
          </span>
        </>
      ) : null}
      <span role="status">
        {app.readOnly
          ? "View only"
          : tab.control.devtools
            ? "DevTools is open. Agents are paused."
            : controlLabel(tab, view)}
      </span>
      {!app.readOnly && (
        <div className="ml-auto flex items-center gap-2">
          {request?.status === "pending" && (
            <SignInActions
              tabId={tab.tab_id}
              requestId={request.request_id}
              mutation={login.resolve}
            />
          )}
          <Button
            size="sm"
            variant="secondary"
            disabled={view.controlPending || view.control.isPending}
            onClick={() => view.control.mutate(view.driving ? "release" : "take")}
          >
            {view.driving ? "Release control" : "Take control"}
          </Button>
        </div>
      )}
    </div>
  );
}

function controlLabel(tab: BrowserTab, view: BrowserWindowState) {
  if (tab.control.draining) return "Transferring control…";
  if (view.driving) return "You are driving";
  if (tab.control.owner.startsWith("agent:")) return view.agentName + " is driving";
  return tab.control.owner === "unclaimed" ? "No one is driving" : "Another operator is driving";
}

function SignInActions({
  tabId,
  requestId,
  mutation,
}: {
  tabId: string;
  requestId: string;
  mutation: ReturnType<typeof useBrowserLoginRequests>["resolve"];
}) {
  const resolve = (outcome: "completed" | "canceled") => {
    mutation.mutate(
      { tabId, requestId, outcome },
      { onError: error => toast.error(error.message) }
    );
  };
  return (
    <>
      <Button size="sm" disabled={mutation.isPending} onClick={() => resolve("completed")}>
        Done signing in
      </Button>
      <Button
        size="sm"
        variant="ghost"
        disabled={mutation.isPending}
        onClick={() => resolve("canceled")}
      >
        Cancel
      </Button>
    </>
  );
}
