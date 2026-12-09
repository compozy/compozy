import { lazy, Suspense, type KeyboardEvent, type ReactNode } from "react";

import { ResizableHandle, ResizablePanel, ResizablePanelGroup, type Layout } from "@compozy/ui";

import {
  requestSessionComposerFocus,
  SessionReviewPanel,
  useSessionContextActivity,
  type SessionContextActivitySource,
  type SessionInspectorProps,
  type UseSessionInspectorStateResult,
  type UseSessionReviewPanelStateResult,
} from "@/systems/session";
import { useSessionRightRegion } from "@/systems/session-panels/right-region";

import { loadSessionInspector } from "./session-window-module-loader";

const SessionInspector = lazy(() =>
  loadSessionInspector().then(module => ({ default: module.SessionInspector }))
);

const MAIN_PANEL_ID = "session-main";
const REVIEW_PANEL_ID = "session-review";
const EXTENSION_PANEL_ID = "session-extension-panel";

function SessionWindowInspector({
  activitySource: source,
  ...props
}: SessionInspectorProps & {
  activitySource: SessionContextActivitySource;
}) {
  const activity = useSessionContextActivity(
    source.session,
    source.running,
    source.live,
    source.queued,
    source.goal,
    props.usage?.workTime
  );
  return <SessionInspector {...props} activity={activity} />;
}

export type SessionWindowInspectorInput = Omit<
  SessionInspectorProps,
  "drawerOpen" | "onDrawerOpenChange" | "activity"
> & { activitySource: SessionContextActivitySource };

/**
 * The right-region slot of an extension panel (ADR-011 decisions 3 and 9). Escape closes the panel
 * only while focus is inside it; focus then returns to the session's composer. The panel host
 * (`content`) renders into this slot.
 */
function SessionWindowExtensionSlot({
  sessionId,
  panel,
  onClose,
  children,
}: {
  sessionId: string;
  panel: string;
  onClose: () => void;
  children?: ReactNode;
}) {
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== "Escape" || event.defaultPrevented) return;
    event.preventDefault();
    onClose();
    requestSessionComposerFocus(sessionId);
  };
  return (
    <div
      className="flex h-full min-h-0 min-w-0 flex-col overflow-hidden"
      data-panel={panel}
      data-testid="session-extension-panel-slot"
      onKeyDown={onKeyDown}
    >
      {children}
    </div>
  );
}

/** What an extension panel shows in the right region; the panel host supplies it. */
export interface SessionWindowExtensionPanel {
  title: string;
  content: ReactNode;
}

/**
 * The session window's right side: one surface at a time, from the session's right region
 * (ADR-011). Review and an extension panel share the resizable slot beside the session pane. The
 * Inspector renders on its own. The region store is the only place where they exclude each other.
 */
export function SessionWindowRightRegion({
  sessionId,
  workspaceId,
  review,
  inspector,
  inspectorProps,
  extensionPanel,
  children,
}: {
  sessionId: string;
  workspaceId: string;
  review: UseSessionReviewPanelStateResult;
  inspector: UseSessionInspectorStateResult;
  inspectorProps: SessionWindowInspectorInput;
  /** The panel host's content for the open extension panel; an empty slot without it. */
  extensionPanel?: SessionWindowExtensionPanel | null;
  /** The session pane (rail and transcript). */
  children: ReactNode;
}) {
  const region = useSessionRightRegion(sessionId);
  const extensionId = region.extensionPanel;
  const extension = extensionId ? extensionPanel : null;
  const onLayoutChanged = (layout: Layout, meta: { isUserInteraction: boolean }) => {
    if (!meta.isUserInteraction) return;
    const percent = layout[extensionId ? EXTENSION_PANEL_ID : REVIEW_PANEL_ID];
    if (percent === undefined) return;
    const size = `${Math.round(percent * 10) / 10}%`;
    if (extensionId) region.resize(size, extensionId);
    else review.setSize(size);
  };
  return (
    <>
      <ResizablePanelGroup
        orientation="horizontal"
        className="min-h-0 min-w-0 flex-1"
        onLayoutChanged={onLayoutChanged}
        data-testid="session-window-split"
      >
        <ResizablePanel id={MAIN_PANEL_ID} minSize="25%" style={{ overflow: "hidden" }}>
          <div className="flex h-full min-h-0 min-w-0 overflow-hidden">{children}</div>
        </ResizablePanel>
        {/* A session without a file root has no Review toggle and no viewer links, so it never opens. */}
        {review.open ? (
          <>
            <ResizableHandle aria-label="Resize review panel" />
            <ResizablePanel
              id={REVIEW_PANEL_ID}
              defaultSize={review.size}
              minSize={360}
              maxSize="75%"
              style={{ overflow: "hidden" }}
            >
              <SessionReviewPanel sessionId={sessionId} workspaceId={workspaceId} review={review} />
            </ResizablePanel>
          </>
        ) : null}
        {extensionId ? (
          <>
            <ResizableHandle
              aria-label={extension ? `Resize ${extension.title} panel` : "Resize panel"}
            />
            <ResizablePanel
              key={extensionId}
              id={EXTENSION_PANEL_ID}
              defaultSize={region.extensionSize}
              minSize={420}
              maxSize="75%"
              style={{ overflow: "hidden" }}
            >
              <SessionWindowExtensionSlot
                sessionId={sessionId}
                panel={extensionId}
                onClose={() => region.close("extension")}
              >
                {extension?.content}
              </SessionWindowExtensionSlot>
            </ResizablePanel>
          </>
        ) : null}
      </ResizablePanelGroup>
      {inspector.open ? (
        <Suspense fallback={null}>
          <SessionWindowInspector
            {...inspectorProps}
            drawerOpen
            onDrawerOpenChange={open => {
              if (!open) inspector.close();
            }}
          />
        </Suspense>
      ) : null}
    </>
  );
}
