/** What an always-on agent adds to its session, and the agents that have no session to show. */
import {
  agentAvatarAppearance,
  defaultedAgentAppearance,
  parseAgentAppearance,
} from "@compozy/client-core/identity";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
import { BODIES, bodyForName } from "@compozy/ui/agent-bodies";
import type { BodyLook } from "@compozy/ui/agent-bodies";
import { characterOf } from "@compozy/ui/agent-looks";
import type { AgentLook } from "@compozy/ui/agent-looks";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { agentInstanceAvatarState, agentPauseCopy } from "@/systems/agent";
import type { AgentInstancePayload } from "@/systems/agent";
import { sessionBadgeSignal } from "@/systems/session";
import type { SessionBadgeToken, SessionPayload } from "@/systems/session";

import type { AlwaysOn, FleetSession, FleetSessionState } from "../contract";
import { fleetAgentKey, fleetSessionKey } from "./fleet-keys";
import type { FleetComputerRead, FleetFilter, FleetFilterChoice } from "./snapshot-input";
import { speciesOf } from "./species";

type InstanceSummary = NonNullable<SessionPayload["instance_summary"]>;

/** The agent of a main session: its own read, the summary on the row, or both. */
export interface AgentFacts {
  instanceId: string;
  instance?: AgentInstancePayload;
  summary?: InstanceSummary;
}

export interface SnapshotClock {
  nowMs: number;
  locale: Locale;
}

/** Only the summary on a row can say this. */
const ARCHIVED = "archived";
const PAUSED = "paused";
const CHECK_RUNS = "running";

const text = (value: unknown) => (typeof value === "string" ? value.trim() : "");

function wireObject(value: unknown): Readonly<Record<string, unknown>> {
  return typeof value === "object" && value !== null ? (value as Record<string, unknown>) : {};
}

const withColor = (color: unknown) => (text(color) ? { color: text(color) } : {});

/** The avatar of an agent. A character that this version does not know becomes the generated face. */
export function agentLookOf(appearance: unknown, agentName: string): AgentLook {
  const wire = wireObject(appearance);
  const character = wire.avatar === "character" ? characterOf(text(wire.character)) : undefined;
  if (character) {
    return { avatar: "character", character: character.id, ...withColor(wire.color) };
  }
  const saved = defaultedAgentAppearance(parseAgentAppearance(appearance), agentName);
  return agentAvatarAppearance(saved, agentName);
}

/** The chosen body, or the one that the agent name gives. */
export function agentBodyOf(appearance: unknown, agentName: string): BodyLook {
  const wire = wireObject(wireObject(appearance).body);
  const known = BODIES.find(body => body.id === text(wire.id));
  if (!known) return { body: bodyForName(agentName).id };
  return { body: known.id, ...withColor(wire.color) };
}

/** Clock time, with the weekday when it is another day. */
function clockLabel(iso: string | null | undefined, { nowMs, locale }: SnapshotClock) {
  const at = iso ? new Date(iso) : null;
  if (!at || Number.isNaN(at.getTime())) return "";
  const twoDigits = (value: number) => String(value).padStart(2, "0");
  const clock = `${twoDigits(at.getHours())}:${twoDigits(at.getMinutes())}`;
  if (at.toDateString() === new Date(nowMs).toDateString()) return clock;
  return `${at.toLocaleDateString(locale, { weekday: "short" })} ${clock}`;
}

export function isPausedAgent({ instance, summary }: AgentFacts): boolean {
  return (instance?.state ?? summary?.state) === PAUSED;
}

/** `online` is false when the computer does not answer. Then nobody knows the next check. */
export function alwaysOnOf(
  facts: AgentFacts,
  computerId: string,
  online: boolean,
  clock: SnapshotClock
): AlwaysOn {
  const { instance, summary, instanceId } = facts;
  const agentId = fleetAgentKey(computerId, instanceId);
  if (!online) return { agentId };
  if (isPausedAgent(facts)) {
    const reason = instance ? agentPauseCopy(instance, clock.locale) : "";
    return {
      agentId,
      pausedReason: reason || m.session_status_paused({}, { locale: clock.locale }),
    };
  }
  if (summary?.last_check_status === CHECK_RUNS) return { agentId, checking: true };
  const checks = instance?.checks_enabled ?? summary?.checks_enabled ?? false;
  const nextCheck = checks
    ? clockLabel(instance?.next_wake_at || summary?.next_wake_at, clock)
    : "";
  return { agentId, ...(nextCheck ? { nextCheck } : {}) };
}

/** Proposals and skill reviews wait for the owner, but the badge of the session does not say it. */
export function agentAsksOwner({ summary }: AgentFacts): boolean {
  if (!summary) return false;
  return summary.pending_proposals_count > 0 || summary.pending_skill_reviews_count > 0;
}

export function agentHasFailures({ summary }: AgentFacts): boolean {
  return (summary?.unread_failures_count ?? 0) > 0;
}

/**
 * Finds the agent of each main session on one computer. Each agent has one home, so a second row
 * that names the same agent is a normal session.
 */
export class AgentsOfComputer {
  private readonly byId: ReadonlyMap<string, AgentInstancePayload>;
  private readonly byMain: ReadonlyMap<string, AgentInstancePayload>;
  private readonly claimed = new Set<string>();

  /** The read of the instances gives an archived one only on request, so all of these are live. */
  constructor(instances: readonly AgentInstancePayload[]) {
    this.byId = new Map(instances.map(instance => [instance.id, instance]));
    this.byMain = new Map(
      instances.flatMap(instance =>
        instance.main_session_id ? [[instance.main_session_id, instance] as const] : []
      )
    );
  }

  claim(row: SessionPayload): AgentFacts | null {
    const summary = row.instance_summary ?? undefined;
    const own = this.byMain.get(row.id);
    const named = summary && this.byId.get(summary.instance_id);
    const instanceId = own?.id ?? summary?.instance_id;
    if (!instanceId || this.claimed.has(instanceId)) return null;
    if (!own && (summary?.state === ARCHIVED || named?.main_session_id)) return null;
    this.claimed.add(instanceId);
    return { instanceId, instance: own ?? named, summary };
  }

  /** The agents that no row stands for. */
  rest(): readonly AgentInstancePayload[] {
    return [...this.byId.values()].filter(instance => !this.claimed.has(instance.id));
  }
}

function isChosen(choice: FleetFilterChoice | undefined, value: string): boolean {
  if (!choice) return true;
  return choice.values.includes(value) === (choice.match === "is");
}

/** `hiddenRows`: sessions that a filter of the window leaves out. */
function matches(
  instance: AgentInstancePayload,
  read: FleetComputerRead,
  filter: FleetFilter,
  hiddenRows: ReadonlySet<string>,
  locale: Locale
): boolean {
  const { matchedWorkspaceIds } = read;
  if (matchedWorkspaceIds && !matchedWorkspaceIds.includes(instance.workspace_id)) return false;
  if (filter.profileName !== null && filter.profileName !== instance.profile_name) return false;
  const isLocal = read.computer.id === LOCAL_COMPUTER_ID;
  if (isLocal && !isChosen(filter.projects, instance.workspace_id)) return false;
  if (!isChosen(filter.agents, instance.agent_name)) return false;
  if (filter.sessionsOnly || hiddenRows.has(instance.main_session_id)) return false;
  const search = filter.search.trim().toLocaleLowerCase(locale);
  if (!search) return true;
  // The daemon searched the sessions. An agent whose session did not match stays out.
  if (instance.main_session_id) return false;
  return [instance.label, instance.agent_name].some(name =>
    name.toLocaleLowerCase(locale).includes(search)
  );
}

type InstanceWork = Exclude<ReturnType<typeof agentInstanceAvatarState>, "paused">;

const INSTANCE_WORK: Readonly<
  Record<InstanceWork, { state: FleetSessionState; badge: SessionBadgeToken }>
> = {
  "needs-you": { state: "needs_you", badge: "needs-attention" },
  failed: { state: "failed", badge: "failed" },
  working: { state: "working", badge: "running" },
  starting: { state: "idle", badge: "idle" },
  idle: { state: "idle", badge: "idle" },
  unknown: { state: "idle", badge: "idle" },
};

function instanceWork(instance: AgentInstancePayload) {
  const state = agentInstanceAvatarState(instance);
  return INSTANCE_WORK[state === "paused" ? "idle" : state];
}

/**
 * The homes of agents that have no session in the picture. An agent that has a main session keeps
 * the id of that session, so its children and its messages find it.
 */
export function agentsWithoutRow(
  agents: AgentsOfComputer,
  read: FleetComputerRead,
  online: boolean,
  filter: FleetFilter,
  hiddenRows: ReadonlySet<string>,
  clock: SnapshotClock
): readonly FleetSession[] {
  const computerId = read.computer.id;
  const { locale } = clock;
  const projects = new Map(read.workspaces.map(({ id, name }) => [id, name]));
  return agents.rest().flatMap((instance): FleetSession[] => {
    if (!matches(instance, read, filter, hiddenRows, locale)) return [];
    const facts: AgentFacts = { instanceId: instance.id, instance };
    const work = instanceWork(instance);
    const rests = !online || isPausedAgent(facts);
    const { main_session_id: mainId, agent_name: name, resolved_appearance: look } = instance;
    return [
      {
        id: mainId ? fleetSessionKey(computerId, mainId) : fleetAgentKey(computerId, instance.id),
        title: instance.label || name,
        computerId,
        parentId: null,
        project: projects.get(instance.workspace_id) ?? "",
        agentName: name,
        provider: instance.provider,
        species: speciesOf(instance.provider),
        state: rests ? "asleep" : work.state,
        activity: sessionBadgeSignal(work.badge, null, locale).displayLabel,
        alwaysOn: alwaysOnOf(facts, computerId, online, clock),
        look: agentLookOf(look, name),
        body: agentBodyOf(look, name),
        startedAt: instance.created_at,
      },
    ];
  });
}
