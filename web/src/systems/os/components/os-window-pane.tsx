import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { OverlayContainerContext, SkeletonRows, Spinner } from "@compozy/ui";
import { memo, Suspense, type ReactNode } from "react";

import { WindowScopeContext } from "@/hooks/use-window-scope";
import {
  WindowDataBindingContext,
  WorkspaceBadge,
  type WorkspaceBadgeIdentity,
} from "@/systems/workspace";

import { WindowLiveDataContext } from "../contexts/window-live-data-context";
import { useOsWindowPane } from "../hooks/use-os-window-pane";
import { matchBrowserInstance, osAppId } from "../lib/app-catalog";
import { getOsApp } from "../lib/app-registry";
import { ensureWindowSlotStore } from "../lib/window-slot-registry";
import { OsWindowErrorBoundary } from "./os-window-error-boundary";
import { OsWindowLoadingFallback } from "./os-window-loading-fallback";
import { OsWindowSurface } from "./os-window-surface";

/**
 * One window in its tab's split: the app's surface with its head, toolbar and body. A window
 * hidden behind a collapsed split's switcher, or in a tab that is not showing, stays mounted so
 * returning to it never reloads its surface.
 */
export const OsWindowPane = memo(function OsWindowPane({ windowId }: { windowId: string }) {
  const locale = useLocale();
  // Destructured at the call: the overlay host's callback ref stays its own binding.
  const {
    member,
    liveDataEnabled,
    contentHost,
    setOverlayHost,
    deskBound,
    dragged,
    visible,
    classifyNavigation,
    startHeadDrag,
  } = useOsWindowPane(windowId);
  const { win, focused, windowBinding } = member;
  if (!win) return null;
  const appId = osAppId(win.app);
  if (appId === null) return null;
  const app = getOsApp(appId);
  const title = app.title(locale);
  const Controller = app.Controller;
  const AppIcon = app.icon;

  return (
    <OsWindowSurface
      onClickCapture={classifyNavigation}
      onFocusCapture={member.handleFocusCapture}
      onPointerDownCapture={member.handlePointerDownCapture}
      onPointerEnter={member.handlePointerEnter}
      title={title}
      controlsInToolbar={appId === "browser" && matchBrowserInstance(win.route.pathname) !== null}
      // Root heads show the app in the identity well until the surface
      // publishes its own glyph (or a drill-in trail replaces it).
      glyph={<AppIcon />}
      leading={projectBadgeLead(app, windowBinding.badge, windowId)}
      focused={focused}
      onClose={member.close}
      onUnsplit={win.inSplit ? member.unsplit : undefined}
      slotStore={ensureWindowSlotStore(windowId)}
      // The runtime animates in-window drills against this one named body.
      bodyTransitionName={focused && win.shown ? "os-window-body" : undefined}
      onHeadPointerDown={startHeadDrag}
      className={dragged ? "relative opacity-45" : "relative"}
      hidden={!visible}
      // Named region landmark per window: assistive tech can jump between
      // windows the way sighted users scan the desktop (WCAG landmarks).
      aria-label={m.shell_window_2({ title }, { locale })}
      data-testid={`os-window-${windowId}`}
      data-window-id={windowId}
      data-app={win.app}
      data-instance-key={win.instanceKey}
      data-focused={focused ? "" : undefined}
      data-shown={visible ? "" : undefined}
    >
      <OverlayContainerContext.Provider value={contentHost}>
        {contentHost && deskBound ? (
          <OsWindowErrorBoundary title={title}>
            <Suspense
              fallback={
                <OsWindowLoadingFallback
                  app={app}
                  generic={
                    <SkeletonRows
                      role="status"
                      aria-label={m.shell_loading_2({}, { locale })}
                      className="gap-4 p-4"
                    />
                  }
                  windowId={windowId}
                />
              }
            >
              <WindowLiveDataContext value={liveDataEnabled}>
                {/* Scopes per-window selection (e.g. active worktree) without
                    threading windowId through every descendant hook. */}
                <WindowScopeContext value={windowId}>
                  <WindowDataBindingContext value={windowBinding.data}>
                    <Controller windowId={windowId} />
                  </WindowDataBindingContext>
                </WindowScopeContext>
              </WindowLiveDataContext>
            </Suspense>
          </OsWindowErrorBoundary>
        ) : (
          <div className="flex min-h-32 flex-1 items-center justify-center">
            <Spinner className="size-4 text-subtle" />
          </div>
        )}
      </OverlayContainerContext.Provider>
      <div
        ref={setOverlayHost}
        data-slot="os-window-overlays"
        // contain-paint makes portaled fixed-position scrims resolve against
        // this box, so a dialog dims and travels with its window only.
        className="contain-paint pointer-events-none absolute inset-0 z-40 [&:not(:empty)]:pointer-events-auto"
      />
    </OsWindowSurface>
  );
});

/**
 * The bound item's project in the head on the All projects desktop, unless the app names its
 * project in its own head. Absent (not an empty node) so the head keeps no leading zone.
 */
function projectBadgeLead(
  app: { hidesProjectBadge?: true },
  identity: WorkspaceBadgeIdentity | null,
  windowId: string
): ReactNode {
  if (identity === null || app.hidesProjectBadge) return undefined;
  return (
    <WorkspaceBadge
      identity={identity}
      variant="chrome"
      data-testid={`os-window-project-${windowId}`}
    />
  );
}
