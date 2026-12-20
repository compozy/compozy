import { useLocale } from "@compozy/i18n/react";
import { ListChecks, MessageSquare } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { cn, type TopbarSlotValue } from "@compozy/ui";

import { SessionPanelToggle } from "@/systems/session/components/session-panel-toggle";
import { sideChatPanelToggle } from "@/systems/session/lib/session-side";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import { DraftShell, type DraftTab } from "../always-on-agents-shared/draft-shell";
import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
  WorkingLine,
} from "../always-on-agents-shared/transcript";
import { buildConductorTranscriptTurns } from "./fixtures/sessions";
import { selectSpecCounts } from "./fixtures/snapshots";
import { useSpecWindowChrome } from "./hooks/use-spec-window-chrome";
import type { SpecCycleSnapshot } from "./model";
import { RightRegion, type PanelFormMode, type PanelSizePreset } from "./right-region";
import { SpecRail } from "./spec-rail";

const COMPACT_MENUBAR_CLASS = [
  "[&_[data-slot=os-menubar-safe-area]]:gap-1.5",
  "[&_[data-slot=os-menubar-menus]]:hidden",
  "[&_[data-slot=os-menubar-identity]+span]:hidden",
  "[&_[data-slot=os-menubar-logo]]:shrink-0",
  "[&_[data-slot=os-menubar-workspace]]:shrink-0",
  "[&_[data-slot=os-menubar-workspace]]:whitespace-nowrap",
  "[&_[data-slot=os-menubar-tray]]:shrink-0",
].join(" ");

const NOOP = () => undefined;

export interface SpecWindowProps {
  snapshot: SpecCycleSnapshot;
  panelOpen?: boolean;
  onPanelOpenChange?: (open: boolean) => void;
  panelSize?: PanelSizePreset;
  panelMode?: PanelFormMode;
  railExpanded?: boolean;
  railClosed?: boolean;
  unhealthyReason?: string;
  topbar?: TopbarSlotValue;
  overlay?: ReactNode;
  panel: ReactNode;
}

function ConductorTranscript({ snapshot }: { snapshot: SpecCycleSnapshot }) {
  const turns = buildConductorTranscriptTurns(snapshot);
  const waitingOnOperator = snapshot.attention.some(item => item.status !== "answered");
  const working =
    !waitingOnOperator &&
    (snapshot.state === "running" ||
      snapshot.state === "authoring" ||
      snapshot.state === "review" ||
      snapshot.state === "delivering");

  return (
    <>
      <TranscriptColumn>
        {turns.map(turn =>
          turn.role === "user" ? (
            <UserTurn key={turn.id}>{turn.text}</UserTurn>
          ) : (
            <AgentTurn key={turn.id}>{turn.text}</AgentTurn>
          )
        )}
        {working ? <WorkingLine who="Conductor" /> : null}
      </TranscriptColumn>
      <DraftComposer placeholder="Message conductor or type / for commands…" />
    </>
  );
}

/**
 * Full CompozyOS session window around the Spec Cycle panel:
 * `DraftShell`, `SpecRail`, conductor transcript + `DraftComposer`, real `SessionPanelToggle`
 * head controls, `RightRegion` (45% docked / <900 px drawer), and `overlay`.
 */
export function SpecWindow({
  snapshot,
  panelOpen: controlledOpen,
  onPanelOpenChange,
  panelSize = "default",
  panelMode = "auto",
  railExpanded = false,
  railClosed = false,
  unhealthyReason,
  topbar,
  overlay,
  panel,
}: SpecWindowProps) {
  const locale = useLocale();
  const {
    shellRef,
    windowBodyRef,
    compactMenubar,
    narrowWindow,
    panelOpen,
    setPanelOpen,
    toggleRail,
    showRail,
  } = useSpecWindowChrome({ controlledOpen, onPanelOpenChange, railClosed });
  const counts = selectSpecCounts(snapshot);

  const tabs: readonly DraftTab[] = [
    {
      id: "conductor",
      title: snapshot.title,
      glyph: <ListChecks aria-hidden="true" className="size-3.5 text-muted-foreground" />,
      pending: counts.openAttention,
    },
    { id: "sibling", title: "Fix billing webhook retry jitter" },
  ];

  const mergedTopbar: TopbarSlotValue = {
    ...topbar,
    actions: (
      <>
        {topbar?.actions}
        <SessionPanelToggle onToggle={NOOP} open={false} panel="review" />
        <SessionPanelToggle
          {...sideChatPanelToggle(locale)}
          attention={false}
          count={0}
          onToggle={NOOP}
          open={false}
          shortcut="⌘⌥S"
        />
        <SessionPanelToggle
          attention={counts.openAttention > 0}
          count={counts.openAttention}
          icon="list-checks"
          name="Spec Cycle"
          onToggle={() => setPanelOpen(!panelOpen)}
          open={panelOpen}
          shortcut="⌘⌥P"
          testId="spec-cycle-panel-toggle"
          unhealthyReason={unhealthyReason}
        />
        <SessionPanelToggle onToggle={toggleRail} open={showRail} panel="sidebar" />
        <SessionPanelToggle onToggle={NOOP} open={false} panel="inspector" />
      </>
    ),
  };

  return (
    <div className="h-dvh w-full overflow-hidden" ref={shellRef}>
      <DraftShell
        activeTabId="conductor"
        app="sessions"
        className={cn("h-full", compactMenubar && COMPACT_MENUBAR_CLASS)}
        glyph={<MessageSquare />}
        leading={
          <WorkspaceBadge identity={{ kind: "project", name: "compozy" }} variant="chrome" />
        }
        notifications={counts.openAttention}
        overlay={overlay}
        scope="compozy"
        sessionBadge={counts.openAttention}
        tabs={tabs}
        title={snapshot.title}
        topbar={mergedTopbar}
      >
        <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden" ref={windowBodyRef}>
          {showRail ? (
            <SpecRail defaultExpanded={railExpanded} snapshot={snapshot} width={264} />
          ) : null}
          <div
            className={cn(
              "flex min-h-0 min-w-0 flex-1 overflow-hidden",
              showRail && "border-l border-line"
            )}
          >
            <RightRegion
              narrowWindow={narrowWindow}
              onPanelOpenChange={setPanelOpen}
              panel={panel}
              panelMode={panelMode}
              panelOpen={panelOpen}
              panelSize={panelSize}
              panelTitle="Spec Cycle"
            >
              <ConductorTranscript snapshot={snapshot} />
            </RightRegion>
          </div>
        </div>
      </DraftShell>
    </div>
  );
}
