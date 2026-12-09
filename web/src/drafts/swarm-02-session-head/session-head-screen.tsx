/**
 * S1 & S13 Session head, narrow overflow, slash command list, command palette &
 * shortcuts cheatsheet, and parent tool-restriction transcript notice.
 */
import { Network, ShieldAlert } from "@compozy/ui/icons";
import { useState } from "react";

import { Marker, toast } from "@compozy/ui";

import { LEAD_TRANSCRIPT_TURNS, type LeadTranscriptTurn } from "../swarm-shared/fixtures/sessions";
import { selectCounts } from "../swarm-shared/fixtures/selectors";
import { HostChangesStandIn } from "../swarm-shared/host/host-changes-standin";
import {
  ComposerSlashCommandStandIn,
  type SlashCommandOption,
} from "../swarm-shared/host/host-command-surfaces";
import {
  adaptSwarmToRailProps,
  SECONDARY_EXTENSION_PANEL_SPEC,
  swarmPanelSpec,
} from "../swarm-shared/host/host-example-adapters";
import {
  ExampleExtensionPanel,
  SecondaryExtensionPanel,
} from "../swarm-shared/host/host-example-content";
import type { ExtensionPanelSpec, RightRegionActivePanel } from "../swarm-shared/host/host-model";
import { PaletteAndCheatsheetStandIn } from "../swarm-shared/host/host-palette-cheatsheet";
import {
  DEFAULT_HOST_COMPOSER_PLACEHOLDER,
  HostSessionWindow,
} from "../swarm-shared/host/host-session-window";
import type { SwarmSnapshot } from "../swarm-shared/model";
import { NarrowHeadSplitScreen } from "./narrow-head-split-screen";

export interface SessionHeadPreset {
  swarm: SwarmSnapshot;
  mode:
    | "closed"
    | "closed-count"
    | "closed-attention"
    | "open"
    | "unhealthy"
    | "two-panels"
    | "narrow"
    | "slash-command"
    | "command-palette"
    | "grant-notice";
}

const EXAMPLE_EXTENSION_SLASH: readonly SlashCommandOption[] = [
  {
    token: "/swarm",
    description: "Start a swarm for one objective",
    section: "Extensions",
    origin: "swarm",
    icon: Network,
  },
];

const CALM_TRANSCRIPT_TURNS: readonly LeadTranscriptTurn[] = [
  {
    id: "turn-calm-1",
    role: "user",
    text: "/swarm Move invoices and payments to the new ledger tables with no downtime.",
  },
  {
    id: "turn-calm-2",
    role: "agent",
    text:
      "Started swarm **Billing table migration** and split the work into two groups:\n\n" +
      "- **Schema**: `schema` owns `ledger_entries` migrations and foreign keys, `backfill` runs chunked 2024–2026 verification, and `api` builds dual-read endpoints.\n" +
      "- **Rollout**: `rollout` is applying the staging cutover config, `qa-web` captures invoices and payments views, and `docs` and `metrics` finished their assignments and are standing by.\n\n" +
      "All 7 members are progressing normally. No items need you right now.",
  },
];

const SLASH_PRE_SWARM_TURNS: readonly LeadTranscriptTurn[] = [
  {
    id: "turn-slash-1",
    role: "user",
    text: "We need to move invoices and payments to the new ledger tables with no downtime.",
  },
  {
    id: "turn-slash-2",
    role: "agent",
    text: "I checked `migrations/` and `internal/billing/`. There are 14 invoice partitions plus a dual-read cutover path to coordinate. Ready to plan it here or split the work across a swarm.",
  },
];

const GRANT_NOTICE_TURNS: readonly LeadTranscriptTurn[] = [
  {
    id: "turn-grant-1",
    role: "user",
    text: "/swarm Move invoices and payments to the new ledger tables with no downtime.",
  },
];

function buildPanelsForMode(
  swarm: SwarmSnapshot,
  mode: SessionHeadPreset["mode"]
): readonly ExtensionPanelSpec[] {
  if (mode === "grant-notice" || mode === "slash-command") return [];
  if (mode === "closed") {
    return [swarmPanelSpec(swarm, { count: 0, attention: false })];
  }
  if (mode === "closed-count") {
    return [swarmPanelSpec(swarm, { count: 3, attention: false })];
  }
  if (mode === "unhealthy") {
    return [
      swarmPanelSpec(swarm, {
        count: 0,
        attention: false,
        unhealthyReason: "Extension process is not responding. Last heartbeat 2m ago.",
        defaultTooltipOpen: true,
      }),
    ];
  }
  if (mode === "two-panels" || mode === "narrow") {
    return [swarmPanelSpec(swarm), SECONDARY_EXTENSION_PANEL_SPEC];
  }
  return [swarmPanelSpec(swarm)];
}

export function SessionHeadScreen({ preset }: { preset: SessionHeadPreset }) {
  const [activeRightPanel, setActiveRightPanel] = useState<RightRegionActivePanel>(
    preset.mode === "open" ? "ext.swarm.swarm" : "none"
  );
  const [paletteOpen, setPaletteOpen] = useState(preset.mode === "command-palette");
  const [composerText, setComposerText] = useState<string | null>(
    preset.mode === "slash-command" ? "/" : null
  );

  const panels = buildPanelsForMode(preset.swarm, preset.mode);

  if (preset.mode === "narrow") {
    return <NarrowHeadSplitScreen panels={panels} swarm={preset.swarm} />;
  }

  const isPlainSession = preset.mode === "slash-command" || preset.mode === "grant-notice";
  const sessionTitle =
    preset.mode === "grant-notice"
      ? "Subagent · check billing migrations"
      : preset.mode === "slash-command"
        ? "Billing table migration"
        : preset.swarm.title;

  const counts = selectCounts(preset.swarm);
  const railProps = adaptSwarmToRailProps(preset.swarm, {
    defaultExpanded: false,
    plainParent: isPlainSession,
    parentTitleOverride: isPlainSession ? sessionTitle : undefined,
    parentBadgeOverride: isPlainSession ? "idle" : undefined,
  });
  const activePanelSpec = panels.find(item => item.id === activeRightPanel);

  const rightPanelNode =
    activeRightPanel === "review" ? (
      <HostChangesStandIn onClose={() => setActiveRightPanel("none")} />
    ) : activeRightPanel === SECONDARY_EXTENSION_PANEL_SPEC.id ? (
      <SecondaryExtensionPanel onClose={() => setActiveRightPanel("none")} />
    ) : (
      <ExampleExtensionPanel
        onClose={() => setActiveRightPanel("none")}
        swarm={preset.swarm}
      />
    );

  const handlePaletteCommand = (commandId: string) => {
    setPaletteOpen(false);
    if (commandId === "session.panel.toggle") {
      setActiveRightPanel(prev => (prev === "ext.swarm.swarm" ? "none" : "ext.swarm.swarm"));
      return;
    }
    if (commandId === "session.review.toggle") {
      setActiveRightPanel(prev => (prev === "review" ? "none" : "review"));
      return;
    }
    toast(`Ran command: ${commandId}`);
  };

  const turns =
    preset.mode === "grant-notice"
      ? GRANT_NOTICE_TURNS
      : preset.mode === "slash-command"
        ? SLASH_PRE_SWARM_TURNS
        : preset.mode === "closed" || preset.mode === "closed-count"
          ? CALM_TRANSCRIPT_TURNS
          : LEAD_TRANSCRIPT_TURNS;

  return (
    <HostSessionWindow
      activeRightPanel={activeRightPanel}
      composerAbove={
        preset.mode === "slash-command" && composerText === "/" ? (
          <ComposerSlashCommandStandIn
            extensionCommands={EXAMPLE_EXTENSION_SLASH}
            onSelect={token => {
              setComposerText(`${token} `);
              toast(`Inserted ${token}`);
            }}
            selectedToken="/swarm"
          />
        ) : undefined
      }
      composerPlaceholder={DEFAULT_HOST_COMPOSER_PLACEHOLDER}
      composerValue={
        composerText !== null ? (
          <span className="font-mono text-fg">{composerText}</span>
        ) : undefined
      }
      extensionPanels={panels}
      notifications={isPlainSession ? 0 : counts.needsOperator}
      onToggleRightPanel={setActiveRightPanel}
      onToggleSideChats={() => toast("Side chats toggled")}
      overlay={
        paletteOpen ? (
          <PaletteAndCheatsheetStandIn
            onDismiss={() => setPaletteOpen(false)}
            onRunCommand={handlePaletteCommand}
          />
        ) : undefined
      }
      rail={railProps}
      rightPanelNode={rightPanelNode}
      rightPanelTitle={activeRightPanel === "review" ? "Changes" : (activePanelSpec?.title ?? "Swarm")}
      sessionBadge={isPlainSession ? 0 : counts.needsOperator}
      sessionIcon={
        panels.length > 0 ? (
          <Network aria-hidden="true" className="size-3.5 text-muted-foreground" />
        ) : undefined
      }
      sessionTitle={sessionTitle}
      sideChatsCount={preset.mode === "two-panels" ? 2 : 0}
      transcriptNotice={
        preset.mode === "grant-notice" ? (
          <Marker
            data-testid="host-grant-restriction-notice"
            icon={<ShieldAlert aria-hidden="true" />}
            tone="warning"
          >
            This session&rsquo;s tools are restricted by its parent. /swarm is not available here.
          </Marker>
        ) : undefined
      }
      transcriptTurns={turns}
      transcriptWorkingLabel={isPlainSession ? null : "Lead"}
    />
  );
}
