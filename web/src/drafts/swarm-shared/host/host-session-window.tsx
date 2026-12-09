/**
 * Generic CompozyOS session window around any extension session panel (S1, S2, S3, S5, S13).
 * Composes `DraftShell`, `AnnotatedSessionRail`, transcript + `HostComposer`,
 * `SessionHeadActions`, and `HostRightRegion` with zero extension-specific names or copy.
 * Measures the session window body width via `ResizeObserver` so narrow windows (< 900 px)
 * automatically switch the panel to drawer form covering the full window without squishing.
 */
import { MessageSquare } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import { cn, type TopbarSlotValue } from "@compozy/ui";

import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import { DraftShell, type DraftTab } from "../../always-on-agents-shared/draft-shell";
import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
  WorkingLine,
} from "../../always-on-agents-shared/transcript";
import type { LeadTranscriptTurn } from "../fixtures/sessions";
import type { PanelSizePreset } from "../right-region";
import { AnnotatedSessionRail, type AnnotatedSessionRailProps } from "./annotated-session-rail";
import { useHostWindowLayout } from "./hooks/use-host-window-layout";
import type { ExtensionPanelSpec, RightRegionActivePanel } from "./host-model";
import { HostRightRegion } from "./host-right-region";
import {
  COMPACT_MENUBAR_CLASS,
  DEFAULT_HOST_COMPOSER_PLACEHOLDER,
  DEFAULT_SIBLING_TAB_TITLE,
} from "./host-window-constants";
import { SessionHeadActions } from "./session-head-actions";

/** Docked side-chat drawer width beside the transcript. */
const SIDE_DRAWER_WIDTH_PX = 368;

/**
 * Wraps `DraftComposer` so its action footer stays on a single horizontal row even inside
 * narrow transcript panes (such as panel at `max` 75% width or compact windows).
 */
export function HostComposer({
  above,
  children,
  placeholder = DEFAULT_HOST_COMPOSER_PLACEHOLDER,
}: {
  above?: ReactNode;
  children?: ReactNode;
  placeholder?: string;
}) {
  return (
    <div
      className={[
        "@container/composer shrink-0",
        "[&_[data-testid=session-composer-stack]>div:last-child]:flex-nowrap",
        "[&_[data-testid=session-composer-stack]>div:last-child>div:first-child]:flex-nowrap",
        "[&_[data-testid=session-composer-stack]>div:last-child>div:first-child]:overflow-hidden",
        "[&_[data-testid=session-composer-stack]>div:last-child>div:first-child>button:first-child]:min-w-0",
        "[&_[data-testid=session-composer-stack]>div:last-child>div:first-child>button:first-child]:shrink",
        "@max-[420px]/composer:[&_[data-testid=composer-shell]>div]:px-2",
        "@max-[420px]/composer:[&_[data-testid=composer-shell]>div>div]:px-0",
      ].join(" ")}
    >
      <DraftComposer above={above} placeholder={placeholder}>
        {children}
      </DraftComposer>
    </div>
  );
}

export interface HostSessionWindowProps {
  sessionTitle: string;
  sessionIcon?: ReactNode;
  projectName?: string;
  notifications?: number;
  sessionBadge?: number;
  /** Optional explicit window tabs (defaults to active session + sibling tab with independent counts). */
  tabs?: readonly DraftTab[];
  activeTabId?: string;
  rail: Omit<AnnotatedSessionRailProps, "onOpenPanel">;
  railClosed?: boolean;
  extensionPanels: readonly ExtensionPanelSpec[];
  activeRightPanel: RightRegionActivePanel;
  onToggleRightPanel: (next: RightRegionActivePanel) => void;
  rightPanelTitle: string;
  rightPanelNode: ReactNode;
  panelSize?: PanelSizePreset;
  sideChatsCount?: number;
  sideChatsAttention?: boolean;
  sideChatsOpen?: boolean;
  onToggleSideChats?: () => void;
  sideDrawer?: ReactNode;
  narrowHead?: boolean;
  defaultOverflowOpen?: boolean;
  transcriptTurns: readonly LeadTranscriptTurn[];
  transcriptWorkingLabel?: string | null;
  transcriptNotice?: ReactNode;
  composerPlaceholder?: string;
  composerValue?: ReactNode;
  composerAbove?: ReactNode;
  overlay?: ReactNode;
}

function hostTabsFor(
  customTabs: readonly DraftTab[] | undefined,
  sessionTitle: string,
  sessionIcon: ReactNode,
  sessionBadge: number
): readonly DraftTab[] {
  if (customTabs) return customTabs;
  return [
    { id: "active-session", title: sessionTitle, glyph: sessionIcon, pending: sessionBadge },
    { id: "sibling-tab", title: DEFAULT_SIBLING_TAB_TITLE },
  ];
}

function primaryPanelOpener(
  extensionPanels: readonly ExtensionPanelSpec[],
  onToggleRightPanel: (next: RightRegionActivePanel) => void
): (() => void) | undefined {
  const primaryPanelId = extensionPanels[0]?.id;
  return primaryPanelId ? () => onToggleRightPanel(primaryPanelId) : undefined;
}

/** Lead transcript turns, optional notice, and the working line. */
function HostTranscript({
  turns,
  notice,
  workingLabel,
}: {
  turns: readonly LeadTranscriptTurn[];
  notice?: ReactNode;
  workingLabel: string | null;
}) {
  return (
    <TranscriptColumn>
      {turns.map(turn =>
        turn.role === "user" ? (
          <UserTurn key={turn.id}>{turn.text}</UserTurn>
        ) : (
          <AgentTurn key={turn.id}>{turn.text}</AgentTurn>
        )
      )}
      {notice}
      {workingLabel ? <WorkingLine who={workingLabel} /> : null}
    </TranscriptColumn>
  );
}

export function HostSessionWindow({
  sessionTitle,
  sessionIcon,
  projectName = "compozy",
  notifications = 0,
  sessionBadge = 0,
  tabs: customTabs,
  activeTabId = "active-session",
  rail,
  railClosed = false,
  extensionPanels,
  activeRightPanel,
  onToggleRightPanel,
  rightPanelTitle,
  rightPanelNode,
  panelSize = "default",
  sideChatsCount = 0,
  sideChatsAttention = false,
  sideChatsOpen = false,
  onToggleSideChats,
  sideDrawer,
  narrowHead = false,
  defaultOverflowOpen = false,
  transcriptTurns,
  transcriptWorkingLabel = "Agent",
  transcriptNotice,
  composerPlaceholder = DEFAULT_HOST_COMPOSER_PLACEHOLDER,
  composerValue,
  composerAbove,
  overlay,
}: HostSessionWindowProps) {
  const [inspectorOpen, setInspectorOpen] = useState(false);
  const {
    shellRef,
    windowBodyRef,
    windowWidth,
    overlayHost,
    setOverlayHost,
    toggleRail,
    compactMenubar,
    showRail,
    showDockedSideDrawer,
  } = useHostWindowLayout({
    railClosed,
    wantsSideDrawer: Boolean(sideDrawer) && sideChatsOpen,
  });

  const tabs = hostTabsFor(customTabs, sessionTitle, sessionIcon, sessionBadge);

  const topbar: TopbarSlotValue = {
    actions: (
      <SessionHeadActions
        activeRightPanel={activeRightPanel}
        defaultOverflowOpen={defaultOverflowOpen}
        extensionPanels={extensionPanels}
        inspectorOpen={inspectorOpen}
        narrowMode={narrowHead}
        onToggleInspector={() => setInspectorOpen(prev => !prev)}
        onToggleRail={toggleRail}
        onToggleRightPanel={onToggleRightPanel}
        onToggleSideChats={onToggleSideChats}
        railOpen={showRail}
        sideChatsAttention={sideChatsAttention}
        sideChatsCount={sideChatsCount}
        sideChatsOpen={sideChatsOpen}
      />
    ),
  };

  return (
    <div className="h-dvh w-full overflow-hidden" ref={shellRef}>
      <DraftShell
        activeTabId={activeTabId}
        app="sessions"
        className={cn("h-full", compactMenubar && COMPACT_MENUBAR_CLASS)}
        glyph={<MessageSquare />}
        leading={
          <WorkspaceBadge identity={{ kind: "project", name: projectName }} variant="chrome" />
        }
        notifications={notifications}
        overlay={overlay}
        scope={projectName}
        sessionBadge={sessionBadge}
        tabs={tabs}
        title={sessionTitle}
        topbar={topbar}
      >
        <div className="relative flex min-h-0 min-w-0 flex-1 overflow-hidden" ref={windowBodyRef}>
          {showRail ? (
            <AnnotatedSessionRail
              {...rail}
              onOpenPanel={primaryPanelOpener(extensionPanels, onToggleRightPanel)}
            />
          ) : null}
          <div
            className={cn(
              "flex min-h-0 min-w-0 flex-1 overflow-hidden",
              showRail && "border-l border-line"
            )}
          >
            <HostRightRegion
              onPanelOpenChange={open => {
                if (!open) onToggleRightPanel("none");
              }}
              overlayContainer={overlayHost}
              panel={rightPanelNode}
              panelOpen={activeRightPanel !== "none"}
              panelSize={panelSize}
              panelTitle={rightPanelTitle}
              sideDrawer={showDockedSideDrawer ? sideDrawer : undefined}
              sideDrawerWidthPx={showDockedSideDrawer ? SIDE_DRAWER_WIDTH_PX : 0}
              windowWidth={windowWidth}
            >
              <HostTranscript
                notice={transcriptNotice}
                turns={transcriptTurns}
                workingLabel={transcriptWorkingLabel}
              />
              <HostComposer above={composerAbove} placeholder={composerPlaceholder}>
                {composerValue}
              </HostComposer>
            </HostRightRegion>
          </div>
          <div
            className="contain-paint pointer-events-none absolute inset-0 z-40 [&:not(:empty)]:pointer-events-auto"
            data-slot="host-window-drawer-overlay"
            ref={setOverlayHost}
          />
        </div>
      </DraftShell>
    </div>
  );
}
