import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  Pill,
  Spinner,
  toast,
  useTopbarSlot,
} from "@compozy/ui";
import { Lock, ShieldCheck } from "@compozy/ui/icons";
import { useBrowserWindow, type BrowserWindowState } from "../hooks/use-browser-window";
import { useBrowserLoginRequests } from "../hooks/use-browser-login-requests";
import type { BrowserTab, BrowserWindowAppProps } from "../types";
import { BrowserChromeBar } from "./browser-chrome-bar";
import { BrowserFindBar } from "./browser-find-bar";
import { BrowserDeviceToolbar } from "./browser-device-toolbar";
import { BrowserTabDrawer } from "./browser-tab-drawer";
import { BrowserAnnotationPanel } from "./browser-annotation-panel";
import { BrowserAnnotationOverlay } from "./browser-annotation-overlay";
import { ElectronBrowserHost } from "./electron-browser-host";

type WindowProps = { app: BrowserWindowAppProps; tab: BrowserTab };
type ControlProps = WindowProps & { view: BrowserWindowState };
export function BrowserTabWindow({ app, tab }: WindowProps) {
  const locale = useLocale();

  const view = useBrowserWindow(app, tab);
  useTopbarSlot({
    tabLabel: tab.title || m.browser_browser({}, { locale }),
    toolbar: <BrowserChromeBar {...view.chrome} />,
  });
  return (
    <>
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
            {m.browser_retry({}, { locale })}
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

function BrowserTabStatus({ app, tab, view }: ControlProps) {
  const locale = useLocale();

  return (
    <div className="flex items-center gap-2">
      {app.readOnly && <Pill>{m.browser_read_only({}, { locale })}</Pill>}
      {tab.vault_tainted && (
        <Button size="sm" variant="ghost" onClick={app.onOpenVault}>
          <ShieldCheck />
          {m.browser_vault_protected({}, { locale })}
        </Button>
      )}
      {tab.control.devtools && (
        <Pill tone="info">{m.browser_devtools_open_automation_paused({}, { locale })}</Pill>
      )}
      {view.remote && <Pill tone="info">{app.computerId}</Pill>}
      <Pill form="plain">
        {view.desktop ? m.browser_desktop({}, { locale }) : m.browser_headless({}, { locale })}
      </Pill>
      {view.chrome.loading && <Spinner />}
    </div>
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
  const locale = useLocale();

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
              ? m.browser_clear_cookies_and_cache({}, { locale })
              : m.browser_switch_runtime_for_this_profile({}, { locale })}
          </DialogTitle>
        </DialogHeader>
        <p className="text-small-body">
          {view.confirm === "clear"
            ? m.browser_this_signs_you_out_of_sites_in_this({}, { locale })
            : m.browser_all_tabs_in_this_profile_will_reload_unsaved({}, { locale })}
        </p>
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={() => view.setConfirm(undefined)}>
            {m.browser_cancel({}, { locale })}
          </Button>
          <Button
            disabled={view.profileAction.isPending || view.locked}
            onClick={() => {
              if (view.confirm) view.profileAction.mutate(view.confirm);
            }}
          >
            {view.confirm === "clear"
              ? m.browser_clear_data({}, { locale })
              : m.browser_switch_runtime({}, { locale })}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}

function ControlBanner({ app, tab, view }: ControlProps) {
  const locale = useLocale();

  const login = useBrowserLoginRequests(
    app,
    tab.control.login_req_id && !app.readOnly ? [tab] : []
  );
  const request = login.requests[0];
  const agent = tab.control.owner.startsWith("agent:");
  return (
    <div
      aria-live="polite"
      className="flex shrink-0 flex-wrap items-center gap-2 border-b border-line bg-sunken px-4 py-2 text-small-body"
    >
      {request?.status === "pending" ? (
        <>
          <Lock className="size-4 text-attn" />
          <span className="max-w-sm truncate" title={request.reason}>
            {request.reason || m.browser_sign_in_to_continue({}, { locale })}
          </span>
        </>
      ) : null}
      <Pill tone={agent ? "info" : "neutral"} form="plain">
        <Pill.Dot />
        {controlLabel(tab, view, locale)}
      </Pill>
      <BrowserTabStatus app={app} tab={tab} view={view} />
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
            {view.driving
              ? m.browser_release_control({}, { locale })
              : m.browser_take_control({}, { locale })}
          </Button>
        </div>
      )}
    </div>
  );
}

function controlLabel(tab: BrowserTab, view: BrowserWindowState, locale = getLocale()) {
  if (tab.control.draining) return m.browser_transferring_control({}, { locale });
  if (view.driving) return m.browser_you_are_driving({}, { locale });
  if (tab.control.owner.startsWith("agent:"))
    return view.agentName + m.browser_is_driving({}, { locale });
  return tab.control.owner === "unclaimed"
    ? m.browser_no_one_is_driving({}, { locale })
    : m.browser_another_operator_is_driving({}, { locale });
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
  const locale = useLocale();

  const resolve = (outcome: "completed" | "canceled") => {
    mutation.mutate(
      { tabId, requestId, outcome },
      { onError: error => toast.error(error.message) }
    );
  };
  return (
    <>
      <Button size="sm" disabled={mutation.isPending} onClick={() => resolve("completed")}>
        {m.browser_done_signing_in({}, { locale })}
      </Button>
      <Button
        size="sm"
        variant="ghost"
        disabled={mutation.isPending}
        onClick={() => resolve("canceled")}
      >
        {m.browser_cancel({}, { locale })}
      </Button>
    </>
  );
}
