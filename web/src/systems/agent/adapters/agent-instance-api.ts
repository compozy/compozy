import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { apiBaseUrl, clientID, computerApiPath, daemonFetch } from "@/lib/api-client";
import type { ComputerId } from "@/lib/computer-scope";

import type {
  AgentActivityPayload,
  AgentActivityBatchRequest,
  AgentActivityBatchPayload,
  AgentInstanceAway,
  AgentInstanceCheckInsResponse,
  AgentInstanceCheckResponse,
  AgentInstanceOccurrence,
  AgentInstancePayload,
  AgentInstanceProposalPick,
  AgentInstanceReport,
  AgentInstanceReportsResponse,
  AgentInstanceReportState,
  AgentInstancesResponse,
  AgentInstanceWirePayload,
  CreateAgentInstanceParams,
  DraftAgentInstructionsParams,
  DraftAgentInstructionsResponse,
} from "../types";

const LIST_PAGE_LIMIT = 100;

/** A failed instance call with the daemon's stable code, e.g. `agent_instance_limit`. */
export class AgentInstanceApiError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(message: string, status: number, code = "") {
    super(message);
    this.name = "AgentInstanceApiError";
    this.status = status;
    this.code = code;
  }
}

interface RequestOptions {
  method?: "GET" | "POST" | "PATCH" | "DELETE";
  body?: unknown;
  signal?: AbortSignal;
  fallback: string;
  computerId?: ComputerId;
}

/** No route answers yet. A page says so plainly; it never shows made-up data in its place. */
export function isAgentInstanceRouteMissing(error: unknown) {
  return error instanceof AgentInstanceApiError && [404, 405, 501].includes(error.status);
}

async function failure(response: Response, fallback: string) {
  const body = (await response.json().catch(() => null)) as {
    code?: string;
    message?: string;
    error?: string;
  } | null;
  return new AgentInstanceApiError(
    body?.message ?? body?.error ?? `${fallback}: ${response.status}`,
    response.status,
    body?.code
  );
}

/**
 * These routes aren't in the generated client yet, so the path and body types come from
 * `../types`. Same headers and base as `apiClient`.
 */
async function request<T>(path: string, options: RequestOptions): Promise<T> {
  const { method = "GET", body, signal, fallback, computerId } = options;
  const response = await daemonFetch(new URL(computerApiPath(computerId, path), apiBaseUrl), {
    method,
    signal,
    headers: {
      "X-Compozy-Client-ID": clientID,
      ...(body === undefined ? {} : { "Content-Type": "application/json" }),
    },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
  if (!response.ok) throw await failure(response, fallback);
  if (response.status === 204) return undefined as T;
  return (await response.json()) as T;
}

/** Which instance a route acts on, and the profile that owns it: id routes refuse any other. */
export type AgentInstanceRef = Pick<AgentInstancePayload, "id" | "profile_name">;

/** The instances a view can see, with each read profile's own slots. */
export interface AgentInstancesRead {
  instances: AgentInstancePayload[];
  capacity: Readonly<Record<string, AgentInstanceCapacityCount>>;
  /** Profiles whose read failed: their instances are unknown, not absent. */
  unreadProfiles?: readonly string[];
}

export interface AgentInstanceCapacityCount {
  limit: number;
  active: number;
}

function owned(instance: AgentInstanceWirePayload, profile_name: string) {
  return { ...instance, profile_name };
}

async function fetchProfileInstances(
  profile: string,
  signal?: AbortSignal,
  computerId?: ComputerId
) {
  const instances: AgentInstancePayload[] = [];
  let cursor = "";
  let page: AgentInstancesResponse;
  do {
    const query = new URLSearchParams({
      all_workspaces: "true",
      limit: String(LIST_PAGE_LIMIT),
      profile,
    });
    if (cursor) query.set("cursor", cursor);
    page = await request<AgentInstancesResponse>(`/api/agent-instances?${query}`, {
      signal,
      fallback: m.agent_failed_to_fetch_always_on_agents({}, { locale: getLocale() }),
      computerId,
    });
    instances.push(...page.instances.map(instance => owned(instance, profile)));
    cursor = page.next_cursor;
  } while (cursor);
  return {
    profile,
    instances,
    capacity: { limit: page.max_active_instances, active: page.active_count },
  };
}

/**
 * One read per profile: the list route serves a single profile, so a profile's slots stay its own
 * and the aggregate is every profile's read. One unavailable profile doesn't hide the others.
 */
export async function fetchAgentInstances(
  profiles: readonly string[],
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<AgentInstancesRead> {
  const settled = await Promise.allSettled(
    profiles.map(profile => fetchProfileInstances(profile, signal, computerId))
  );
  const reads = settled.flatMap(result => (result.status === "fulfilled" ? [result.value] : []));
  if (reads.length === 0 && settled[0]?.status === "rejected") throw settled[0].reason;
  const unreadProfiles = profiles.filter(
    (_profile, index) => settled[index]?.status === "rejected"
  );
  return {
    instances: reads.flatMap(read => read.instances),
    capacity: Object.fromEntries(reads.map(read => [read.profile, read.capacity])),
    ...(unreadProfiles.length > 0 ? { unreadProfiles } : {}),
  };
}

function instancePath(
  { id, profile_name }: AgentInstanceRef,
  suffix = "",
  params: Record<string, string> = {}
) {
  const query = new URLSearchParams({ ...params, profile: profile_name });
  return `/api/agent-instances/${encodeURIComponent(id)}${suffix}?${query}`;
}

async function instanceAction(
  path: string,
  profile: string,
  fallback: string,
  body?: unknown,
  computerId?: ComputerId
): Promise<AgentInstancePayload> {
  const { instance } = await request<{ instance: AgentInstanceWirePayload }>(path, {
    method: "POST",
    body,
    fallback,
    computerId,
  });
  return owned(instance, profile);
}

export function createAgentInstance(params: CreateAgentInstanceParams, profile: string) {
  const query = new URLSearchParams({ profile });
  return instanceAction(
    `/api/agent-instances?${query}`,
    profile,
    m.agent_failed_to_start_this_agent({}, { locale: getLocale() }),
    params
  );
}

export function pauseAgentInstance(ref: AgentInstanceRef, computerId?: ComputerId) {
  return instanceAction(
    instancePath(ref, "/pause"),
    ref.profile_name,
    m.agent_failed_to_pause_this_agent({}, { locale: getLocale() }),
    undefined,
    computerId
  );
}

export function resumeAgentInstance(ref: AgentInstanceRef, computerId?: ComputerId) {
  return instanceAction(
    instancePath(ref, "/resume"),
    ref.profile_name,
    m.agent_failed_to_resume_this_agent({}, { locale: getLocale() }),
    undefined,
    computerId
  );
}

export function ensureAgentInstanceMain(ref: AgentInstanceRef, computerId?: ComputerId) {
  return instanceAction(
    instancePath(ref, "/ensure-main"),
    ref.profile_name,
    m.agent_failed_to_open_this_agent({}, { locale: getLocale() }),
    undefined,
    computerId
  );
}

export async function archiveAgentInstance(
  ref: AgentInstanceRef,
  computerId?: ComputerId
): Promise<void> {
  await request<void>(instancePath(ref), {
    method: "DELETE",
    fallback: m.agent_failed_to_archive_this_agent({}, { locale: getLocale() }),
    computerId,
  });
}

export function unarchiveAgentInstance(ref: AgentInstanceRef, computerId?: ComputerId) {
  return instanceAction(
    instancePath(ref, "/unarchive"),
    ref.profile_name,
    m.agent_failed_to_restore_this_agent({}, { locale: getLocale() }),
    undefined,
    computerId
  );
}

export async function setAgentInstanceChecks(ref: AgentInstanceRef, checksEnabled: boolean) {
  const { instance } = await request<{ instance: AgentInstanceWirePayload }>(instancePath(ref), {
    method: "PATCH",
    body: { checks_enabled: checksEnabled },
    fallback: m.agent_failed_to_change_heartbeat({}, { locale: getLocale() }),
  });
  return owned(instance, ref.profile_name);
}

/** One field per PATCH: sends the full `{ tokens, usd }` pair so unchanged caps stay intact. */
export async function setAgentInstanceDailyBudget(
  ref: AgentInstanceRef,
  dailyBudget: { tokens?: number | null; usd?: number | null }
) {
  const { instance } = await request<{ instance: AgentInstanceWirePayload }>(instancePath(ref), {
    method: "PATCH",
    body: { daily_budget: dailyBudget },
    fallback: m.agent_failed_to_update_daily_budget({}, { locale: getLocale() }),
  });
  return owned(instance, ref.profile_name);
}

/** One field per PATCH: never batched with checks or the daily budget. */
export async function setAgentInstanceSkillAutoApprove(ref: AgentInstanceRef, enabled: boolean) {
  const { instance } = await request<{ instance: AgentInstanceWirePayload }>(instancePath(ref), {
    method: "PATCH",
    body: { skill_auto_approve: enabled },
    fallback: m.agent_failed_to_change_skill_auto_approve({}, { locale: getLocale() }),
  });
  return owned(instance, ref.profile_name);
}

export function runAgentInstanceCheck(
  ref: AgentInstanceRef,
  dryRun: boolean,
  computerId?: ComputerId
) {
  return request<AgentInstanceCheckResponse>(instancePath(ref, "/check"), {
    method: "POST",
    body: { dry_run: dryRun },
    fallback: m.agent_failed_to_run_this_check({}, { locale: getLocale() }),
    computerId,
  });
}

export function fetchAgentInstanceOccurrence(
  ref: AgentInstanceRef,
  occurrence: string,
  signal?: AbortSignal,
  computerId?: ComputerId
) {
  return request<AgentInstanceOccurrence>(
    instancePath(ref, `/occurrences/${encodeURIComponent(occurrence)}`),
    { signal, computerId, fallback: m.agent_failed_to_read_this_check({}, { locale: getLocale() }) }
  );
}

const REPORTS_READ_LIMIT = 100;

export async function fetchAgentInstanceReports(
  ref: AgentInstanceRef,
  limit = REPORTS_READ_LIMIT,
  signal?: AbortSignal,
  state?: AgentInstanceReportState,
  computerId?: ComputerId
): Promise<AgentInstanceReport[]> {
  const { reports } = await request<AgentInstanceReportsResponse>(
    instancePath(ref, "/reports", { limit: String(limit), ...(state ? { state } : {}) }),
    {
      signal,
      computerId,
      fallback: m.agent_failed_to_fetch_this_agents_reports({}, { locale: getLocale() }),
    }
  );
  return reports;
}

/** Enough pages for every report an instance keeps before the delivery sweep. */
const PROJECTED_REPORT_PAGES = 10;

/** Every kept report with its live projection (picks, tool calls), following the cursor. */
export async function fetchAgentInstanceProjectedReports(
  ref: AgentInstanceRef,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<AgentInstanceReport[]> {
  const readPage = async (cursor: string, page: number): Promise<AgentInstanceReport[]> => {
    const query: Record<string, string> = { limit: String(REPORTS_READ_LIMIT) };
    if (cursor) query.cursor = cursor;
    const read = await request<AgentInstanceReportsResponse>(instancePath(ref, "/reports", query), {
      signal,
      computerId,
      fallback: m.agent_failed_to_fetch_this_agents_reports({}, { locale: getLocale() }),
    });
    if (!read.next_cursor || page + 1 >= PROJECTED_REPORT_PAGES) return read.reports;
    return [...read.reports, ...(await readPage(read.next_cursor, page + 1))];
  };
  return readPage("", 0);
}

/** One operator pick: the daemon queues the proposal into the main session. */
export function pickAgentInstanceProposal(
  ref: AgentInstanceRef,
  reportId: string,
  proposal: number,
  computerId?: ComputerId
) {
  return request<{ pick: AgentInstanceProposalPick }>(
    instancePath(ref, `/reports/${encodeURIComponent(reportId)}/pick`),
    {
      method: "POST",
      computerId,
      body: { proposal },
      fallback: m.agent_couldnt_pick_this({}, { locale: getLocale() }),
    }
  );
}

/** One check-in with its audited tool calls. */
export async function fetchAgentInstanceOccurrenceCheckIn(
  ref: AgentInstanceRef,
  occurrence: string,
  signal?: AbortSignal,
  computerId?: ComputerId
) {
  const { check_ins } = await request<AgentInstanceCheckInsResponse>(
    instancePath(ref, "/check-ins", { occurrence }),
    {
      signal,
      computerId,
      fallback: m.agent_failed_to_read_this_check_in({}, { locale: getLocale() }),
    }
  );
  return check_ins[0] ?? null;
}

/** Reads newest-first up to `limit`, following the daemon's page cap. */
export async function fetchAgentInstanceCheckIns(
  ref: AgentInstanceRef,
  limit: number,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<AgentInstanceCheckInsResponse> {
  const check_ins: AgentInstanceCheckInsResponse["check_ins"] = [];
  let cursor = "";
  do {
    const query: Record<string, string> = {
      limit: String(Math.min(limit - check_ins.length, LIST_PAGE_LIMIT)),
    };
    if (cursor) query.cursor = cursor;
    const page = await request<AgentInstanceCheckInsResponse>(
      instancePath(ref, "/check-ins", query),
      {
        signal,
        fallback: m.agent_failed_to_fetch_heartbeats({}, { locale: getLocale() }),
        computerId,
      }
    );
    check_ins.push(...page.check_ins);
    cursor = page.next_cursor;
  } while (cursor && check_ins.length < limit);
  return { check_ins, next_cursor: cursor };
}

/** `null` means no route answers yet, which is different from no activity. */
export async function fetchAgentActivity(
  name: string,
  params: { days: number; workspace?: string | null; profile?: string },
  signal?: AbortSignal
): Promise<AgentActivityPayload | null> {
  const query = new URLSearchParams({ days: String(params.days) });
  if (params.workspace) query.set("workspace", params.workspace);
  if (params.profile) query.set("profile", params.profile);
  try {
    return await request<AgentActivityPayload>(
      `/api/agents/${encodeURIComponent(name)}/activity?${query}`,
      {
        signal,
        fallback: m.agent_failed_to_fetch_this_agents_activity({}, { locale: getLocale() }),
      }
    );
  } catch (error) {
    if (error instanceof AgentInstanceApiError && [404, 501].includes(error.status)) return null;
    throw error;
  }
}

/** `null` until the daemon serves away reads: no route means no digest, never a made-up one. */
export async function fetchAgentInstanceAway(
  ref: AgentInstanceRef,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<AgentInstanceAway | null> {
  try {
    return await request<AgentInstanceAway>(instancePath(ref, "/away"), {
      signal,
      computerId,
      fallback: m.agent_failed_to_fetch_what_happened_while_you_were({}, { locale: getLocale() }),
    });
  } catch (error) {
    if (error instanceof AgentInstanceApiError && error.status === 404) return null;
    throw error;
  }
}

export async function markAgentInstanceSeen(
  ref: AgentInstanceRef,
  computerId?: ComputerId
): Promise<void> {
  await request<void>(instancePath(ref, "/away"), {
    method: "POST",
    fallback: m.agent_couldnt_mark_the_agent_as_seen({}, { locale: getLocale() }),
    computerId,
  });
}

export async function draftAgentInstructions(
  params: DraftAgentInstructionsParams,
  profile: string,
  signal?: AbortSignal
) {
  const query = new URLSearchParams({ profile });
  const { instructions } = await request<DraftAgentInstructionsResponse>(
    `/api/agents/draft-instructions?${query}`,
    {
      method: "POST",
      body: params,
      signal,
      fallback: m.agent_failed_to_write_the_instructions({}, { locale: getLocale() }),
    }
  );
  return instructions;
}

export function fetchAgentActivityBatch(
  input: AgentActivityBatchRequest,
  profile: string,
  signal?: AbortSignal
): Promise<AgentActivityBatchPayload> {
  const query = new URLSearchParams({ profile });
  return request<AgentActivityBatchPayload>(`/api/agents/activity?${query}`, {
    method: "POST",
    body: input,
    signal,
    fallback: m.agent_failed_to_fetch_agent_activity({}, { locale: getLocale() }),
  });
}
