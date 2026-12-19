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
import { BrowserControlStrip } from "./browser-control-strip";
import { BrowserInfobar } from "./browser-infobar";
import { BrowserViewportState } from "./browser-viewport-state";
import {
  useBrowserWindow,
  useBrowserShortcuts,
  type BrowserWindowOptions,
  type BrowserWindowState,
} from "../hooks/use-browser-window";
import { useBrowserLoginRequests } from "../hooks/use-browser-login-requests";
import type { BrowserTab } from "../types";

import { BrowserChromeBar } from "./browser-chrome-bar";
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
  const addressRef = useBrowserShortcuts(app, tab, view);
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
      {app.stale ? (
        <BrowserInfobar text="Could not refresh this tab." label="Retry" action={view.refresh} />
      ) : view.popup ? (
        <BrowserInfobar
          text={
            view.popupError ??
            "This page wants to open a new tab at " + new URL(view.popup.url).host
          }
          label="Allow"
          action={view.allowPopup}
          pending={view.popupPending}
          dismissLabel="Block"
          dismiss={view.blockPopup}
        />
      ) : null}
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
      {view.navigationError && (
        <div role="alert" className="absolute inset-0 z-20 bg-sunken">
          <BrowserViewportState
            state="failed"
            description={view.navigationError}
            onRetry={view.retryNavigation}
            pending={view.locked}
          />
        </div>
      )}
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

  if (app.readOnly) return <BrowserControlStrip state="viewer" agent={view.agentName} />;
  if (request?.status === "pending") {
    const resolve = (outcome: "completed" | "canceled") =>
      login.resolve.mutate(
        { tabId: tab.tab_id, requestId: request.request_id, outcome },
        { onError: error => toast.error(error.message) }
      );
    return (
      <BrowserControlStrip
        state="login"
        agent={app.sessions?.find(s => s.id === request.session_id)?.title ?? view.agentName}
        host={URL.canParse(request.url) ? new URL(request.url).host : undefined}
        detail={request.reason}
        pending={login.resolve.isPending || app.stale}
        onAction={() => resolve("completed")}
        onCancel={() => resolve("canceled")}
      />
    );
  }
  return <DriverBanner view={view} tab={tab} />;
}
function DriverBanner({ tab, view }: Pick<ControlProps, "tab" | "view">) {
  const pending = view.controlPending || view.control.isPending;
  if (tab.control.draining || view.profileAction.isPending)
    return <BrowserControlStrip state="transfer" agent={view.agentName} />;
  if (tab.control.devtools)
    return (
      <BrowserControlStrip
        state="devtools"
        agent={view.agentName}
        onAction={view.chrome.canUseDesktop ? () => view.chrome.more("devtools") : undefined}
      />
    );
  if (tab.control.owner.startsWith("agent:"))
    return (
      <BrowserControlStrip
        state="agent"
        agent={view.agentName}
        detail={view.chrome.loading ? "Loading the page" : undefined}
        pending={pending}
        onAction={() => view.control.mutate("take")}
      />
    );
  if (view.pausedAgent)
    return (
      <BrowserControlStrip
        state="paused"
        agent={view.pausedAgent}
        pending={pending}
        onAction={() => view.control.mutate("release")}
      />
    );
  if (!view.driving && tab.control.owner !== "unclaimed")
    return (
      <BrowserControlStrip
        state="viewer"
        agent={view.agentName}
        detail="Another person is driving."
      />
    );
  return null;
}
