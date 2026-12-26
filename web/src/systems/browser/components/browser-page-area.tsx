import { useState, type RefObject } from "react";
import { useDocumentVisible } from "@/hooks/use-document-visible";
import { useBrowserLeaveNotice } from "../hooks/use-browser-page-prompt";
import type { BrowserWindowOptions, BrowserWindowState } from "../hooks/use-browser-window";
import { agentLabel } from "../lib/browser-agent-use";
import type { BrowserHighlight, BrowserTab } from "../types";
import { BrowserAgentLayer } from "./browser-agent-layer";
import { BrowserAnnotationOverlay } from "./browser-annotation-overlay";
import { BrowserAnnotationPanel } from "./browser-annotation-panel";
import { BrowserDeviceToolbar } from "./browser-device-toolbar";
import { BrowserFindBar } from "./browser-find-bar";
import { BrowserInfobar } from "./browser-infobar";
import { BrowserPageFailure } from "./browser-page-failure";
import { BrowserPageMenuHost } from "./browser-page-menu-host";
import { BrowserPagePrompts } from "./browser-page-prompts";
import { AbovePage } from "./desktop-layers";
import { ElectronBrowserHost } from "./electron-browser-host";

interface PageAreaProps {
  app: BrowserWindowOptions;
  tab: BrowserTab;
  view: BrowserWindowState;
  page: RefObject<HTMLDivElement | null>;
  /** Takes control and gives the keyboard to the page. */
  onTake: () => void;
}

interface PageSurfaceProps extends PageAreaProps {
  highlight?: BrowserHighlight;
  onNavigation: () => void;
  onRepeatAction: (tab: BrowserTab) => void;
}

/** The page of a tab and all that covers it. */
export function BrowserPageArea({ app, tab, view, page, onTake }: PageAreaProps) {
  const { editor } = view;
  const [highlight, setHighlight] = useState<BrowserHighlight>();
  const [documentKey, setDocumentKey] = useState(0);
  const documentVisible = useDocumentVisible();
  const leave = useBrowserLeaveNotice(tab);
  const notice =
    leave.notice ??
    (view.commandError
      ? { text: view.commandError, dismiss: view.dismissCommandError }
      : undefined);
  const shown = documentVisible && app.visible !== false && view.passive.stream?.connected === true;
  return (
    <div className="@container/annotation relative flex size-full min-h-0 min-w-0 overflow-hidden">
      <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
        <BrowserDeviceToolbar
          open={view.device}
          zoom={view.zoom}
          readOnly={view.locked || view.resize.isPending}
          viewport={tab.viewport}
          onResize={view.resize.mutate}
          // A page with an open dialog does not answer a new size.
          driving={view.driving && !tab.pending_dialog}
          shown={shown}
          onClose={() => view.setDevice(false)}
        >
          <BrowserPageSurface
            highlight={highlight}
            onNavigation={() => setDocumentKey(key => key + 1)}
            app={app}
            tab={tab}
            view={view}
            page={page}
            onTake={onTake}
            onRepeatAction={leave.onRepeatAction}
          />
        </BrowserDeviceToolbar>
        {view.find && (!view.locked || view.passive.active) && !tab.vault_tainted && (
          <AbovePage className="z-2">
            <BrowserFindBar
              key={tab.tab_id}
              documentKey={documentKey}
              onHighlight={setHighlight}
              scope={app}
              tabId={tab.tab_id}
              onClose={() => view.setFind(false)}
            />
          </AbovePage>
        )}
      </div>
      {notice && (
        <AbovePage className="z-3">
          <div className="pointer-events-auto absolute inset-x-0 top-0 z-20">
            <BrowserInfobar {...notice} />
          </div>
        </AbovePage>
      )}
      {view.navigationError && (
        <BrowserPageFailure app={app} tab={tab} view={view} code={view.navigationError} />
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

function BrowserPageSurface({
  app,
  tab,
  view,
  page,
  onTake,
  onRepeatAction,
  highlight,
  onNavigation,
}: PageSurfaceProps) {
  const { editor } = view;
  const native = view.desktop && view.chrome.canUseDesktop;
  const { visible, inert, interactive } = pageInput(app, view, native);
  return (
    <>
      <div ref={page} className="relative size-full" inert={inert}>
        <ElectronBrowserHost
          highlight={highlight}
          onNavigation={onNavigation}
          scope={app}
          tab={tab}
          readOnly={Boolean(app.readOnly)}
          visible={visible}
          covered={Boolean(view.navigationError)}
          interactive={interactive}
          resolvedTheme={app.resolvedTheme}
          onFirstPress={view.onFirstPress}
          agentName={agentLabel(tab, tab.control.owner.slice("agent:".length)) || view.agentName}
          onPopup={view.openPopup}
          onDevTools={view.refresh}
          annotationSessionId={
            editor.tool === "select" ? editor.session?.annotation_session_id : undefined
          }
          onPick={point => editor.select({ point })}
        />
      </div>
      {view.agentControls && !inert && !tab.vault_tainted && (
        <AbovePage>
          <BrowserAgentLayer tab={tab} view={view} onTake={onTake} />
        </AbovePage>
      )}
      <BrowserPageMenuHost tab={tab} view={view} page={page} searchUrl={app.searchUrl} />
      {native && interactive && !editor.session && !tab.vault_tainted && (
        <BrowserPagePrompts
          scope={app}
          tab={tab}
          onRefresh={view.refresh}
          onFirstPress={view.onFirstPress}
          onRepeatAction={onRepeatAction}
          onShowPrompt={app.onOpenTab}
        />
      )}
      {editor.session && (!native || editor.tool !== "select") && (
        <AbovePage>
          <BrowserAnnotationOverlay
            editor={editor}
            viewport={tab.viewport}
            zoom={view.desktop ? 1 : tab.zoom}
          />
        </AbovePage>
      )}
    </>
  );
}
