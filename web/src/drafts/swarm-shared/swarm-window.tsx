/**
 * Complete CompozyOS session window around the Swarm extension panel:
 * `DraftShell`, `SwarmRail`, snapshot-derived lead transcript + `DraftComposer`, window head
 * with panel toggles, `RightRegion` (docked >= 900 px, drawer < 900 px), and `overlay`.
 */
import { MessageSquare, Network, type LucideIcon } from "@compozy/ui/icons";
import { useRef, useState, type ReactNode } from "react";

import { cn, type TopbarSlotValue } from "@compozy/ui";

import { SessionPanelToggle } from "@/systems/session/components/session-panel-toggle";
import { SIDE_CHAT_PANEL_TOGGLE } from "@/systems/session/lib/session-side";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import { DraftShell, type DraftTab } from "../always-on-agents-shared/draft-shell";
import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
  WorkingLine,
} from "../always-on-agents-shared/transcript";
import type { LeadTranscriptTurn } from "./fixtures/sessions";
import { selectCounts, selectWaitingChains } from "./fixtures/selectors";
import { useContainerNarrow } from "./hooks/use-container-narrow";
import type { SwarmSnapshot } from "./model";
import { PanelToggle } from "./panel-toggle";
import { RightRegion, type PanelFormMode, type PanelSizePreset } from "./right-region";
import { SwarmRail, type SwarmRailPreset } from "./swarm-rail";

const SHELL_COMPACT_MENUBAR_PX = 640;

const SWARM_COMPACT_MENUBAR_CLASS = [
  "[&_[data-slot=os-menubar-safe-area]]:gap-1.5",
  "[&_[data-slot=os-menubar-menus]]:hidden",
  "[&_[data-slot=os-menubar-identity]+span]:hidden",
  "[&_[data-slot=os-menubar-logo]]:shrink-0",
  "[&_[data-slot=os-menubar-workspace]]:shrink-0",
  "[&_[data-slot=os-menubar-workspace]]:whitespace-nowrap",
  "[&_[data-slot=os-menubar-tray]]:shrink-0",
].join(" ");

export interface SecondPanelToggleSpec {
  icon: LucideIcon;
  name: string;
  count?: number;
  attention?: boolean;
  open?: boolean;
  shortcut?: string;
  unhealthyReason?: string;
  onToggle?: () => void;
}

export interface SwarmWindowProps {
  swarm: SwarmSnapshot;
  panelTitle?: string;
  panelIcon?: LucideIcon;
  panelOpen?: boolean;
  onPanelOpenChange?: (open: boolean) => void;
  panelSize?: PanelSizePreset;
  panelMinSizePx?: number;
  panelMaxSize?: string;
  drawerFallback?: boolean;
  /** Optional explicit panel form override; `"auto"` uses measured window width (< 900 px drawer). */
  panelMode?: PanelFormMode;
  /** Optional second extension panel toggle in the window head (for S1 states). */
  secondToggle?: SecondPanelToggleSpec;
  /** Unhealthy tooltip text on the primary panel toggle (for S1 unhealthy state). */
  toggleUnhealthyReason?: string;
  /** Extra side-chat toggle count / attention state. */
  sideChatsCount?: number;
  railPreset?: SwarmRailPreset;
  railClosed?: boolean;
  railWidth?: number;
  transcript?: ReactNode;
  transcriptTurns?: readonly LeadTranscriptTurn[];
  composerPlaceholder?: string;
  composerAbove?: ReactNode;
  topbar?: TopbarSlotValue;
  overlay?: ReactNode;
  panel: ReactNode;
}

function buildSnapshotStatusParagraph(swarm: SwarmSnapshot): string {
  const counts = selectCounts(swarm);
  const openAttention = swarm.attention.filter(item => item.status !== "answered");
  const waiting = selectWaitingChains(swarm.members);
  const progress =
    counts.assignmentsTotal > 0
      ? `${counts.assignmentsFinished} of ${counts.assignmentsTotal} assignments finished.`
      : "";

  if (swarm.state === "finished") {
    return (
      swarm.finalSummary ??
      `All ${counts.assignmentsTotal} assignments landed cleanly and ${counts.retired} members retired.`
    );
  }
  if (swarm.state === "paused") {
    if (swarm.pauseCause === "limit_reached") {
      return `${progress} Swarm paused after reaching the token spend limit. Raise or remove the limit in the Swarm panel to resume.`.trim();
    }
    if (swarm.pauseCause === "lead_stopped") {
      return `${progress} Swarm paused because the lead session stopped. Resume from the Swarm panel when ready.`.trim();
    }
    return `${progress} Swarm is paused by you. Running turns finish and new wakes are held until you resume.`.trim();
  }
  if (swarm.state === "stalled") {
    return `${progress} No member has reported progress recently and the swarm is stalled. Review the Swarm panel or message lead to unblock.`.trim();
  }
  if (openAttention.length === 1) {
    const item = openAttention[0]!;
    if (item.kind === "question") {
      const who = item.memberName ? `\`${item.memberName}\`` : "A member";
      return `${progress} ${who} asked: "${item.title}" You can answer directly in the Swarm panel.`.trim();
    }
    return `${progress} One item needs your attention in the Swarm panel: ${item.title}.`.trim();
  }
  if (openAttention.length > 1) {
    return `${progress} ${openAttention.length} items need your attention in the Swarm panel (oldest first).`.trim();
  }
  if (waiting.length > 0) {
    const chainSummary =
      waiting.length === 1
        ? `\`${waiting[0]!.waiter.name}\` is waiting on \`${waiting[0]!.blocker.name}\``
        : waiting.map(row => `\`${row.waiter.name}\` waits on \`${row.blocker.name}\``).join(", ");
    return `${progress} ${chainSummary}. Nothing needs your input right now.`.trim();
  }
  return `${progress} ${counts.working} working and ${counts.standingBy} standing by. Nothing needs your input right now.`.trim();
}

function buildSnapshotTranscriptTurns(swarm: SwarmSnapshot): readonly LeadTranscriptTurn[] {
  const userTurn: LeadTranscriptTurn = {
    id: "turn-snap-1",
    role: "user",
    text: `/swarm ${swarm.objective}`,
  };

  if (!swarm.hasPlan) {
    const counts = selectCounts(swarm);
    const intro =
      counts.live === 0
        ? "Starting a swarm for this objective. Inspecting `migrations/` and `internal/billing/` to divide the work into groups and assignments before adding members."
        : `Working on this objective with ${counts.live} live ${counts.live === 1 ? "member" : "members"}. No plan has been recorded yet.`;
    return [userTurn, { id: "turn-snap-2", role: "agent", text: intro }];
  }

  const groupLines = swarm.groups.map(group => {
    const groupAssignments = swarm.assignments.filter(a => a.groupId === group.id);
    const done = groupAssignments.filter(a => a.state === "finished").length;
    const owners = [...new Set(groupAssignments.map(a => a.memberName))].slice(0, 3);
    const ownerText = owners.map(name => `\`${name}\``).join(", ");
    return `- **${group.title}** (${done} of ${groupAssignments.length} finished): ${ownerText}.`;
  });

  const summary = buildSnapshotStatusParagraph(swarm);
  const bodyParts = [
    `Started swarm **${swarm.title}** across ${swarm.groups.length} ${swarm.groups.length === 1 ? "group" : "groups"}:`,
    "",
    ...groupLines,
    "",
    summary,
  ];
  return [userTurn, { id: "turn-snap-2", role: "agent", text: bodyParts.join("\n") }];
}

function DefaultLeadTranscript({
  swarm,
  turns,
  placeholder,
  above,
}: {
  swarm: SwarmSnapshot;
  turns?: readonly LeadTranscriptTurn[];
  placeholder?: string;
  above?: ReactNode;
}) {
  const resolved = turns ?? buildSnapshotTranscriptTurns(swarm);
  return (
    <>
      <TranscriptColumn>
        {resolved.map(turn =>
          turn.role === "user" ? (
            <UserTurn key={turn.id}>{turn.text}</UserTurn>
          ) : (
            <AgentTurn key={turn.id}>{turn.text}</AgentTurn>
          )
        )}
        {swarm.state === "open" ? <WorkingLine who="Lead" /> : null}
      </TranscriptColumn>
      <DraftComposer
        above={above}
        placeholder={placeholder ?? "Message session or type / for commands…"}
      />
    </>
  );
}

export function SwarmWindow({
  swarm,
  panelTitle = "Swarm",
  panelIcon = Network,
  panelOpen: controlledOpen,
  onPanelOpenChange,
  panelSize = "default",
  panelMinSizePx = 420,
  panelMaxSize = "75%",
  drawerFallback = false,
  panelMode = "auto",
  secondToggle,
  toggleUnhealthyReason,
  sideChatsCount = 0,
  railPreset = "folded",
  railClosed = false,
  railWidth = 264,
  transcript,
  transcriptTurns,
  composerPlaceholder,
  composerAbove,
  topbar,
  overlay,
  panel,
}: SwarmWindowProps) {
  const shellRef = useRef<HTMLDivElement>(null);
  const windowBodyRef = useRef<HTMLDivElement>(null);
  const compactMenubar = useContainerNarrow(shellRef, SHELL_COMPACT_MENUBAR_PX);
  const narrowWindow = useContainerNarrow(windowBodyRef, 900);
  const [innerPanelOpen, setInnerPanelOpen] = useState(controlledOpen ?? true);
  const [railOpen, setRailOpen] = useState(!railClosed);

  const panelOpen = controlledOpen ?? innerPanelOpen;
  const setPanelOpen = (next: boolean) => {
    setInnerPanelOpen(next);
    onPanelOpenChange?.(next);
  };

  const showRail = railOpen && !narrowWindow;
  const counts = selectCounts(swarm);
  const tabs: readonly DraftTab[] = [
    {
      id: "lead",
      title: swarm.title,
      glyph: <Network aria-hidden="true" className="size-3.5 text-muted-foreground" />,
      pending: counts.needsOperator,
    },
    { id: "pr", title: "Topbar PR chip (web slice)" },
  ];

  const mergedTopbar: TopbarSlotValue = {
    ...topbar,
    actions: (
      <>
        {topbar?.actions}
        <SessionPanelToggle onToggle={() => undefined} open={false} panel="review" />
        <SessionPanelToggle
          {...SIDE_CHAT_PANEL_TOGGLE}
          attention={false}
          count={sideChatsCount}
          onToggle={() => undefined}
          open={false}
          shortcut="⌘⌥S"
        />
        <PanelToggle
          attention={counts.needsOperator > 0}
          count={counts.needsOperator}
          icon={panelIcon}
          name={panelTitle}
          onToggle={() => setPanelOpen(!panelOpen)}
          open={panelOpen}
          shortcut="⌘⌥P"
          testId="swarm-panel-toggle"
          unhealthyReason={toggleUnhealthyReason}
        />
        {secondToggle ? (
          <PanelToggle
            attention={Boolean(secondToggle.attention)}
            count={secondToggle.count ?? 0}
            icon={secondToggle.icon}
            name={secondToggle.name}
            onToggle={() => secondToggle.onToggle?.()}
            open={Boolean(secondToggle.open)}
            shortcut={secondToggle.shortcut}
            testId="second-panel-toggle"
            unhealthyReason={secondToggle.unhealthyReason}
          />
        ) : null}
        <SessionPanelToggle
          onToggle={() => setRailOpen(prev => !prev)}
          open={showRail}
          panel="sidebar"
        />
        <SessionPanelToggle onToggle={() => undefined} open={false} panel="inspector" />
      </>
    ),
  };

  return (
    <div className="h-dvh w-full overflow-hidden" ref={shellRef}>
      <DraftShell
        activeTabId="lead"
        app="sessions"
        className={cn("h-full", compactMenubar && SWARM_COMPACT_MENUBAR_CLASS)}
        glyph={<MessageSquare />}
        leading={
          <WorkspaceBadge identity={{ kind: "project", name: "compozy" }} variant="chrome" />
        }
        notifications={counts.needsOperator}
        overlay={overlay}
        scope="compozy"
        sessionBadge={counts.needsOperator}
        tabs={tabs}
        title={swarm.title}
        topbar={mergedTopbar}
      >
        <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden" ref={windowBodyRef}>
          {showRail ? <SwarmRail preset={railPreset} swarm={swarm} width={railWidth} /> : null}
          <div
            className={
              showRail
                ? "flex min-h-0 min-w-0 flex-1 overflow-hidden border-l border-line"
                : "flex min-h-0 min-w-0 flex-1 overflow-hidden"
            }
          >
            <RightRegion
              drawerFallback={drawerFallback}
              maxSize={panelMaxSize}
              minSizePx={panelMinSizePx}
              narrowWindow={narrowWindow}
              onPanelOpenChange={setPanelOpen}
              panel={panel}
              panelMode={panelMode}
              panelOpen={panelOpen}
              panelSize={panelSize}
              panelTitle={panelTitle}
            >
              {transcript ?? (
                <DefaultLeadTranscript
                  above={composerAbove}
                  placeholder={composerPlaceholder}
                  swarm={swarm}
                  turns={transcriptTurns}
                />
              )}
            </RightRegion>
          </div>
        </div>
      </DraftShell>
    </div>
  );
}
