import { useState } from "react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { AgentCreateHostProvider } from "@/systems/agent";
import type {
  SessionLifecycleActionHandlers,
  SessionListViewModel,
  SessionPayload,
} from "@/systems/session";
import { agentInstanceFixture, seedAgentInstanceMock } from "@/systems/agent/mocks";
import { sessionListViewFixture } from "@/systems/session/mocks";
import type { WorkspacePayload } from "@/systems/workspace";

import { CmdPaletteRegistryProvider } from "../../contexts/cmd-palette-registry-context";
import { OsShellContext } from "../../contexts/os-shell-context";
import { cmdPaletteStoryRegistry } from "../../mocks/cmd-palette-fixtures";
import type { OsAttentionModel } from "../../hooks/use-os-attention";
import { DesktopMenubar } from "../desktop-menubar";
import { OsSessionsModal } from "../sessions-modal";
import { createStoryShell } from "./_shell-fixture";
import { buildDeskItems, DesktopShell } from "./_desktop";
import { sessionPermissionDefaults } from "@/systems/session/mocks/fixtures";

function session(
  id: string,
  name: string,
  agentName: string,
  badge: SessionPayload["badge"]
): SessionPayload {
  return {
    board_column: "done",
    pull_request: null,
    pull_request_lookup: null,
    supervision: null,
    profile_id: "00000000000000000000000000",
    profile_name: "default",
    scope: "workspace",
    ...sessionPermissionDefaults,
    effective_workspace_access: "",
    id,
    name,
    agent_name: agentName,
    runtime: {
      status: "ready",
      transition: "initial_bind",
      effective: { provider: "codex" },
      selection_revision: 0,
    },
    workspace_id: "workspace-compozy",
    workspace_path: "/workspace/compozy",
    state: badge === "stopped" || badge === "failed" ? "stopped" : "active",
    badge,
    attachable: true,
    archived_at: null,
    available_commands: [],
    pending_interactions: [],
    created_at: "2026-07-20T12:00:00Z",
    updated_at: "2026-07-20T12:01:00Z",
  };
}

const CATALOG: SessionPayload[] = [
  session("session-1", "Checkout flow polish", "webgen", "running"),
  session("session-2", "Marketplace empty states", "webgen", "waiting-for-auth"),
  session("session-3", "Dashboard spacing audit", "webgen", "idle"),
  session("session-4", "Competitor pricing scan", "research", "running"),
  session("session-5", "ACP spec digest", "research", "failed"),
  session("session-6", "Nightly dependency sweep", "infra", "stopped"),
  session("session-7", "Provider contract review", "infra", "idle"),
];

const SESSION_ACTIONS: SessionLifecycleActionHandlers = {
  pendingAction: null,
  pendingSessionIds: [],
  onArchive: fn(),
  onDelete: fn(),
  onRename: fn(),
  onStop: fn(),
  onUnarchive: fn(),
};

const SESSION_LIST_VIEW: SessionListViewModel = sessionListViewFixture({
  sort: "last_activity",
  setSort: fn(),
  setShelf: fn(),
  ownerOf: () => ({ id: "00000000000000000000000000", name: "default", archived: false }),
});

const WORKSPACE: WorkspacePayload = {
  id: "workspace-compozy",
  name: "compozy",
  root_dir: "/workspace/compozy",
  add_dirs: [],
  created_at: "2026-07-20T12:00:00Z",
  updated_at: "2026-07-20T12:00:00Z",
};

const ATTENTION_STORY_NOW = Date.now();
const ATTENTION_STORY_MINUTE = 60_000;

const ATTENTION: OsAttentionModel = {
  badges: { sessions: 1, loops: 2 },
  notificationCount: 3,
  onAcknowledge: fn(),
  notificationSnapshot: "story-snapshot",
  sections: {
    needsYou: [
      {
        kind: "session",
        notificationId: "story-session-occurrence",
        id: "session-2",
        title: "Marketplace empty states",
        agentName: "webgen",
        workspaceId: "workspace-1",
        workspaceLabel: "compozy",
        badge: "waiting-for-input",
        reason: "Which empty state copy should ship?",
        changedAt: "2026-07-20T12:04:00Z",
        muted: false,
        stale: false,
      },
      {
        kind: "retired-hook",
        notificationId: "story-retired-hook-occurrence",
        id: "retired_task_pre_claim_hook",
        title: "Safety hook retired: task.run.pre_claim",
        workspaceId: "",
        workspaceLabel: "User",
        reason:
          "1 retired task.run.pre_claim safety hook no longer runs. Migrate to loop.execution.pre_claim.",
        occurredAt: new Date(ATTENTION_STORY_NOW - 9 * ATTENTION_STORY_MINUTE).toISOString(),
        stale: false,
      },
      {
        kind: "loop-request",
        id: "workspace-compozy:looprun-release:confirm-rollout:0",
        title: "confirm-rollout",
        workspaceId: "workspace-compozy",
        workspaceLabel: "compozy",
        runId: "looprun-release",
        loopName: "release-train",
        nodeId: "confirm-rollout",
        itemIndex: 0,
        requestKind: "ask",
        openedAt: new Date(ATTENTION_STORY_NOW - 12 * ATTENTION_STORY_MINUTE).toISOString(),
        stale: false,
      },
      {
        kind: "loop-request",
        id: "workspace-compozy:looprun-release:apply-migration:0",
        title: "apply-migration",
        workspaceId: "workspace-compozy",
        workspaceLabel: "compozy",
        runId: "looprun-release",
        loopName: "release-train",
        nodeId: "apply-migration",
        itemIndex: 0,
        requestKind: "review",
        openedAt: new Date(ATTENTION_STORY_NOW - 6 * ATTENTION_STORY_MINUTE).toISOString(),
        expiresAt: new Date(ATTENTION_STORY_NOW + 4 * ATTENTION_STORY_MINUTE).toISOString(),
        stale: false,
      },
      {
        kind: "loop-node",
        id: "waiting",
        title: "Loop nodes waiting on you",
        state: "waiting",
      },
      {
        kind: "loop-node",
        id: "attention",
        title: "Loop nodes needing attention",
        state: "attention",
      },
    ],
    finished: [
      {
        kind: "session",
        id: "session-9",
        title: "Release notes draft",
        agentName: "gemini",
        workspaceId: "workspace-2",
        workspaceLabel: "infra",
        badge: "done",
        reason: "done",
        changedAt: "2026-07-20T11:38:00Z",
        muted: false,
        stale: false,
      },
    ],
  },
  sessions: CATALOG,
  attentionSessionsDisconnected: false,
  sessionsDisconnected: false,
  loopRequestsDisconnected: false,
  loading: false,
};

function SessionsModalFixture() {
  const [shell] = useState(() => createStoryShell());
  const dockItems = buildDeskItems({
    open: ["sessions"],
    badges: { sessions: 1, loops: 1 },
  });
  return (
    <OsShellContext.Provider value={shell}>
      <DesktopShell dockItems={dockItems}>
        <OsSessionsModal
          open
          onOpenChange={fn()}
          sessions={CATALOG}
          disconnected={false}
          view={SESSION_LIST_VIEW}
          sessionActions={SESSION_ACTIONS}
          onNewSession={fn()}
        />
      </DesktopShell>
    </OsShellContext.Provider>
  );
}

function BellFixture() {
  const [shell] = useState(() => createStoryShell());
  return (
    <OsShellContext.Provider value={shell}>
      <CmdPaletteRegistryProvider registry={cmdPaletteStoryRegistry}>
        <AgentCreateHostProvider openDialog={fn()} openForDuplicate={fn()}>
          <DesktopShell
            menubar={false}
            dockItems={buildDeskItems({ badges: { sessions: 1, loops: 1 } })}
          >
            <DesktopMenubar
              workspaces={[WORKSPACE]}
              activeWorkspace={WORKSPACE}
              onSelectWorkspace={fn()}
              onAddWorkspace={fn()}
              onRunCommand={fn()}
              activeOverlay="bell"
              onOverlayOpenChange={fn()}
              attention={ATTENTION}
              update={{ state: "hidden" }}
            />
          </DesktopShell>
        </AgentCreateHostProvider>
      </CmdPaletteRegistryProvider>
    </OsShellContext.Provider>
  );
}

const meta: Meta<typeof OsSessionsModal> = {
  title: "systems/os/components/AttentionSurfaces",
  component: OsSessionsModal,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Production attention surfaces: the session-catalog modal, focus-only menubar bell, and projection-backed dock badges.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Modal workspace view with the runtime's raw status vocabulary. */
export const SessionsWorkspace: Story = {
  args: {
    open: true,
    onOpenChange: fn(),
    sessions: CATALOG,
    disconnected: false,
    onNewSession: fn(),
    sessionActions: SESSION_ACTIONS,
  },
  render: () => <SessionsModalFixture />,
};

export const BellPopulated: Story = {
  args: {
    open: true,
    onOpenChange: fn(),
    sessions: CATALOG,
    disconnected: false,
    onNewSession: fn(),
    sessionActions: SESSION_ACTIONS,
  },
  render: () => <BellFixture />,
};

const WAITING_SCRIPT = {
  status: "pending_first_poll",
  failure_streak: 0,
  last_item_count: 0,
  awaiting_approval: true,
};

/**
 * #1258: scripts that wait for approval group above Needs you, from never-checked and paused
 * placements alike, and add to the bell's count.
 */
export const BellScriptsToApprove: Story = {
  args: BellPopulated.args,
  beforeEach: () => {
    seedAgentInstanceMock([
      agentInstanceFixture({
        id: "ainst-merge-train",
        agent_name: "merge-train",
        label: "Merge Train",
        sources: [
          {
            ...WAITING_SCRIPT,
            id: "merges",
            script: "merge-candidates",
            script_sha256: "sha256:7f3a91c0",
          },
        ],
      }),
      agentInstanceFixture({
        id: "ainst-supervisor",
        agent_name: "session-supervisor",
        label: "Session Supervisor",
        state: "paused",
        pause_reason: "manual",
        sources: [
          {
            ...WAITING_SCRIPT,
            id: "stalled",
            script: "stalled-sessions",
            script_sha256: "sha256:9c2e14ab",
          },
        ],
      }),
    ]);
  },
  render: () => <BellFixture />,
};

/** Projection-backed badges: sessions remains exact, while a large Loop count caps at 9+. */
export const DockBadges: Story = {
  args: {
    open: true,
    onOpenChange: fn(),
    sessions: CATALOG,
    disconnected: false,
    onNewSession: fn(),
    sessionActions: SESSION_ACTIONS,
  },
  render: () => (
    <DesktopShell
      dockItems={buildDeskItems({
        badges: { sessions: 1, loops: 12 },
      })}
      deskHint
    />
  ),
};
