import type { RefObject } from "react";
import { Pill, Progress, useTopbarSlot } from "@compozy/ui";
import { BrowserPageContext, useBrowserPageFocus } from "../hooks/use-browser-page-events";
import { BrowserDownloads } from "./browser-downloads";
import { BrowserPagePrompts, ProfileActionDialog } from "./browser-page-prompts";
import { BrowserControlBanner } from "./browser-control-strip";
import { BrowserWindowNotice } from "./browser-infobar";
import { BrowserViewportState } from "./browser-viewport-state";
import {
  useBrowserWindow,
  useBrowserShortcuts,
  type BrowserWindowOptions,
  type BrowserWindowState,
} from "../hooks/use-browser-window";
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
  const { page, takeControl } = useBrowserPageFocus(
    view.onFirstPress,
    view.desktop && view.chrome.canUseDesktop ? tab.tab_id : undefined
  );
  useTopbarSlot({
    tabLabel: tab.title || "Browser",
    status: tab.vault_tainted ? (
      <Pill>Vault protected</Pill>
    ) : view.remote ? (
      <Pill form="plain">Streamed</Pill>
    ) : undefined,
    toolbar: (
      <BrowserChromeBar
        {...view.chrome}
        addressRef={addressRef}
        downloads={view.downloads.items.length ? <BrowserDownloads {...view.downloads} /> : null}
      />
    ),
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
      <BrowserControlBanner view={view} app={app} tab={tab} onTake={() => void takeControl()} />
      <BrowserWindowNotice
        key={tab.runtime + ":" + tab.runtime_reason}
        tab={tab}
        view={view}
        stale={app.stale}
      />
      <BrowserTabDrawer
        scope={app}
        tab={tab}
        readOnly={app.readOnly}
        open={view.drawer}
        onClose={() => view.setDrawer(false)}
        onOpenJournal={() =>
          app.onOpenJournal(tab.browser_profile === "incognito" ? undefined : tab.tab_id)
        }
      >
        <BrowserPageContext value={view.pageEvents}>
          <BrowserTabContent app={app} tab={tab} view={view} page={page} />
        </BrowserPageContext>
      </BrowserTabDrawer>
      {view.confirm && <ProfileActionDialog app={app} tab={tab} view={view} />}
    </>
  );
}

function BrowserTabContent({
  app,
  tab,
  view,
  page,
}: ControlProps & {
  page: RefObject<HTMLDivElement | null>;
}) {
  const { editor } = view;
  const native = view.desktop && view.chrome.canUseDesktop;
  const surface = {
    interactive:
      (view.interactive ||
        (native &&
          editor.tool === "select" &&
          Boolean(editor.session) &&
          view.driving &&
          !app.stale)) &&
      app.visible !== false &&
      !view.navigationError,
    visible: app.visible !== false,
    resolvedTheme: app.resolvedTheme,
    onFirstPress: view.onFirstPress,
  };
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
          <div
            ref={page}
            className="relative size-full"
            inert={Boolean(app.stale || !surface.visible || view.navigationError)}
          >
            <ElectronBrowserHost
              scope={app}
              tab={tab}
              readOnly={Boolean(app.readOnly)}
              {...surface}
              agentName={view.agentName}
              onPopup={view.openPopup}
              onReveal={app.onReveal}
              onDevTools={view.refresh}
              annotationSessionId={
                editor.tool === "select" ? editor.session?.annotation_session_id : undefined
              }
              onPick={point => editor.select({ point })}
            />
          </div>
          {native && surface.interactive && !editor.session && !tab.vault_tainted && (
            <BrowserPagePrompts scope={app} tab={tab} onRefresh={view.refresh} />
          )}
          {editor.session && (!native || editor.tool !== "select") && (
            <BrowserAnnotationOverlay
              editor={editor}
              viewport={tab.viewport}
              zoom={view.desktop ? 1 : tab.zoom}
            />
          )}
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
            loadCode={tab.load_error?.code}
            onRetry={view.retryNavigation}
            pending={view.locked}
          />
        </div>
      )}
      {editor.session && <BrowserAnnotationPanel editor={editor} />}
    </div>
  );
}
