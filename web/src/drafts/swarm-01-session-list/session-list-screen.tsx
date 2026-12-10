/**
 * S5 Session list screen: sessions rail is the subject, panel starts closed with its
 * count on the window head toggle. Fold and unfold work interactively on both parent
 * and nested child branches.
 */
import { Network } from "@compozy/ui/icons";
import { useState } from "react";

import type { DraftTab } from "../always-on-agents-shared/draft-shell";
import { LEAD_TRANSCRIPT_TURNS, type LeadTranscriptTurn } from "../swarm-shared/fixtures/sessions";
import { selectCounts } from "../swarm-shared/fixtures/selectors";
import { adaptSwarmToRailProps, swarmPanelSpec } from "../swarm-shared/host/host-example-adapters";
import { ExampleExtensionPanel } from "../swarm-shared/host/host-example-content";
import type { RightRegionActivePanel } from "../swarm-shared/host/host-model";
import { HostSessionWindow } from "../swarm-shared/host/host-session-window";
import {
  DEFAULT_HOST_COMPOSER_PLACEHOLDER,
  DEFAULT_SIBLING_TAB_TITLE,
} from "../swarm-shared/host/host-window-constants";
import type { SwarmSnapshot } from "../swarm-shared/model";
import { SessionKanbanScreen } from "./session-kanban-screen";

export interface SessionListPreset {
  swarm: SwarmSnapshot;
  mode?: "list" | "kanban";
  defaultExpanded?: boolean;
  defaultExpandedChildren?: readonly string[];
  initialSearchQuery?: string;
  initialSessionId?: string;
}

const SIBLING_TRANSCRIPT_TURNS: readonly LeadTranscriptTurn[] = [
  {
    id: "sib-1",
    role: "user",
    text: "Check the PR status chip spacing in the session window head.",
  },
  {
    id: "sib-2",
    role: "agent",
    text: "Updated the PR chip spacing and verified the passing checks state on `feat/session-pr-chip`. Standing by for review.",
  },
];

const NO_PLAN_STARTING_TURNS: readonly LeadTranscriptTurn[] = [
  {
    id: "start-1",
    role: "user",
    text: "/swarm Move invoices and payments to the new ledger tables with no downtime.",
  },
  {
    id: "start-2",
    role: "agent",
    text: "Starting a swarm for the ledger table migration. Inspecting `migrations/` and `internal/billing/` to plan the assignments before adding members.",
  },
];

const VOLUME_TRANSCRIPT_TURNS: readonly LeadTranscriptTurn[] = [
  {
    id: "vol-1",
    role: "user",
    text: "/swarm Move invoices and payments to the new ledger tables with no downtime.",
  },
  {
    id: "vol-2",
    role: "agent",
    text:
      "Swarm **Billing table migration** has 4 live members and 82 retired members:\n\n" +
      "- **Schema**: `invoice-schema-validator-rewrite` is validating ledger foreign keys across all 14 invoice partitions.\n" +
      "- **Rollout**: `webhook-retry-policy-integration` asked for a decision on the cutover retry cap, `customer-portal-invoice-download` is waiting on `invoice-schema-validator-rewrite` to lock `invoice_id`, and `rollout` is standing by for the final traffic shift.",
  },
];

export function SessionListScreen({ preset }: { preset: SessionListPreset }) {
  const [activeRightPanel, setActiveRightPanel] = useState<RightRegionActivePanel>("none");
  const [selectedSessionId, setSelectedSessionId] = useState(
    preset.initialSessionId ?? "sess-sw-lead"
  );

  if (preset.mode === "kanban") {
    return <SessionKanbanScreen swarm={preset.swarm} />;
  }

  const counts = selectCounts(preset.swarm);
  const panelSpec = swarmPanelSpec(preset.swarm);
  const railProps = adaptSwarmToRailProps(preset.swarm, {
    defaultExpanded: preset.defaultExpanded,
    defaultExpandedChildren: preset.defaultExpandedChildren,
    initialSearchQuery: preset.initialSearchQuery,
    currentSessionId: selectedSessionId,
    onSelectSession: setSelectedSessionId,
  });

  const viewingSibling = selectedSessionId !== "sess-sw-lead";
  const turns = viewingSibling
    ? SIBLING_TRANSCRIPT_TURNS
    : preset.swarm.members.length === 0
      ? NO_PLAN_STARTING_TURNS
      : preset.swarm.members.length > 20
        ? VOLUME_TRANSCRIPT_TURNS
        : LEAD_TRANSCRIPT_TURNS;

  const tabs: readonly DraftTab[] | undefined = viewingSibling
    ? [
        {
          id: "active-session",
          title: DEFAULT_SIBLING_TAB_TITLE,
          pending: 0,
        },
        {
          id: "lead-session",
          title: preset.swarm.title,
          glyph: <Network aria-hidden="true" className="size-3.5 text-muted-foreground" />,
          pending: counts.needsOperator,
        },
      ]
    : undefined;

  return (
    <HostSessionWindow
      activeRightPanel={activeRightPanel}
      composerPlaceholder={DEFAULT_HOST_COMPOSER_PLACEHOLDER}
      extensionPanels={viewingSibling ? [] : [panelSpec]}
      notifications={counts.needsOperator}
      onToggleRightPanel={setActiveRightPanel}
      rail={railProps}
      rightPanelNode={
        <ExampleExtensionPanel onClose={() => setActiveRightPanel("none")} swarm={preset.swarm} />
      }
      rightPanelTitle={panelSpec.title}
      sessionBadge={counts.needsOperator}
      sessionIcon={
        viewingSibling ? undefined : (
          <Network aria-hidden="true" className="size-3.5 text-muted-foreground" />
        )
      }
      sessionTitle={viewingSibling ? DEFAULT_SIBLING_TAB_TITLE : preset.swarm.title}
      tabs={tabs}
      transcriptTurns={turns}
      transcriptWorkingLabel={!viewingSibling && preset.swarm.state === "open" ? "Lead" : null}
    />
  );
}
