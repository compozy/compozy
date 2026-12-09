/**
 * Pure data adapters translating the shared example extension fixtures into generic
 * host props (`AnnotatedSessionRailProps`, `ExtensionPanelSpec`, and Kanban `SessionPayload`).
 */
import { Activity, Network } from "@compozy/ui/icons";

import type { SessionBoardColumnId } from "@/systems/session/lib/session-board-contract";
import { primarySessionFixture, sessionRuntimeWithModel } from "@/systems/session/mocks/fixtures";
import type { SessionPayload } from "@/systems/session/types";

import { selectCounts, selectLiveMembers } from "../fixtures/selectors";
import {
  buildLeadSessionPayload,
  memberToSessionPayload,
  SIBLING_RAIL_SESSIONS,
} from "../fixtures/sessions";
import { isoAgo, SWARM_NOW_MS } from "../fixtures/time";
import type { SwarmSnapshot } from "../model";
import { alignIsoToWallClock } from "../swarm-time-format";
import type { AnnotatedSessionRailProps } from "./annotated-session-rail";
import type { AnnotatedChildItem, AnnotatedParentSummary, ExtensionPanelSpec } from "./host-model";

export function adaptSwarmToRailProps(
  swarm: SwarmSnapshot,
  options: {
    plainParent?: boolean;
    parentTitleOverride?: string;
    parentBadgeOverride?: SessionPayload["badge"];
    defaultExpanded?: boolean;
    defaultExpandedChildren?: readonly string[];
    initialSearchQuery?: string;
    currentSessionId?: string;
    onSelectSession?: (id: string) => void;
    width?: number;
  } = {}
): Omit<AnnotatedSessionRailProps, "onOpenPanel"> {
  const counts = selectCounts(swarm);
  const liveMembers = selectLiveMembers(swarm.members);
  const idByName = new Map(liveMembers.map(member => [member.name, member.id]));

  const childrenItems: AnnotatedChildItem[] = liveMembers.map(member => {
    const parentName = member.helperOf ?? swarm.title;
    const row = memberToSessionPayload(member, swarm.id, parentName);
    return {
      id: member.id,
      session: row.session,
      displayName: member.name,
      parentItemId: member.helperOf ? idByName.get(member.helperOf) : undefined,
      subtitle: member.assignmentTitle,
      needsYou: member.state === "needs_answer" || member.state === "needs_approval",
      failed: member.state === "failed" || member.state === "stuck",
      working: member.state === "working" || member.state === "starting",
    };
  });

  const leadBadge =
    options.parentBadgeOverride ??
    (counts.membersNeedYou > 0
      ? "waiting-for-input"
      : counts.failed > 0
        ? "failed"
        : swarm.state === "finished"
          ? "done"
          : swarm.state === "paused"
            ? "stopped"
            : "running");

  const leadReferenceMs = swarm.finishedAt ? Date.parse(swarm.finishedAt) : SWARM_NOW_MS;
  const leadTitle = options.parentTitleOverride ?? swarm.title;
  const leadRow = buildLeadSessionPayload(leadTitle, swarm.id, leadBadge, swarm.startedAt);

  const summary: AnnotatedParentSummary = {
    liveCount: counts.live,
    needsYouCount: counts.membersNeedYou,
    failedCount: counts.failed,
    workingCount: counts.working + counts.starting,
    standingByCount: counts.standingBy,
    parentActive: swarm.state === "open",
    archivedCount: counts.retired,
    nounSingular: "member",
    nounPlural: "members",
  };

  return {
    projectName: "compozy",
    parentSession: leadRow.session,
    panelIcon: Network,
    childrenItems,
    summary,
    siblings: SIBLING_RAIL_SESSIONS,
    plainParent: options.plainParent,
    defaultExpanded: options.defaultExpanded,
    defaultExpandedChildren: options.defaultExpandedChildren,
    initialSearchQuery: options.initialSearchQuery,
    currentSessionId: options.currentSessionId ?? leadRow.session.id,
    onSelectSession: options.onSelectSession,
    parentReferenceMs: Number.isFinite(leadReferenceMs) ? leadReferenceMs : SWARM_NOW_MS,
    width: options.width,
  };
}

export function swarmPanelSpec(
  swarm: SwarmSnapshot,
  overrides: Partial<ExtensionPanelSpec> = {}
): ExtensionPanelSpec {
  const counts = selectCounts(swarm);
  return {
    id: "ext.swarm.swarm",
    extensionName: "swarm",
    title: "Swarm",
    icon: Network,
    count: counts.needsOperator,
    attention: counts.needsOperator > 0,
    shortcut: "⌘⌥P",
    ...overrides,
  };
}

export const SECONDARY_EXTENSION_PANEL_SPEC: ExtensionPanelSpec = {
  id: "ext.metrics.trace",
  extensionName: "metrics",
  title: "Trace",
  icon: Activity,
  count: 2,
  attention: false,
};

/**
 * Builds deterministic pinned-timestamp Kanban board sessions showing the parent lead
 * card with its real `children` rollup while annotated children stay hidden (US-018 AC-5).
 */
export function buildHostKanbanSessions(
  swarm: SwarmSnapshot,
  wallNowMs: number
): Record<SessionBoardColumnId, SessionPayload[]> {
  const counts = selectCounts(swarm);
  const parsedFinish = swarm.finishedAt ? Date.parse(swarm.finishedAt) : Number.NaN;
  const leadReferenceMs = Number.isFinite(parsedFinish) ? parsedFinish : SWARM_NOW_MS;
  const align = (iso: string, refMs = SWARM_NOW_MS) => alignIsoToWallClock(iso, wallNowMs, refMs);

  const leadCard: SessionPayload = {
    ...primarySessionFixture,
    id: "sess-sw-lead",
    name: swarm.title,
    agent_name: "claude",
    runtime: sessionRuntimeWithModel("claude"),
    workspace_id: "ws-compozy",
    workspace_path: "/Users/pedronauck/Dev/compozy/compozy",
    state: "active",
    badge: counts.membersNeedYou > 0 ? "waiting-for-input" : "running",
    board_column: counts.membersNeedYou > 0 ? "needs_you" : "working",
    branch: "feat/billing-ledger",
    children: {
      total: counts.live,
      needs_you: counts.membersNeedYou,
      working: counts.working + counts.starting,
      waiting: counts.waiting,
      in_review: 0,
      done: counts.standingBy,
    },
    archived_at: null,
    created_at: align(swarm.startedAt, leadReferenceMs),
    updated_at: align(swarm.startedAt, leadReferenceMs),
    pull_request: {
      provider: "github",
      number: 944,
      url: "https://github.com/compozy/compozy/pull/944",
      state: "open",
      draft: false,
      head_sha: "41557f104a",
      checks: { state: "passing", passed: 14, failed: 0, pending: 0, failed_names: [] },
      review_decision: "review_required",
      mergeable: "mergeable",
      ready_to_merge: false,
    },
    pull_request_lookup: { state: "ok", cause: "", observed_at: align(isoAgo(1)), stale: false },
  };

  return {
    needs_you: counts.membersNeedYou > 0 ? [leadCard] : [],
    working: [
      ...(counts.membersNeedYou === 0 ? [leadCard] : []),
      {
        ...primarySessionFixture,
        id: "sess-sib-pr-chip",
        name: "Topbar PR chip (web slice)",
        agent_name: "claude",
        runtime: sessionRuntimeWithModel("claude"),
        workspace_id: "ws-compozy",
        workspace_path: "/Users/pedronauck/Dev/compozy/compozy",
        state: "active",
        badge: "running",
        board_column: "working",
        branch: "feat/session-pr-chip",
        archived_at: null,
        created_at: align(isoAgo(130)),
        updated_at: align(isoAgo(4)),
        pull_request: null,
        pull_request_lookup: null,
      },
    ],
    waiting: [
      {
        ...primarySessionFixture,
        id: "sess-sib-ci-watch",
        name: "Watch CI on extension manifest PR",
        agent_name: "codex",
        runtime: sessionRuntimeWithModel("codex"),
        workspace_id: "ws-compozy",
        workspace_path: "/Users/pedronauck/Dev/compozy/compozy",
        state: "active",
        badge: "waiting",
        waiting_on: "monitor",
        board_column: "waiting",
        branch: "fix/manifest-errors",
        archived_at: null,
        created_at: align(isoAgo(210)),
        updated_at: align(isoAgo(19)),
        pull_request: null,
        pull_request_lookup: null,
      },
    ],
    in_review: [
      {
        ...primarySessionFixture,
        id: "sess-sib-review",
        name: "Session panel toggle props and order",
        agent_name: "claude",
        runtime: sessionRuntimeWithModel("claude"),
        workspace_id: "ws-compozy",
        workspace_path: "/Users/pedronauck/Dev/compozy/compozy",
        state: "active",
        badge: "done",
        board_column: "in_review",
        branch: "feat/session-panel-toggle",
        archived_at: null,
        created_at: align(isoAgo(320)),
        updated_at: align(isoAgo(42)),
        pull_request: {
          provider: "github",
          number: 951,
          url: "https://github.com/compozy/compozy/pull/951",
          state: "open",
          draft: false,
          head_sha: "7a1d20bc8e",
          checks: { state: "passing", passed: 12, failed: 0, pending: 0, failed_names: [] },
          review_decision: "approved",
          mergeable: "mergeable",
          ready_to_merge: true,
        },
        pull_request_lookup: {
          state: "ok",
          cause: "",
          observed_at: align(isoAgo(5)),
          stale: false,
        },
      },
    ],
    done: [
      {
        ...primarySessionFixture,
        id: "sess-sib-done",
        name: "Verify extension manifest validator errors",
        agent_name: "codex",
        runtime: sessionRuntimeWithModel("codex"),
        workspace_id: "ws-compozy",
        workspace_path: "/Users/pedronauck/Dev/compozy/compozy",
        state: "active",
        badge: "done",
        board_column: "done",
        branch: "fix/validator-codes",
        archived_at: null,
        created_at: align(isoAgo(640)),
        updated_at: align(isoAgo(180)),
        pull_request: null,
        pull_request_lookup: null,
      },
    ],
  };
}
