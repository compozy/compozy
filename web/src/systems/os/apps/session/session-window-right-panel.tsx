import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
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
import { useMeasuredWidth } from "@/hooks/use-measured-width";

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
  const locale = useLocale();
  // A session without a file root has no Review toggle and no viewer links, so it never opens.
  if (!review.open) return null;
  return (
    <>
      <ResizableHandle aria-label={m.shell_apps_resize_review_panel({}, { locale })} />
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
  const locale = useLocale();
  return (
    <>
      <ResizableHandle
        aria-label={
          title
            ? m.shell_apps_resize_panel({ title }, { locale })
            : m.shell_apps_resize_panel_2({}, { locale })
        }
      />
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

type ActiveRightSurface = "extension" | "questions" | "companion" | null;

function activeRightSurface(
  extensionId: string | null,
  questionsOpen: boolean,
  companionOpen: boolean
): ActiveRightSurface {
  if (extensionId) return "extension";
  if (questionsOpen) return "questions";
  if (companionOpen) return "companion";
  return null;
}

function rightSurfaceTitle(
  locale: Locale,
  surface: ActiveRightSurface,
  extension: SessionWindowExtensionPanel | null | undefined
): string {
  if (surface === "questions") return m.shell_apps_questions({}, { locale });
  if (surface === "companion") return m.shell_apps_companion({}, { locale });
  return extension?.title ?? m.shell_apps_panel({}, { locale });
}

function applyRightRegionLayout(
  layout: Layout,
  options: {
    inlineCompanion: boolean;
    inlineExtension: boolean;
    extensionId: string | null;
    companion?: UseSessionCompanionStateResult;
    region: ReturnType<typeof useSessionRightRegion>;
    review: UseSessionReviewPanelStateResult;
  }
) {
  if (options.inlineCompanion) {
    const percent = layout[COMPANION_PANEL_ID];
    if (percent === undefined) return;
    options.companion?.setSize(`${Math.round(percent * 10) / 10}%`);
    return;
  }
  const percent = layout[options.inlineExtension ? EXTENSION_PANEL_ID : REVIEW_PANEL_ID];
  if (percent === undefined) return;
  const size = `${Math.round(percent * 10) / 10}%`;
  if (options.inlineExtension && options.extensionId) {
    options.region.resize(size, options.extensionId);
  } else {
    options.review.setSize(size);
  }
}

function RightSurfaceSlot({
  surface,
  sessionId,
  workspaceId,
  focused,
  extensionId,
  extension,
  companionPanel,
  onClose,
}: {
  surface: ActiveRightSurface;
  sessionId: string;
  workspaceId: string;
  focused: boolean;
  extensionId: string | null;
  extension: SessionWindowExtensionPanel | null | undefined;
  companionPanel?: ReactNode;
  onClose: (kind: "extension" | "questions" | "companion") => void;
}) {
  if (surface === "extension" && extensionId) {
    return (
      <SessionWindowExtensionSlot
        onClose={() => onClose("extension")}
        panel={extensionId}
        sessionId={sessionId}
      >
        {extension?.content}
      </SessionWindowExtensionSlot>
    );
  }
  if (surface === "questions") {
    return (
      <SessionWindowExtensionSlot
        onClose={() => onClose("questions")}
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
    );
  }
  if (surface === "companion") {
    return (
      <SessionWindowExtensionSlot
        onClose={() => onClose("companion")}
        panel="companion"
        sessionId={sessionId}
        testId="session-companion-panel-slot"
      >
        {companionPanel}
      </SessionWindowExtensionSlot>
    );
  }
  return null;
}

function RightRegionInlineColumn({
  surface,
  narrow,
  extensionId,
  extension,
  region,
  companionSize,
  slot,
}: {
  surface: ActiveRightSurface;
  narrow: boolean;
  extensionId: string | null;
  extension: SessionWindowExtensionPanel | null | undefined;
  region: ReturnType<typeof useSessionRightRegion>;
  companionSize: string;
  slot: ReactNode;
}) {
  const locale = useLocale();
  if (narrow || !surface) return null;
  if (surface === "extension" && extensionId) {
    return (
      <ExtensionPanelColumn
        extensionId={extensionId}
        size={extensionSizeFor(region, extensionId, extension)}
        title={extension?.title}
      >
        {slot}
      </ExtensionPanelColumn>
    );
  }
  if (surface === "questions") {
    return (
      <ExtensionPanelColumn
        extensionId="questions"
        panelId={QUESTIONS_PANEL_ID}
        size={QUESTIONS_PANEL_SIZE}
        title={m.shell_apps_questions({}, { locale })}
      >
        {slot}
      </ExtensionPanelColumn>
    );
  }
  return (
    <ExtensionPanelColumn
      extensionId="companion"
      minSize={COMPANION_PANEL_MIN_WIDTH}
      panelId={COMPANION_PANEL_ID}
      size={companionSize}
      title={m.shell_apps_companion({}, { locale })}
    >
      {slot}
    </ExtensionPanelColumn>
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
  const locale = useLocale();
  const region = useSessionRightRegion(sessionId);
  const [host, setHost] = useState<HTMLDivElement | null>(null);
  const width = useMeasuredWidth(host);
  const extensionId = region.extensionPanel;
  const extension = extensionId ? extensionPanel : null;
  const surface = activeRightSurface(
    extensionId,
    region.value.kind === "questions",
    Boolean(companionPanel) && region.value.kind === "companion"
  );
  const narrow = width !== null && width < SESSION_PANEL_DRAWER_BREAKPOINT;
  const drawerOpen = surface !== null && narrow;
  const drawerWidth =
    surface === "companion" ? COMPANION_PANEL_MIN_WIDTH : EXTENSION_PANEL_MIN_WIDTH;
  const companionSize =
    companion?.size ?? region.value.sizes.companion ?? COMPANION_PANEL_DEFAULT_SIZE;

  const closeSurface = (kind: "extension" | "questions" | "companion") => {
    if (kind === "companion" && companion) companion.close();
    else region.close(kind);
  };

  const slot = (
    <RightSurfaceSlot
      companionPanel={companionPanel}
      extension={extension}
      extensionId={extensionId}
      focused={focused}
      onClose={closeSurface}
      sessionId={sessionId}
      surface={surface}
      workspaceId={workspaceId}
    />
  );

  return (
    <>
      <div ref={setHost} className="flex min-h-0 min-w-0 flex-1 overflow-hidden">
        <ResizableDrawer
          breakpointBasis="container"
          inlineBreakpoint={SESSION_PANEL_DRAWER_BREAKPOINT}
          minWidth={drawerWidth}
          modal={false}
          open={drawerOpen}
          onOpenChange={next => {
            if (!next && surface) closeSurface(surface);
          }}
          width={drawerWidth}
          onWidthChange={() => undefined}
          title={rightSurfaceTitle(locale, surface, extension)}
          header={<></>}
          content={drawerOpen ? slot : null}
        >
          <ResizablePanelGroup
            orientation="horizontal"
            className="min-h-0 min-w-0 flex-1"
            onLayoutChanged={(layout, meta) => {
              if (!meta.isUserInteraction) return;
              applyRightRegionLayout(layout, {
                inlineCompanion: surface === "companion" && !narrow,
                inlineExtension: surface === "extension" && !narrow,
                extensionId,
                companion,
                region,
                review,
              });
            }}
            data-testid="session-window-split"
          >
            <ResizablePanel id={MAIN_PANEL_ID} minSize="25%" style={{ overflow: "hidden" }}>
              <div className="flex h-full min-h-0 min-w-0 overflow-hidden">
                <SessionQuestionsPanelContext value>{children}</SessionQuestionsPanelContext>
              </div>
            </ResizablePanel>
            <ReviewPanelColumn sessionId={sessionId} workspaceId={workspaceId} review={review} />
            <RightRegionInlineColumn
              companionSize={companionSize}
              extension={extension}
              extensionId={extensionId}
              narrow={narrow}
              region={region}
              slot={slot}
              surface={surface}
            />
          </ResizablePanelGroup>
        </ResizableDrawer>
      </div>
      <InspectorDrawer inspector={inspector} inspectorProps={inspectorProps} />
    </>
  );
}
