import type { components } from "@compozy/client";
import type { AgentAppearance } from "@compozy/client-core/identity";
import type { OperationQuery, OperationRequestBody, OperationResponse } from "@/lib/api-contract";

export type AgentsResponse = OperationResponse<"listAgents", 200>;
export type AgentPayload = AgentsResponse["agents"][number];
export type AgentResponse = OperationResponse<"getAgent", 200>;
export type CreateAgentParams = OperationRequestBody<"createAgent">;
export type UpdateAgentParams = OperationRequestBody<"updateAgent">;
export type DuplicateAgentParams = OperationRequestBody<"duplicateAgent">;
export type DeleteAgentResponse = OperationResponse<"deleteAgent", 200>;
export type AgentMCPServer = NonNullable<AgentPayload["mcp_servers"]>[number];
export type AgentCatalogResponse = OperationResponse<"listAgentCatalog", 200>;
export type AgentCatalogItem = AgentCatalogResponse["agents"][number];
export type AgentGroupedCatalogItem = NonNullable<AgentCatalogResponse["items"]>[number];
/** A catalog item with its row's session metrics; `group=agent` returns them side by side. */
export type AgentTeamItem = AgentGroupedCatalogItem & { sessions?: AgentCatalogItem["sessions"] };
export type AgentCatalogFilter = OperationQuery<"listAgentCatalog">;
export type AgentCatalogStableFilter = Omit<AgentCatalogFilter, "cursor" | "workspace">;
export type AgentAggregateFilter = OperationQuery<"listAgentsAggregate">;
/** The agents and always-on mains a device may read with only the sessions permission. */
export type SessionAgentChoices = OperationResponse<"listSessionAgentChoices", 200>;
/** Which session is an always-on agent's current main, without the rest of the instance. */
export type SessionAgentMain = SessionAgentChoices["instances"][number];

/** The authored-file view that owns a mutation, captured when the user acts. */
export interface AgentAuthoredMutationVariables<TParams> {
  name: string;
  cacheWorkspace: string | null;
  profile: string;
  params: TParams;
}

export type AgentSoulPayload = OperationResponse<"getAgentDefinitionSoul", 200>;
export type PutAgentSoulParams = OperationRequestBody<"putAgentSoul">;
export type DeleteAgentSoulParams = OperationRequestBody<"deleteAgentSoul">;
export type ValidateAgentSoulParams = OperationRequestBody<"validateAgentDefinitionSoul">;
export type ValidateAgentSoulResponse = OperationResponse<"validateAgentDefinitionSoul", 200>;
export type AgentSoulHistoryResponse = OperationResponse<"listAgentSoulHistory", 200>;
export type RollbackAgentSoulParams = OperationRequestBody<"rollbackAgentSoul">;
export type PutAgentSoulResponse = OperationResponse<"putAgentSoul", 200>;
export type RollbackAgentSoulResponse = OperationResponse<"rollbackAgentSoul", 200>;
export type DeleteAgentSoulResponse = OperationResponse<"deleteAgentSoul", 200>;

export type AgentHeartbeatPayload = OperationResponse<"getAgentHeartbeat", 200>;
export type PutAgentHeartbeatParams = OperationRequestBody<"putAgentHeartbeat">;
export type DeleteAgentHeartbeatParams = OperationRequestBody<"deleteAgentHeartbeat">;
export type ValidateAgentHeartbeatParams = OperationRequestBody<"validateAgentHeartbeat">;
export type ValidateAgentHeartbeatResponse = OperationResponse<"validateAgentHeartbeat", 200>;
export type AgentHeartbeatHistoryResponse = OperationResponse<"listAgentHeartbeatHistory", 200>;
export type RollbackAgentHeartbeatParams = OperationRequestBody<"rollbackAgentHeartbeat">;
export type PutAgentHeartbeatResponse = OperationResponse<"putAgentHeartbeat", 200>;
export type RollbackAgentHeartbeatResponse = OperationResponse<"rollbackAgentHeartbeat", 200>;
export type DeleteAgentHeartbeatResponse = OperationResponse<"deleteAgentHeartbeat", 200>;
export type AgentHeartbeatStatusPayload = OperationResponse<"getAgentHeartbeatStatus", 200>;
export type WakeAgentHeartbeatParams = OperationRequestBody<"wakeAgentHeartbeat">;
export type WakeAgentHeartbeatResponse = OperationResponse<"wakeAgentHeartbeat", 200>;
/** The kinds and scripts an agent's check-ins can read, with the daemon's limits. */
export type AgentHeartbeatSourceCatalog = OperationResponse<"getAgentHeartbeatSources", 200>;
/** The script and hash an approval recorded. */
export type AgentHeartbeatScriptApproval = OperationResponse<"approveAgentHeartbeatScript", 200>;
/** One `context.sources` entry as HEARTBEAT.md declares it. */
export type AgentHeartbeatSourceDecl = NonNullable<
  AgentHeartbeatPayload["frontmatter"]["context"]["sources"]
>[number];

export type AgentMemoryDocument = OperationResponse<"getAgentMemory", 200>;
export type AgentMemoryEntry = NonNullable<AgentMemoryDocument["entries"]>[number];
export type AgentMemorySource = NonNullable<AgentMemoryEntry["sources"]>[number];
export type AgentMemoryBudget = AgentMemoryDocument["budget"];
export type PutAgentMemoryParams = OperationRequestBody<"putAgentMemory">;
export type AddAgentMemoryParams = OperationRequestBody<"addAgentMemory">;
export type ReplaceAgentMemoryParams = OperationRequestBody<"replaceAgentMemory">;
export type RemoveAgentMemoryParams = OperationRequestBody<"removeAgentMemory">;
export type RemoveAgentMemoryResponse = OperationResponse<"removeAgentMemory", 200>;
export type SearchAgentMemoryParams = OperationRequestBody<"searchAgentMemory">;
export type SearchAgentMemoryResponse = OperationResponse<"searchAgentMemory", 200>;
export type ValidateAgentMemoryParams = OperationRequestBody<"validateAgentMemory">;
export type ValidateAgentMemoryResponse = OperationResponse<"validateAgentMemory", 200>;
export type AgentMemoryHistoryResponse = OperationResponse<"listAgentMemoryHistory", 200>;
export type AgentMemoryChange = OperationResponse<"listAgentMemoryChanges", 200>["changes"][number];
export type RollbackAgentMemoryParams = OperationRequestBody<"rollbackAgentMemory">;

/** The stored or resolved identity block of `_dx.md`. */
export type AgentAppearancePayload = AgentAppearance;

export type AgentInstanceState = "starting" | "active" | "paused";
export type AgentInstanceActivity = "idle" | "working" | "waiting" | "failed" | "unknown";
export type AgentInstancePauseReason =
  | ""
  | "manual"
  | "agent"
  | "fatigue"
  | "unattended"
  | "daily_budget"
  | "daily_budget_recovery"
  | "definition_not_always_on"
  | "definition_missing"
  | "moving"
  | "arriving";

type AgentInstanceMoveFields = OperationResponse<"listAgentInstances", 200>["instances"][number];

/** One move of an always-on agent between two computers, or the plan for it. */
export type AgentMove = OperationResponse<"getAgentInstanceMove", 200>;
export type AgentMoveRequest = OperationRequestBody<"startAgentInstanceMove">;
export type AgentMoveEndpoint = AgentMove["source"];
export type AgentMoveItem = AgentMove["blockers"][number];
export type AgentMovePeriodUsage = NonNullable<AgentMove["usage"]>["day"];

/**
 * `_dx.md` Instances. Hand-typed until the instance routes land in the OpenAPI document; then this
 * becomes an `OperationResponse` alias and the adapter moves onto `apiClient`.
 */
export interface AgentInstancePayload {
  id: string;
  agent_name: string;
  label: string;
  /** Empty until the main session or the definition names one. */
  provider: string;
  resolved_appearance: AgentAppearancePayload;
  profile_id: string;
  /** The profile selector id routes need. Not on the wire: the read that fetched the row sets it. */
  profile_name: string;
  /** Empty for a Global instance. */
  workspace_id: string;
  /** A display name; `@user` is Global. */
  scope: string;
  state: AgentInstanceState;
  activity: AgentInstanceActivity;
  now: string;
  needs_attention: boolean;
  attention_dismissible?: OperationResponse<
    "listAgentInstances",
    200
  >["instances"][number]["attention_dismissible"];
  pause_reason: AgentInstancePauseReason;
  /** Absent from a daemon that cannot move agents between computers. */
  owner_generation?: AgentInstanceMoveFields["owner_generation"];
  /** The last move of the agent that this computer knows. */
  move_id?: AgentInstanceMoveFields["move_id"];
  /** Where the agent is now, when it moved away from this computer. */
  moved_to_computer_id?: AgentInstanceMoveFields["moved_to_computer_id"];
  moved_to_computer_name?: AgentInstanceMoveFields["moved_to_computer_name"];
  /** Empty until the main session exists. */
  main_session_id: string;
  auto_memory_enabled?: OperationResponse<
    "listAgentInstances",
    200
  >["instances"][number]["auto_memory_enabled"];
  checks_enabled: boolean;
  follow_ups_enabled?: OperationResponse<
    "listAgentInstances",
    200
  >["instances"][number]["follow_ups_enabled"];
  /** Operator-only: approve this place's eligible skill lessons without review (3 per UTC day). */
  skill_auto_approve?: boolean;
  monthly_budget?: OperationResponse<
    "listAgentInstances",
    200
  >["instances"][number]["monthly_budget"];
  global_monthly_budget?: OperationResponse<
    "listAgentInstances",
    200
  >["instances"][number]["global_monthly_budget"];
  /** The Swarm that the agent leads; absent without an open one. */
  team?: OperationResponse<"listAgentInstances", 200>["instances"][number]["team"];
  daily_budget?: { tokens?: number; usd?: number };
  daily_budget_usage?: {
    day: string;
    tokens: number;
    known_usd: string;
    has_unpriced_usage: boolean;
  };
  /** Empty until the first check. */
  last_wake_at: string;
  /** Empty when no check is scheduled. */
  next_wake_at: string;
  next_wake?: OperationResponse<"listAgentInstances", 200>["instances"][number]["next_wake"];
  quiet_streak: number;
  failure_streak: number;
  /** Failed checks in a row that pause it: `agents.heartbeat.fatigue_limit`. */
  fatigue_limit: number;
  /** Non-human steps since you last engaged; the brake pauses at `unattended_turn_limit`. */
  unattended_turns?: number;
  /** `agents.always_on.unattended_turn_limit`; 0 disables the brake. */
  unattended_turn_limit?: number;
  /** Non-human input held while paused, delivered on resume. */
  held_wakes?: number;
  /** `none`, `approved` or `unapproved`: whether its check-in changes have your approval. */
  authority_status?: string;
  /** How each declared check-in source last went; absent from daemons without sources. */
  sources?: AgentInstanceSourceStatus[];
  /** Remediation hint when the agent's provider cannot run lightweight triage checks. */
  triage_remediation?: TriageRemediation | null;
  created_at: string;
  updated_at: string;
}

export type AgentInstanceWirePayload = Omit<AgentInstancePayload, "profile_name">;

export interface AgentInstancesResponse {
  instances: AgentInstanceWirePayload[];
  next_cursor: string;
  /** `agents.always_on.max_active_instances`. */
  max_active_instances: number;
  /** Instances of this profile holding a slot. */
  active_count: number;
}

export interface CreateAgentInstanceParams {
  agent: string;
  /** A workspace id, or `@user` for Global. */
  workspace: string;
}

/** Persisted audit and dry-run projections share the generated transport contract. */
export type AgentInstanceCheckInsResponse = OperationResponse<"listAgentInstanceCheckIns", 200>;
export type AgentInstanceCheckIn = AgentInstanceCheckInsResponse["check_ins"][number];
export type AgentInstanceCheckResponse = OperationResponse<"checkAgentInstance", 200>;
export type AgentInstanceCheckDigestItem = NonNullable<
  AgentInstanceCheckResponse["digest"]
>[number];

export type AgentInstanceSourceStatus = OperationResponse<
  "listAgentInstances",
  200
>["instances"][number]["sources"][number];
/** What a check's read of one source returned. */
export type AgentInstanceSourceOutcome = NonNullable<AgentInstanceCheckResponse["sources"]>[number];

export type RequiredReadSpec = NonNullable<
  OperationRequestBody<"checkAgentInstance">["required_reads"]
>[number];
export type AgentInstanceCheckMode = NonNullable<
  OperationRequestBody<"checkAgentInstance">["mode"]
>;
export type AgentInstanceCheckParams = OperationRequestBody<"checkAgentInstance">;
export type AgentInstanceOccurrence = OperationResponse<"getAgentInstanceOccurrence", 200>;
export type ReadEvidence = AgentInstanceOccurrence["read_evidence"][number];
export type UnsatisfiedRead = AgentInstanceOccurrence["unsatisfied_reads"][number];
export type PreviewProposal = AgentInstanceOccurrence["preview_proposals"][number];
export type CheckSummary = NonNullable<AgentInstanceOccurrence["preview_summary"]>;
export type AgentInstanceReadStatus = NonNullable<AgentInstanceOccurrence["read_status"]>;
export type TriageRemediation = NonNullable<
  OperationResponse<"listAgentInstances", 200>["instances"][number]["triage_remediation"]
>;
export type AgentInstanceProposalDisposition = OperationResponse<
  "dismissAgentInstanceProposal",
  200
>["disposition"];

export type DraftAgentInstructionsParams = OperationRequestBody<"draftAgentInstructions">;
export type DraftAgentInstructionsResponse = OperationResponse<"draftAgentInstructions", 200>;

/** One page of what the agent delivered, with the counts of the full list. */
export type AgentDeliveriesResponse = OperationResponse<"listAgentDeliveries", 200>;
export type AgentDelivery = AgentDeliveriesResponse["items"][number];
export type AgentDeliverySource = AgentDelivery["sources"][number];
export interface AgentDeliveriesRead {
  workspace: string | null;
  profile: string;
  kind?: string;
  proof?: string;
  since?: string;
  locale?: string;
  limit: number;
}

/** Agents of other apps on the computer of the daemon. */
export type AgentImportSources = OperationResponse<"listAgentImportSources", 200>;
export type AgentImportSource = AgentImportSources["sources"][number];
export type PlanAgentImportParams = OperationRequestBody<"planAgentImport">;
export type AgentImportPlan = OperationResponse<"planAgentImport", 200>;
export type AgentImportItem = AgentImportPlan["items"][number];
export type ApplyAgentImportParams = OperationRequestBody<"applyAgentImport">;
export type AgentImportResult = OperationResponse<"applyAgentImport", 200>;

export type AgentActivityPayload = OperationResponse<"getAgentActivity", 200>;

export type AgentInstanceReportKind =
  | "proposal"
  | "scheduled_briefing"
  | "failure"
  | "approval_expired"
  | "interrupted"
  | "rotation_failed"
  | "rotation_deferred"
  | "delivery_unchecked"
  | "activity";

export type AgentInstanceReportState = "pending" | "reserved" | "delivered" | "indeterminate";

export type AgentInstanceProposalPick = OperationResponse<"pickAgentInstanceProposal", 200>["pick"];

/** `none`, `picked`, `limit`, `queue_full` or `unapproved`. */
export type AutoAcceptStatus = string;

export interface AgentInstanceReportProposal extends Pick<
  components["schemas"]["AgentInstanceProposal"],
  "action_text" | "fact" | "sources" | "held_until" | "group_key"
> {
  title: string;
  body: string;
  action?: { id: string; title: string; auto_accept: boolean } | null;
  auto_accept_status?: AutoAcceptStatus;
}

/** The newest day first. `today` is absent on a computer from before it gave its own day. */
export type AgentDayCards = OperationResponse<"listAgentInstanceDayCards", 200>;
export type AgentDayCard = AgentDayCards["day_cards"][number];
type AgentDayCardRef = NonNullable<
  OperationResponse<"listAgentInstanceReports", 200>["reports"][number]["day_card_ref"]
>;

type AgentInstanceReportWire = OperationResponse<
  "listAgentInstanceReports",
  200
>["reports"][number];

export interface AgentInstanceReport {
  delivery_state?: string;
  /** What the delivery check found missing, and the next step that it names. */
  gap?: AgentInstanceReportWire["gap"];
  next_action?: AgentInstanceReportWire["next_action"];
  request_id?: string;
  origin_session_id?: string;
  id: string;
  kind: AgentInstanceReportKind;
  state: AgentInstanceReportState;
  created_at: string;
  proposals?: AgentInstanceReportProposal[];
  /** Picks are durable on reports published with this flag; older ones infer from the chat. */
  picks_tracked?: boolean;
  picks?: AgentInstanceProposalPick[];
  /** Durable dismiss/snooze states keyed by 0-based proposal index. */
  dispositions?: AgentInstanceProposalDisposition[];
  /** Informational briefing summary for `scheduled_briefing` reports. */
  summary?: CheckSummary | null;
  /** The check-in's tool calls, counted; rows come from its occurrence. */
  tool_calls?: {
    total: number;
    writes_done: number;
    writes_maybe: number;
    denied: number;
    errors?: number;
  };
  read_status?: AgentInstanceReadStatus;
  read_evidence?: ReadEvidence[];
  unsatisfied_reads?: UnsatisfiedRead[];
  /** The check-in behind the report; absent on reports no check-in wrote. */
  occurrence_id?: string;
  /** Proposed skill review ID on `skill_review:*` proposal reports. */
  skill_review_id?: string;
  reason?: string;
  detail?: string;
  session_id?: string;
  tool?: string;
  /** What the expired request wanted to do; absent on older reports. */
  action?: string;
  /** The command or path the expired request was for. */
  resource?: string;
  expired_by?: string;
  cause?: string;
  since?: string;
  /** The first report of a day keeps the card as it was then. */
  day_card?: AgentDayCard | null;
  /** A later report of the same day points to that card. */
  day_card_ref?: AgentDayCardRef | null;
}

export interface AgentInstanceReportsResponse {
  reports: AgentInstanceReport[];
  next_cursor: string;
}

/** `GET /api/agent-instances/{id}/away`, from `_dx.md`; this route ships with the away reads. */
export interface AgentInstanceAway {
  last_seen_at: string | null;
  quiet_check_ins: number;
  reports: AgentInstanceReport[];
}

/** A skill an always-on agent proposed, with its exact contents (S9). */
export type AgentSkillReviewPayload = OperationResponse<"getAgentSkillReview", 200>["review"];
export type AgentSkillReviewState = "pending" | "approved" | "rejected" | "reverted";
/** The evidence-backed lesson a proposal carries; absent on reviews created before lessons. */
export type AgentSkillLessonPayload = NonNullable<AgentSkillReviewPayload["lesson"]>;

export type AgentActivityBatchRequest = OperationRequestBody<"batchAgentActivity">;
export type AgentActivityBatchPayload = OperationResponse<"batchAgentActivity", 200>;
