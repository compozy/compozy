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
import { HostSessionWindow } from "../swarm-shared/host/host-session-window";
import { DEFAULT_HOST_COMPOSER_PLACEHOLDER } from "../swarm-shared/host/host-window-constants";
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

type SessionHeadMode = SessionHeadPreset["mode"];

/** Slash-command and grant-notice presets show a plain session before any swarm starts. */
function isPlainSessionMode(mode: SessionHeadMode): boolean {
  return mode === "slash-command" || mode === "grant-notice";
}

function sessionTitleFor(mode: SessionHeadMode, swarm: SwarmSnapshot): string {
  if (mode === "grant-notice") return "Subagent · check billing migrations";
  if (mode === "slash-command") return "Billing table migration";
  return swarm.title;
}

function turnsForMode(mode: SessionHeadMode): readonly LeadTranscriptTurn[] {
  if (mode === "grant-notice") return GRANT_NOTICE_TURNS;
  if (mode === "slash-command") return SLASH_PRE_SWARM_TURNS;
  if (mode === "closed" || mode === "closed-count") return CALM_TRANSCRIPT_TURNS;
  return LEAD_TRANSCRIPT_TURNS;
}

function railPropsFor(swarm: SwarmSnapshot, mode: SessionHeadMode) {
  const isPlainSession = isPlainSessionMode(mode);
  return adaptSwarmToRailProps(swarm, {
    defaultExpanded: false,
    plainParent: isPlainSession,
    parentTitleOverride: isPlainSession ? sessionTitleFor(mode, swarm) : undefined,
    parentBadgeOverride: isPlainSession ? "idle" : undefined,
  });
}

/** Review shows "Changes"; extension panels show their own title. */
function rightPanelTitleFor(
  activeRightPanel: RightRegionActivePanel,
  panels: readonly ExtensionPanelSpec[]
): string {
  if (activeRightPanel === "review") return "Changes";
  return panels.find(item => item.id === activeRightPanel)?.title ?? "Swarm";
}

/** Palette commands that toggle a right-region panel; other commands only show a toast. */
const PALETTE_PANEL_COMMANDS: Readonly<Record<string, RightRegionActivePanel>> = {
  "session.panel.toggle": "ext.swarm.swarm",
  "session.review.toggle": "review",
};

function RightPanelContent({
  activeRightPanel,
  swarm,
  onClose,
}: {
  activeRightPanel: RightRegionActivePanel;
  swarm: SwarmSnapshot;
  onClose: () => void;
}) {
  if (activeRightPanel === "review") return <HostChangesStandIn onClose={onClose} />;
  if (activeRightPanel === SECONDARY_EXTENSION_PANEL_SPEC.id) {
    return <SecondaryExtensionPanel onClose={onClose} />;
  }
  return <ExampleExtensionPanel onClose={onClose} swarm={swarm} />;
}

function GrantRestrictionNotice({ mode }: { mode: SessionHeadMode }) {
  if (mode !== "grant-notice") return null;
  return (
    <Marker
      data-testid="host-grant-restriction-notice"
      icon={<ShieldAlert aria-hidden="true" />}
      tone="warning"
    >
      This session&rsquo;s tools are restricted by its parent. /swarm is not available here.
    </Marker>
  );
}

/** Wide session window for every preset except `narrow`. */
function SessionHeadWindow({
  preset,
  panels,
}: {
  preset: SessionHeadPreset;
  panels: readonly ExtensionPanelSpec[];
}) {
  const { mode, swarm } = preset;
  const [activeRightPanel, setActiveRightPanel] = useState<RightRegionActivePanel>(
    mode === "open" ? "ext.swarm.swarm" : "none"
  );
  const [paletteOpen, setPaletteOpen] = useState(mode === "command-palette");
  const [composerText, setComposerText] = useState<string | null>(
    mode === "slash-command" ? "/" : null
  );

  const isPlainSession = isPlainSessionMode(mode);
  const sessionTitle = sessionTitleFor(mode, swarm);
  const badgeCount = isPlainSession ? 0 : selectCounts(swarm).needsOperator;
  const closeRightPanel = () => setActiveRightPanel("none");

  const handlePaletteCommand = (commandId: string) => {
    setPaletteOpen(false);
    const panel = PALETTE_PANEL_COMMANDS[commandId];
    if (panel) {
      setActiveRightPanel(prev => (prev === panel ? "none" : panel));
      return;
    }
    toast.message(`Ran command: ${commandId}`);
  };

  const showSlashList = mode === "slash-command" && composerText === "/";

  return (
    <HostSessionWindow
      activeRightPanel={activeRightPanel}
      composerAbove={
        showSlashList ? (
          <ComposerSlashCommandStandIn
            extensionCommands={EXAMPLE_EXTENSION_SLASH}
            onSelect={token => {
              setComposerText(`${token} `);
              toast.message(`Inserted ${token}`);
            }}
            selectedToken="/swarm"
          />
        ) : undefined
      }
      composerPlaceholder={DEFAULT_HOST_COMPOSER_PLACEHOLDER}
      composerValue={
        composerText === null ? undefined : (
          <span className="font-mono text-fg">{composerText}</span>
        )
      }
      extensionPanels={panels}
      notifications={badgeCount}
      onToggleRightPanel={setActiveRightPanel}
      onToggleSideChats={() => toast.message("Side chats toggled")}
      overlay={
        paletteOpen ? (
          <PaletteAndCheatsheetStandIn
            onDismiss={() => setPaletteOpen(false)}
            onRunCommand={handlePaletteCommand}
          />
        ) : undefined
      }
      rail={railPropsFor(swarm, mode)}
      rightPanelNode={
        <RightPanelContent
          activeRightPanel={activeRightPanel}
          onClose={closeRightPanel}
          swarm={swarm}
        />
      }
      rightPanelTitle={rightPanelTitleFor(activeRightPanel, panels)}
      sessionBadge={badgeCount}
      sessionIcon={
        panels.length > 0 ? (
          <Network aria-hidden="true" className="size-3.5 text-muted-foreground" />
        ) : undefined
      }
      sessionTitle={sessionTitle}
      sideChatsCount={mode === "two-panels" ? 2 : 0}
      transcriptNotice={<GrantRestrictionNotice mode={mode} />}
      transcriptTurns={turnsForMode(mode)}
      transcriptWorkingLabel={isPlainSession ? null : "Lead"}
    />
  );
}

export function SessionHeadScreen({ preset }: { preset: SessionHeadPreset }) {
  const panels = buildPanelsForMode(preset.swarm, preset.mode);
  if (preset.mode === "narrow") {
    return <NarrowHeadSplitScreen panels={panels} swarm={preset.swarm} />;
  }
  return <SessionHeadWindow panels={panels} preset={preset} />;
}
