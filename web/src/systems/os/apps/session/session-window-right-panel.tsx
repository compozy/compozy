import { lazy, Suspense, useState, type KeyboardEvent, type ReactNode } from "react";

import {
  ResizableDrawer,
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
  type Layout,
} from "@compozy/ui";

import {
  requestSessionComposerFocus,
  SessionQuestionnairePanel,
  SessionQuestionsPanelContext,
  SessionReviewPanel,
  useSessionContextActivity,
  type SessionContextActivitySource,
  type SessionInspectorProps,
  type UseSessionCompanionStateResult,
  type UseSessionInspectorStateResult,
  type UseSessionReviewPanelStateResult,
} from "@/systems/session";
import {
  COMPANION_PANEL_DEFAULT_SIZE,
  percentSize,
  useSessionRightRegion,
  type UseSessionRightRegionResult,
} from "@/systems/session-panels/right-region";

import { loadSessionInspector } from "./session-window-module-loader";
import { useMeasuredWidth } from "./use-measured-width";

const SessionInspector = lazy(() =>
  loadSessionInspector().then(module => ({ default: module.SessionInspector }))
);

const MAIN_PANEL_ID = "session-main";
const REVIEW_PANEL_ID = "session-review";
const EXTENSION_PANEL_ID = "session-extension-panel";
const QUESTIONS_PANEL_ID = "session-questions-panel";
const COMPANION_PANEL_ID = "session-companion-panel";
const QUESTIONS_PANEL_SIZE = "36%";
/** Below this measured window width right-region panels open as a drawer (ADR-011 decision 3). */
const SESSION_PANEL_DRAWER_BREAKPOINT = 900;
const EXTENSION_PANEL_MIN_WIDTH = 420;
const COMPANION_PANEL_MIN_WIDTH = 360;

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
  testId = "session-extension-panel-slot",
}: {
  sessionId: string;
  panel: string;
  onClose: () => void;
  children?: ReactNode;
  testId?: string;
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
      data-testid={testId}
      onKeyDown={onKeyDown}
      role="presentation"
    >
      {children}
    </div>
  );
}

/** What an extension panel shows in the right region; the panel host supplies it. */
export interface SessionWindowExtensionPanel {
  title: string;
  content: ReactNode;
  /** The manifest's `default_size`; used until the operator resizes the panel. */
  defaultSize?: string;
}

/** The operator's stored size, then the manifest default, then the region default. */
function extensionSizeFor(
  region: UseSessionRightRegionResult,
  extensionId: string | null,
  extension: SessionWindowExtensionPanel | null | undefined
): string {
  return (
    (extensionId && region.value.sizes.extension[extensionId]) ||
    percentSize(extension?.defaultSize) ||
    region.extensionSize
  );
}

/** The Review panel beside the session pane, with its resize handle. */
function ReviewPanelColumn({
  sessionId,
  workspaceId,
  review,
}: {
  sessionId: string;
  workspaceId: string;
  review: UseSessionReviewPanelStateResult;
}) {
  // A session without a file root has no Review toggle and no viewer links, so it never opens.
  if (!review.open) return null;
  return (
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
  );
}

function ExtensionPanelColumn({
  extensionId,
  panelId = EXTENSION_PANEL_ID,
  title,
  size,
  minSize = EXTENSION_PANEL_MIN_WIDTH,
  children,
}: {
  extensionId: string;
  panelId?: string;
  title: string | undefined;
  size: string;
  minSize?: number;
  children: ReactNode;
}) {
  return (
    <>
      <ResizableHandle aria-label={title ? `Resize ${title} panel` : "Resize panel"} />
      <ResizablePanel
        key={extensionId}
        id={panelId}
        defaultSize={size}
        minSize={minSize}
        maxSize="75%"
        style={{ overflow: "hidden" }}
      >
        {children}
      </ResizablePanel>
    </>
  );
}

function InspectorDrawer({
  inspector,
  inspectorProps,
}: {
  inspector: UseSessionInspectorStateResult;
  inspectorProps: SessionWindowInspectorInput;
}) {
  if (!inspector.open) return null;
  return (
    <Suspense fallback={null}>
      <SessionWindowInspector
        {...inspectorProps}
        drawerOpen
        onDrawerOpenChange={open => {
          if (!open) inspector.close();
        }}
      />
    </Suspense>
  );
}

/**
 * The session window's right side: one surface at a time, from the session's right region
 * (ADR-011). Review, the Questions panel and an extension panel share the resizable slot beside
 * the session pane. The Inspector renders on its own. The region store is the only place where
 * they exclude each other.
 */
export function SessionWindowRightRegion({
  focused,
  sessionId,
  workspaceId,
  review,
  companion,
  companionPanel,
  inspector,
  inspectorProps,
  extensionPanel,
  children,
}: {
  sessionId: string;
  workspaceId: string;
  focused: boolean;
  review: UseSessionReviewPanelStateResult;
  companion?: UseSessionCompanionStateResult;
  /** Always-on Companion panel content; present only on always-on sessions. */
  companionPanel?: ReactNode;
  inspector: UseSessionInspectorStateResult;
  inspectorProps: SessionWindowInspectorInput;
  /** The panel host's content for the open extension panel; an empty slot without it. */
  extensionPanel?: SessionWindowExtensionPanel | null;
  /** The session pane (rail and transcript). */
  children: ReactNode;
}) {
  const region = useSessionRightRegion(sessionId);
  const [host, setHost] = useState<HTMLDivElement | null>(null);
  const width = useMeasuredWidth(host);
  const extensionId = region.extensionPanel;
  const extension = extensionId ? extensionPanel : null;
  const questionsOpen = region.value.kind === "questions";
  const companionOpen = Boolean(companionPanel) && region.value.kind === "companion";
  const narrow = width !== null && width < SESSION_PANEL_DRAWER_BREAKPOINT;
  // The first measurement runs before paint, so a narrow window never paints the inline form.
  const inlineExtension = extensionId !== null && !narrow;
  const inlineCompanion = companionOpen && !narrow;
  const drawerExtension = (extensionId !== null || questionsOpen || companionOpen) && narrow;
  const closeSurface = (kind: "extension" | "questions" | "companion") => {
    if (kind === "companion" && companion) companion.close();
    else region.close(kind);
  };
  const companionSize =
    companion?.size ?? region.value.sizes.companion ?? COMPANION_PANEL_DEFAULT_SIZE;
  const onLayoutChanged = (layout: Layout, meta: { isUserInteraction: boolean }) => {
    if (!meta.isUserInteraction) return;
    if (inlineCompanion) {
      const percent = layout[COMPANION_PANEL_ID];
      if (percent === undefined) return;
      const size = `${Math.round(percent * 10) / 10}%`;
      companion?.setSize(size);
      return;
    }
    const percent = layout[inlineExtension ? EXTENSION_PANEL_ID : REVIEW_PANEL_ID];
    if (percent === undefined) return;
    const size = `${Math.round(percent * 10) / 10}%`;
    if (inlineExtension && extensionId) region.resize(size, extensionId);
    else review.setSize(size);
  };
  const slot = extensionId ? (
    <SessionWindowExtensionSlot
      sessionId={sessionId}
      panel={extensionId}
      onClose={() => closeSurface("extension")}
    >
      {extension?.content}
    </SessionWindowExtensionSlot>
  ) : questionsOpen ? (
    <SessionWindowExtensionSlot
      onClose={() => closeSurface("questions")}
      panel="questions"
      sessionId={sessionId}
      testId="session-questions-panel-slot"
    >
      <SessionQuestionnairePanel
        enabled={focused}
        sessionId={sessionId}
        workspaceId={workspaceId}
      />
    </SessionWindowExtensionSlot>
  ) : companionOpen ? (
    <SessionWindowExtensionSlot
      onClose={() => closeSurface("companion")}
      panel="companion"
      sessionId={sessionId}
      testId="session-companion-panel-slot"
    >
      {companionPanel}
    </SessionWindowExtensionSlot>
  ) : null;
  return (
    <>
      <div ref={setHost} className="flex min-h-0 min-w-0 flex-1 overflow-hidden">
        <ResizableDrawer
          breakpointBasis="container"
          inlineBreakpoint={SESSION_PANEL_DRAWER_BREAKPOINT}
          minWidth={companionOpen ? COMPANION_PANEL_MIN_WIDTH : EXTENSION_PANEL_MIN_WIDTH}
          modal={false}
          open={drawerExtension}
          onOpenChange={next => {
            if (next) return;
            if (questionsOpen) closeSurface("questions");
            else if (companionOpen) closeSurface("companion");
            else closeSurface("extension");
          }}
          width={companionOpen ? COMPANION_PANEL_MIN_WIDTH : EXTENSION_PANEL_MIN_WIDTH}
          onWidthChange={() => undefined}
          title={
            questionsOpen
              ? "Questions"
              : companionOpen
                ? "Companion"
                : (extension?.title ?? "Panel")
          }
          // The panel frame draws its own title row and close button.
          header={<></>}
          content={drawerExtension ? slot : null}
        >
          <ResizablePanelGroup
            orientation="horizontal"
            className="min-h-0 min-w-0 flex-1"
            onLayoutChanged={onLayoutChanged}
            data-testid="session-window-split"
          >
            <ResizablePanel id={MAIN_PANEL_ID} minSize="25%" style={{ overflow: "hidden" }}>
              <div className="flex h-full min-h-0 min-w-0 overflow-hidden">
                {/* The session pane's question dock can hand off to the Questions panel here. */}
                <SessionQuestionsPanelContext value>{children}</SessionQuestionsPanelContext>
              </div>
            </ResizablePanel>
            <ReviewPanelColumn sessionId={sessionId} workspaceId={workspaceId} review={review} />
            {inlineExtension && extensionId ? (
              <ExtensionPanelColumn
                extensionId={extensionId}
                size={extensionSizeFor(region, extensionId, extension)}
                title={extension?.title}
              >
                {slot}
              </ExtensionPanelColumn>
            ) : null}
            {questionsOpen && !narrow ? (
              <ExtensionPanelColumn
                extensionId="questions"
                panelId={QUESTIONS_PANEL_ID}
                size={QUESTIONS_PANEL_SIZE}
                title="Questions"
              >
                {slot}
              </ExtensionPanelColumn>
            ) : null}
            {inlineCompanion ? (
              <ExtensionPanelColumn
                extensionId="companion"
                minSize={COMPANION_PANEL_MIN_WIDTH}
                panelId={COMPANION_PANEL_ID}
                size={companionSize}
                title="Companion"
              >
                {slot}
              </ExtensionPanelColumn>
            ) : null}
          </ResizablePanelGroup>
        </ResizableDrawer>
      </div>
      <InspectorDrawer inspector={inspector} inspectorProps={inspectorProps} />
    </>
  );
}
