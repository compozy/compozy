/**
 * Generic CompozyOS session window around any extension session panel (S1, S2, S3, S5, S13).
 * Composes `DraftShell`, `AnnotatedSessionRail`, transcript + `HostComposer`,
 * `SessionHeadActions`, and `HostRightRegion` with zero extension-specific names or copy.
 * Measures the session window body width via `ResizeObserver` so narrow windows (< 900 px)
 * automatically switch the panel to drawer form covering the full window without squishing.
 */
import { MessageSquare } from "@compozy/ui/icons";
import { useRef, useState, type ReactNode } from "react";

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
import { useWindowWidth } from "./hooks/use-window-width";
import type { ExtensionPanelSpec, RightRegionActivePanel } from "./host-model";
import { HostRightRegion } from "./host-right-region";
import { SessionHeadActions } from "./session-head-actions";

export const DEFAULT_HOST_COMPOSER_PLACEHOLDER = "Message session or type / for commands…";
export const DEFAULT_SIBLING_TAB_TITLE = "Topbar PR chip (web slice)";

export const COMPACT_MENUBAR_CLASS = [
  "[&_[data-slot=os-menubar-safe-area]]:gap-1.5",
  "[&_[data-slot=os-menubar-menus]]:hidden",
  "[&_[data-slot=os-menubar-identity]+span]:hidden",
  "[&_[data-slot=os-menubar-logo]]:shrink-0",
  "[&_[data-slot=os-menubar-workspace]]:shrink-0",
  "[&_[data-slot=os-menubar-workspace]]:whitespace-nowrap",
  "[&_[data-slot=os-menubar-tray]]:shrink-0",
].join(" ");

const SHELL_COMPACT_MENUBAR_PX = 640;
const RAIL_AUTO_HIDE_BREAKPOINT_PX = 640;
const SIDE_DRAWER_MIN_WINDOW_PX = 900;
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
  const [railOpen, setRailOpen] = useState(!railClosed);
  const [inspectorOpen, setInspectorOpen] = useState(false);
  const shellRef = useRef<HTMLDivElement>(null);
  const windowBodyRef = useRef<HTMLDivElement>(null);
  const [overlayHost, setOverlayHost] = useState<HTMLDivElement | null>(null);
  const shellWidth = useWindowWidth(shellRef);
  const windowWidth = useWindowWidth(windowBodyRef);

  const compactMenubar = shellWidth !== null && shellWidth < SHELL_COMPACT_MENUBAR_PX;
  const showRail = railOpen && (windowWidth === null || windowWidth >= RAIL_AUTO_HIDE_BREAKPOINT_PX);
  const showDockedSideDrawer =
    Boolean(sideDrawer) &&
    sideChatsOpen &&
    (windowWidth === null || windowWidth >= SIDE_DRAWER_MIN_WINDOW_PX);

  const tabs: readonly DraftTab[] = customTabs ?? [
    {
      id: "active-session",
      title: sessionTitle,
      glyph: sessionIcon,
      pending: sessionBadge,
    },
    { id: "sibling-tab", title: DEFAULT_SIBLING_TAB_TITLE },
  ];

  const topbar: TopbarSlotValue = {
    actions: (
      <SessionHeadActions
        activeRightPanel={activeRightPanel}
        defaultOverflowOpen={defaultOverflowOpen}
        extensionPanels={extensionPanels}
        inspectorOpen={inspectorOpen}
        narrowMode={narrowHead}
        onToggleInspector={() => setInspectorOpen(prev => !prev)}
        onToggleRail={() => setRailOpen(prev => !prev)}
        onToggleRightPanel={onToggleRightPanel}
        onToggleSideChats={onToggleSideChats}
        railOpen={showRail}
        sideChatsAttention={sideChatsAttention}
        sideChatsCount={sideChatsCount}
        sideChatsOpen={sideChatsOpen}
      />
    ),
  };

  const primaryPanelId = extensionPanels[0]?.id ?? "none";

  return (
    <div className="h-dvh w-full overflow-hidden" ref={shellRef}>
      <DraftShell
        activeTabId={activeTabId}
        app="sessions"
        className={cn("h-full", compactMenubar && COMPACT_MENUBAR_CLASS)}
        glyph={<MessageSquare />}
        leading={<WorkspaceBadge identity={{ kind: "project", name: projectName }} variant="chrome" />}
        notifications={notifications}
        overlay={overlay}
        scope={projectName}
        sessionBadge={sessionBadge}
        tabs={tabs}
        title={sessionTitle}
        topbar={topbar}
      >
      <div
        className="relative flex min-h-0 min-w-0 flex-1 overflow-hidden"
        ref={windowBodyRef}
      >
        {showRail ? (
          <AnnotatedSessionRail
            {...rail}
            onOpenPanel={
              primaryPanelId !== "none" ? () => onToggleRightPanel(primaryPanelId) : undefined
            }
          />
        ) : null}
        <div
          className={
            showRail
              ? "flex min-h-0 min-w-0 flex-1 overflow-hidden border-l border-line"
              : "flex min-h-0 min-w-0 flex-1 overflow-hidden"
          }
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
            <TranscriptColumn>
              {transcriptTurns.map(turn =>
                turn.role === "user" ? (
                  <UserTurn key={turn.id}>{turn.text}</UserTurn>
                ) : (
                  <AgentTurn key={turn.id}>{turn.text}</AgentTurn>
                )
              )}
              {transcriptNotice}
              {transcriptWorkingLabel ? <WorkingLine who={transcriptWorkingLabel} /> : null}
            </TranscriptColumn>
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
