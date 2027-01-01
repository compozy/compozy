/** From one catalog row to its session on the map. */
import {
  interactionBlocksAgent,
  PERMISSION_INTERACTION_KIND,
  pendingInteractions,
} from "@compozy/client-core";
import type { PendingInteraction, SessionAgentLabelOf } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as dashboard from "@compozy/i18n/messages/dashboard";

import {
  getSessionDisplayTitle,
  humanizeToolId,
  pendingCredentialCount,
  pendingInteractionReason,
  resolveRegisteredToolName,
  sessionBadgeSignal,
  sessionSignal,
  toSessionBadge,
} from "@/systems/session";
import type { SessionBadgeToken, SessionPayload } from "@/systems/session";
import { sessionAsks } from "@/systems/session/asks";
import { sessionWaitingOn } from "@/systems/session/board";
import { sessionListParentId } from "@/systems/session/board-drawer";

import type { FleetInteraction, FleetSession, FleetSessionState } from "../contract";
import { cardInteraction } from "./card-interaction";
import { fleetSessionKey } from "./fleet-keys";
import { isLiveState } from "./rooms";
import {
  agentAsksOwner,
  agentBodyOf,
  agentHasFailures,
  agentLookOf,
  alwaysOnOf,
  isPausedAgent,
} from "./snapshot-agents";
import type { AgentFacts, SnapshotClock } from "./snapshot-agents";
import type { StartedBy } from "./snapshot-input";
import { speciesOf } from "./species";

const STATE_OF_BADGE: Readonly<Record<SessionBadgeToken, FleetSessionState>> = {
  "needs-attention": "needs_you",
  "waiting-for-auth": "needs_you",
  "waiting-for-input": "needs_you",
  failed: "failed",
  hung: "failed",
  unhealthy: "failed",
  running: "working",
  waiting: "waiting",
  done: "done",
  stopped: "done",
  idle: "idle",
  unknown: "idle",
};

/** The words for a state that does not come from the badge of the row. */
const BADGE_OF: Readonly<Partial<Record<FleetSessionState, SessionBadgeToken>>> = {
  needs_you: "needs-attention",
  failed: "failed",
  idle: "idle",
};

/** A session without work keeps its own place on the map for this time. */
const RECENT_MS = 10 * 60_000;

/** What one place gives to all its rows. */
export interface RowPlace {
  computerId: string;
  online: boolean;
  /** Workspace names by id. */
  projects: ReadonlyMap<string, string>;
  /** Gives the id that the web uses for a computer of a record. */
  computerOf: (recordId: string | undefined) => string;
  agentLabelOf?: SessionAgentLabelOf;
}

function providerOf({ runtime }: SessionPayload): string {
  const { effective, selected, last_known: last } = runtime;
  return [effective, selected, last].map(route => route?.provider?.trim()).find(Boolean) ?? "";
}

/** The label belongs to the agents of this computer. Another computer gives only the name. */
function agentNameOf(
  name: string,
  agentLabelOf: SessionAgentLabelOf | undefined
): Pick<FleetSession, "agentName"> {
  const agentName = agentLabelOf?.(name)?.trim() || name.trim();
  return agentName ? { agentName } : {};
}

function projectOf(row: SessionPayload, projects: ReadonlyMap<string, string>): string {
  // A session without a workspace belongs to the owner, not to a project.
  if (!row.workspace_id) return "";
  const folder = row.workspace_path?.split(/[\\/]/u).filter(Boolean).at(-1);
  return projects.get(row.workspace_id) ?? folder ?? "";
}

/** The ask that `pendingInteractionReason` quotes. A password approval has no answer here. */
function askOf(row: SessionPayload): PendingInteraction | null {
  const rows = pendingInteractions(row).filter(interactionBlocksAgent);
  const permission = rows.find(ask => ask.kind === PERMISSION_INTERACTION_KIND);
  if (permission) return permission;
  return pendingCredentialCount(row) > 0 ? null : (rows.at(-1) ?? null);
}

/** The choices are the ones that every compact surface offers for this ask. */
function interactionOf(row: SessionPayload, locale: Locale): FleetInteraction | undefined {
  const shown = askOf(row);
  const ask = sessionAsks(row, undefined, locale).find(({ id }) => id === shown?.interaction_id);
  return ask && cardInteraction(ask);
}

function hasAsk(row: SessionPayload): boolean {
  return pendingCredentialCount(row) > 0 || askOf(row) !== null;
}

function stateOf(
  row: SessionPayload,
  agent: AgentFacts | null,
  online: boolean
): FleetSessionState {
  if (!online) return "asleep";
  const state = STATE_OF_BADGE[toSessionBadge(row.badge)];
  if (!agent) return state;
  // A paused agent can still hold a question. The reason of its pause says the rest.
  if (isPausedAgent(agent)) return hasAsk(row) ? "needs_you" : "asleep";
  if (hasAsk(row) || agentAsksOwner(agent)) return "needs_you";
  if (agentHasFailures(agent)) return "failed";
  // Its home stays, so a finished turn is a rest.
  return state === "done" ? "idle" : state;
}

/** The time of the last work of a session that does nothing now. */
function lastWorkAt(row: SessionPayload): string {
  // The daemon stamps the change to `done`. A later change of the row is not work.
  if (toSessionBadge(row.badge) === "done") return row.attention_changed_at ?? row.updated_at;
  // An open session gives its process back after a long rest, and that changes the row too.
  const released = row.state === "active" && row.runtime.status === "unbound";
  return released ? row.created_at : row.updated_at;
}

/** True when the work keeps its place without a state that says so. */
function isRecent(row: SessionPayload, online: boolean, nowMs: number): boolean {
  if (!online) return isLiveState(STATE_OF_BADGE[toSessionBadge(row.badge)]);
  return nowMs - Date.parse(lastWorkAt(row)) < RECENT_MS;
}

function activityOf(row: SessionPayload, state: FleetSessionState, locale: Locale): string {
  const badge = toSessionBadge(row.badge);
  if (badge === "running" && state !== "needs_you" && state !== "failed") {
    const tool = row.activity?.current_tool?.trim();
    return tool
      ? dashboard.dashboard_running_current_tool(
          { current_tool: humanizeToolId(resolveRegisteredToolName(tool)) },
          { locale }
        )
      : dashboard.dashboard_working_on_the_current_turn({}, { locale });
  }
  const failure = state === "failed" ? row.failure?.summary?.trim() : "";
  if (failure) return failure;
  // The state of an agent can come from its reviews or its checks, and not from the badge.
  const said = STATE_OF_BADGE[badge] === state || state === "asleep" ? badge : BADGE_OF[state];
  if (said === badge) return sessionSignal(row, locale).displayLabel;
  return sessionBadgeSignal(said ?? badge, sessionWaitingOn(row), locale).displayLabel;
}

function parentOf(
  row: SessionPayload,
  started: StartedBy | null | undefined,
  { computerId, computerOf }: RowPlace
): Pick<FleetSession, "parentId" | "parentHidden"> {
  const here = sessionListParentId(row);
  if (here) return { parentId: fleetSessionKey(computerId, here) };
  if (started?.hidden) return { parentId: null, parentHidden: true };
  if (started?.kind === "device") return { parentId: null };
  if (!started?.session_id) return { parentId: null };
  const owner = started.computer_id ? computerOf(started.computer_id) : computerId;
  return { parentId: fleetSessionKey(owner, started.session_id) };
}

export function fleetSessionOf(
  row: SessionPayload,
  agent: AgentFacts | null,
  place: RowPlace,
  clock: SnapshotClock
): FleetSession {
  const { computerId, online, projects, agentLabelOf } = place;
  const { locale, nowMs } = clock;
  const state = stateOf(row, agent, online);
  const provider = providerOf(row) || (agent?.instance?.provider ?? "");
  const asks = state === "needs_you";
  const question = asks ? pendingInteractionReason(row, locale) : null;
  const interaction = asks ? interactionOf(row, locale) : undefined;
  const look = agent?.instance?.resolved_appearance;
  // An agent has its home at rest, and a live state needs no other reason.
  const recent = !agent && !isLiveState(state) && isRecent(row, online, nowMs);
  return {
    id: fleetSessionKey(computerId, row.id),
    title: agent?.instance?.label || getSessionDisplayTitle(row, agentLabelOf, locale),
    computerId,
    ...parentOf(row, row.started_by, place),
    project: projectOf(row, projects),
    ...agentNameOf(row.agent_name, agentLabelOf),
    provider,
    species: speciesOf(provider),
    state,
    activity: activityOf(row, state, locale),
    ...(question ? { question } : {}),
    ...(interaction ? { interaction } : {}),
    ...(agent
      ? {
          alwaysOn: alwaysOnOf(agent, computerId, online, clock),
          look: agentLookOf(look, row.agent_name),
          body: agentBodyOf(look, row.agent_name),
        }
      : {}),
    startedAt: row.created_at,
    ...(recent ? { recent } : {}),
  };
}
