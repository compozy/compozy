import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import {
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
  Sheet,
  SheetContent,
  SheetTitle,
} from "@compozy/ui";

import { cn } from "@/lib/utils";

import {
  SESSION_SIDEBAR_PANEL_ID,
  useSessionSidebarLayout,
} from "../hooks/use-session-sidebar-layout";
import { SessionWindowPhoneContext } from "../contexts/session-window-phone-context";
import {
  SESSION_SIDEBAR_DEFAULT_WIDTH,
  SESSION_SIDEBAR_MAX_WIDTH,
} from "../lib/session-sidebar-width";
import { SESSION_SIDEBAR_PANE_FRAME, SESSION_SIDEBAR_SPLIT_FRAME } from "./session-sidebar-frame";

/**
 * Session window body: the sessions rail and the session pane split by a
 * resize handle. The rail's open state and width belong to this session
 * window; the width holds in pixels when the window resizes, within its bounds
 * and never past half the window. The split spans the window, so it also tells
 * the rail when the window is in phone layout.
 */
export function SessionSidebarLayout({
  sidebar,
  children,
}: {
  /** The rail: fills the resizable panel. */
  sidebar: ReactNode;
  /** The session pane right of the rail. */
  children: ReactNode;
}) {
  const locale = useLocale();

  const layout = useSessionSidebarLayout();
  const { phone } = layout;

  return (
    <SessionWindowPhoneContext value={phone}>
      <ResizablePanelGroup
        elementRef={layout.groupRef}
        orientation="horizontal"
        disabled={!layout.open}
        className={cn(
          SESSION_SIDEBAR_SPLIT_FRAME,
          "data-toggling:*:data-panel:transition-[flex-grow] data-toggling:*:data-panel:duration-shell-slow motion-reduce:*:data-panel:transition-none"
        )}
        onLayoutChanged={layout.onLayoutChanged}
        onDoubleClick={layout.onDoubleClick}
      >
        <ResizablePanel
          id={SESSION_SIDEBAR_PANEL_ID}
          panelRef={layout.panelRef}
          collapsible
          collapsedSize={0}
          defaultSize={layout.mountSize}
          minSize={layout.railMinSize}
          maxSize={SESSION_SIDEBAR_MAX_WIDTH}
          groupResizeBehavior="preserve-pixel-size"
          style={{ overflow: "hidden" }}
        >
          {!phone && sidebar}
        </ResizablePanel>
        {/* The library's own reset targets the mount size, so the group resets to the default. */}
        <ResizableHandle
          aria-label={m.session_sidebar_resize_sessions_sidebar({}, { locale })}
          className={cn(!layout.open && "hidden")}
          disableDoubleClick
          elementRef={layout.handleRef}
        />
        <ResizablePanel
          minSize="50%"
          className={SESSION_SIDEBAR_PANE_FRAME}
          style={{ overflow: "hidden" }}
        >
          {children}
        </ResizablePanel>
      </ResizablePanelGroup>
      {phone && (
        <Sheet open={layout.sheetOpen} onOpenChange={layout.setOpen}>
          <SheetContent
            side="left"
            className="max-w-[92vw] gap-0 p-0"
            style={{ width: SESSION_SIDEBAR_DEFAULT_WIDTH }}
            aria-describedby={undefined}
          >
            <SheetTitle className="flex h-window-head shrink-0 items-center border-b border-line px-4">
              {m.session_sidebar_sessions({}, { locale })}
            </SheetTitle>
            <div className="min-h-0 flex-1">{sidebar}</div>
          </SheetContent>
        </Sheet>
      )}
    </SessionWindowPhoneContext>
  );
}
