import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import type { RefObject } from "react";
import { Pill, Progress, useTopbarSlot } from "@compozy/ui";
import { BrowserPageContext, useBrowserPageFocus } from "../hooks/use-browser-page-events";
import { BrowserDownloads } from "./browser-downloads";
import { BrowserPagePrompts, ProfileActionDialog } from "./browser-page-prompts";
import { BrowserControlBanner } from "./browser-control-banner";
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
  const locale = useLocale();

  const view = useBrowserWindow(app, tab);
  const addressRef = useBrowserShortcuts(app, tab, view);
  const { page, takeControl } = useBrowserPageFocus(
    view.takeControl,
    view.desktop && view.chrome.canUseDesktop ? tab.tab_id : undefined
  );
  useTopbarSlot({
    tabLabel: tab.load_error?.url || tab.title || m.browser_browser({}, { locale }),
    status: tab.vault_tainted ? (
      <Pill>{m.browser_vault_protected({}, { locale })}</Pill>
    ) : view.remote ? (
      <Pill form="plain">{m.browser_streamed({}, { locale })}</Pill>
    ) : undefined,
    toolbar: (
      <BrowserChromeBar
        {...view.chrome}
        addressRef={addressRef}
        searchUrl={app.searchUrl}
        downloads={view.downloads.items.length ? <BrowserDownloads {...view.downloads} /> : null}
      />
    ),
  });
  return (
    <>
      {view.chrome.loading && (
        <Progress
          aria-label={m.browser_loading_page({}, { locale })}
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

type ContentProps = ControlProps & { page: RefObject<HTMLDivElement | null> };

function BrowserTabContent({ app, tab, view, page }: ContentProps) {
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
          driving={view.driving}
          onClose={() => view.setDevice(false)}
        >
          <BrowserPageSurface app={app} tab={tab} view={view} page={page} />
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

function pageInput(app: BrowserWindowOptions, view: BrowserWindowState, native: boolean) {
  const { editor } = view;
  const picking = native && editor.tool === "select" && Boolean(editor.session) && view.driving;
  const visible = app.visible !== false;
  const inert = Boolean(app.stale || !visible || view.navigationError);
  return { visible, inert, interactive: !inert && (view.interactive || picking) };
}

function BrowserPageSurface({ app, tab, view, page }: ContentProps) {
  const { editor } = view;
  const native = view.desktop && view.chrome.canUseDesktop;
  const { visible, inert, interactive } = pageInput(app, view, native);
  return (
    <>
      <div ref={page} className="relative size-full" inert={inert}>
        <ElectronBrowserHost
          scope={app}
          tab={tab}
          readOnly={Boolean(app.readOnly)}
          visible={visible}
          interactive={interactive}
          resolvedTheme={app.resolvedTheme}
          onFirstPress={view.onFirstPress}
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
      {native && interactive && !editor.session && !tab.vault_tainted && (
        <BrowserPagePrompts
          scope={app}
          tab={tab}
          onRefresh={view.refresh}
          onFirstPress={view.onFirstPress}
          onOpenTab={app.onOpenTab}
        />
      )}
      {editor.session && (!native || editor.tool !== "select") && (
        <BrowserAnnotationOverlay
          editor={editor}
          viewport={tab.viewport}
          zoom={view.desktop ? 1 : tab.zoom}
        />
      )}
    </>
  );
}
