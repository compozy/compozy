/** From one catalog row to its session on the map. */
import {
  interactionBlocksAgent,
  PERMISSION_INTERACTION_KIND,
  pendingInteractions,
  permissionDecisionOptions,
  QUESTION_INTERACTION_KIND,
  questionSteps,
} from "@compozy/client-core";
import type { PendingInteraction, SessionAgentLabelOf } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as dashboard from "@compozy/i18n/messages/dashboard";
import * as cards from "@compozy/i18n/messages/transcript_cards";

import {
  getSessionDisplayTitle,
  humanizeToolId,
  pendingCredentialCount,
  pendingInteractionReason,
  resolveRegisteredToolName,
  sessionBadgeSignal,
  toSessionBadge,
} from "@/systems/session";
import type { SessionBadgeToken, SessionPayload } from "@/systems/session";
import { sessionWaitingOn } from "@/systems/session/board";
import { sessionListParentId } from "@/systems/session/board-drawer";
import { terminalRejectOnceLabel } from "@/systems/terminal";

import type { FleetChoice, FleetInteraction, FleetSession, FleetSessionState } from "../contract";
import { fleetSessionKey } from "./fleet-keys";
import {
  agentAsksOwner,
  agentBodyOf,
  agentHasFailures,
  agentLookOf,
  alwaysOnOf,
  isPausedAgent,
} from "./snapshot-agents";
import type { AgentFacts, SnapshotClock } from "./snapshot-agents";
import type { FleetSessionRow, StartedBy } from "./snapshot-input";
import { speciesOf } from "./species";

/** More choices than this do not fit on a card. */
const MOST_CHOICES = 3;
/** Only the browser can answer this question. */
const BROWSER_SIGN_IN_TOOL = "compozy__browser_request_login";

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

/** Both decisions for one time, or none. The session offers a decision that also counts later. */
function approvalChoices({ decisions }: PendingInteraction, locale: Locale): FleetChoice[] {
  const offered = permissionDecisionOptions({ supportedDecisions: decisions });
  if (!offered.includes("allow-once") || !offered.includes("reject-once")) return [];
  return [
    { id: "allow-once", label: cards.transcript_cards_allow_once({}, { locale }) },
    { id: "reject-once", label: terminalRejectOnceLabel(locale) },
  ];
}

/** The choices of one single-choice question. The id of a choice is its index. */
function questionChoices(ask: PendingInteraction): FleetChoice[] {
  if (ask.tool_id === BROWSER_SIGN_IN_TOOL) return [];
  const [step, ...others] = questionSteps(ask);
  if (!step || others.length > 0 || step.multiple) return [];
  const isCut = (ask.questions?.[0]?.truncated_choices ?? 0) > 0;
  if (isCut || step.choices.length > MOST_CHOICES) return [];
  return step.choices.map(({ index, label }) => ({ id: String(index), label }));
}

function interactionOf(row: SessionPayload, locale: Locale): FleetInteraction | undefined {
  const ask = askOf(row);
  if (!ask) return undefined;
  const isApproval = ask.kind === PERMISSION_INTERACTION_KIND;
  if (!isApproval && ask.kind !== QUESTION_INTERACTION_KIND) return undefined;
  const choices = isApproval ? approvalChoices(ask, locale) : questionChoices(ask);
  return {
    id: ask.interaction_id,
    kind: isApproval ? "approval" : "question",
    ...(choices.length > 0 ? { choices } : {}),
    waitingSince: ask.created_at,
  };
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
  row: FleetSessionRow,
  agent: AgentFacts | null,
  place: RowPlace,
  clock: SnapshotClock
): FleetSession {
  const { computerId, online, projects, agentLabelOf } = place;
  const { locale } = clock;
  const state = stateOf(row, agent, online);
  const provider = providerOf(row) || (agent?.instance?.provider ?? "");
  const asks = state === "needs_you";
  const question = asks ? pendingInteractionReason(row, locale) : null;
  const interaction = asks ? interactionOf(row, locale) : undefined;
  const look = agent?.instance?.resolved_appearance;
  return {
    id: fleetSessionKey(computerId, row.id),
    title: agent?.instance?.label || getSessionDisplayTitle(row, agentLabelOf, locale),
    computerId,
    ...parentOf(row, row.started_by, place),
    project: projectOf(row, projects),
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
  };
}
