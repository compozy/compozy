import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
import type {
  AgentInstanceProposalDisposition,
  AgentInstanceReadStatus,
  CheckSummary,
  ReadEvidence,
  UnsatisfiedRead,
} from "@/systems/agent";

import type { SessionReportData } from "../types";

export interface ReportProposal {
  title: string;
  body: string;
  /** The declared action the check-in tagged it with. */
  action?: { id: string; title: string; autoAccept: boolean };
  /** `picked`, `limit`, `queue_full`, `unapproved`, `no_main`, `inactive` or `none`. */
  autoAcceptStatus?: string;
}

/** One durable pick of a proposal, projected from the daemon's queue. */
export interface ReportPick {
  index: number;
  actor: "operator" | "auto_accept" | string;
  /** `queued`, `delivered`, `cancelled` or `failed`. */
  state: string;
}

export interface ReportToolSummary {
  total: number;
  writes_done: number;
  writes_maybe: number;
  denied: number;
  errors?: number;
}

/**
 * Where an event-derived proposal came from (S13): the trigger that stored the event, the event
 * name, and the daemon's capped summary. The summary is untrusted event data, shown as text only.
 */
export interface ReportEventSource {
  triggerName: string;
  event: string;
  summary?: string;
}

/**
 * One item a check-in source returned that a proposal cites (`kind:"source"`). `sourceRef` is the
 * kind or `script:<name>`; `url` is kept only when it is an http(s) link.
 */
export interface ReportItemSource {
  sourceId: string;
  sourceRef: string;
  itemKey: string;
  url?: string;
}

export interface ReportPayload {
  proposals: ReportProposal[];
  /** Picks are durable; without it, the pick is read from the chat (older reports). */
  picksTracked: boolean;
  picks: ReportPick[];
  /** Durable dismiss/snooze states keyed by 0-based proposal index. */
  dispositions: AgentInstanceProposalDisposition[];
  /** Informational briefing summary for `scheduled_briefing` reports. */
  summary?: CheckSummary;
  toolCalls?: ReportToolSummary;
  readStatus?: AgentInstanceReadStatus;
  readEvidence: ReadEvidence[];
  unsatisfiedReads: UnsatisfiedRead[];
  occurrenceId?: string;
  /** A proposed skill's review (S9); the card offers Review, not pick. */
  skillReviewId?: string;
  source?: ReportEventSource;
  /** Every source item the proposals cite, in order, without repeats. */
  itemSources: ReportItemSource[];
  detail?: string;
  sessionId?: string;
  tool?: string;
  action?: string;
  resource?: string;
  expiredBy?: string;
  reason?: string;
  cause?: string;
  blockers: string[];
}

/** Causes of an `interrupted` report about an approval; any other cause is a lost wake. */
const INTERACTION_CAUSES = new Set(["daemon_restart", "provider_interrupted"]);

/**
 * A main session's lost monitor wake (rule 21): an `interrupted` report keyed by the monitor,
 * whose cause is the wake's terminal state rather than an interrupted approval.
 */
export function isLostWake(kind: string, cause: string | undefined, reason?: string) {
  if (kind === "failure") return reason === "wake_lost";
  return kind === "interrupted" && Boolean(cause) && !INTERACTION_CAUSES.has(cause ?? "");
}

function text(value: unknown) {
  return typeof value === "string" && value.trim() ? value : undefined;
}

function record(value: unknown): Record<string, unknown> | undefined {
  return typeof value === "object" && value !== null
    ? (value as Record<string, unknown>)
    : undefined;
}

function count(value: unknown) {
  return typeof value === "number" && Number.isFinite(value) ? value : 0;
}

function proposalOf(item: unknown): ReportProposal[] {
  const raw = record(item);
  const title = text(raw?.title);
  if (!raw || !title) return [];
  const action = record(raw.action);
  const id = text(action?.id);
  return [
    {
      title,
      body: text(raw.body) ?? "",
      ...(action && id
        ? {
            action: {
              id,
              title: text(action.title) ?? id,
              autoAccept: action.auto_accept === true,
            },
          }
        : {}),
      ...(text(raw.auto_accept_status) ? { autoAcceptStatus: text(raw.auto_accept_status) } : {}),
    },
  ];
}

function picksOf(value: unknown): ReportPick[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap(item => {
    const raw = record(item);
    if (!raw || typeof raw.proposal_index !== "number") return [];
    return [
      { index: raw.proposal_index, actor: text(raw.actor) ?? "", state: text(raw.state) ?? "" },
    ];
  });
}

function toolSummary(value: unknown): ReportToolSummary | undefined {
  const raw = record(value);
  if (!raw) return undefined;
  const errors = count(raw.errors);
  return {
    total: count(raw.total),
    writes_done: count(raw.writes_done),
    writes_maybe: count(raw.writes_maybe),
    denied: count(raw.denied),
    ...(errors > 0 ? { errors } : {}),
  };
}

function dispositionsOf(value: unknown): AgentInstanceProposalDisposition[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap(item => {
    const raw = record(item);
    if (!raw || typeof raw.proposal_index !== "number") return [];
    const state = raw.state === "dismissed" || raw.state === "snoozed" ? raw.state : null;
    if (!state) return [];
    return [
      {
        instance_id: text(raw.instance_id) ?? "",
        report_id: text(raw.report_id) ?? "",
        proposal_index: raw.proposal_index,
        state,
        snoozed_until: text(raw.snoozed_until) ?? null,
        actor: text(raw.actor) ?? "operator",
        updated_at: text(raw.updated_at) ?? "",
      },
    ];
  });
}

function summaryOf(value: unknown, locale: Locale = getLocale()): CheckSummary | undefined {
  const raw = record(value);
  if (!raw) return undefined;
  const title = text(raw.title);
  const body = text(raw.body);
  if (!title && !body) return undefined;
  const itemKeys = Array.isArray(raw.item_keys)
    ? raw.item_keys.flatMap(entry => (text(entry) ? [entry as string] : []))
    : undefined;
  return {
    title: title ?? m.session_status_scheduled_briefing({}, { locale }),
    body: body ?? "",
    ...(itemKeys && itemKeys.length > 0 ? { item_keys: itemKeys } : {}),
  };
}

const READ_STATUSES = new Set<AgentInstanceReadStatus>([
  "ok",
  "incomplete_read",
  "skipped",
  "failed",
]);

function readStatusOf(value: unknown): AgentInstanceReadStatus | undefined {
  const status = text(value) as AgentInstanceReadStatus | undefined;
  return status && READ_STATUSES.has(status) ? status : undefined;
}

function readEvidenceOf(value: unknown): ReadEvidence[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap(item => {
    const raw = record(item);
    const readId = text(raw?.read_id);
    if (!raw || !readId) return [];
    return [
      {
        read_id: readId,
        tool_id: text(raw.tool_id) ?? "",
        call_seq: count(raw.call_seq),
        resource_ref: text(raw.resource_ref) ?? "",
        ...(text(raw.baseline_ref) ? { baseline_ref: text(raw.baseline_ref) } : {}),
        summary: text(raw.summary) ?? "",
        complete: raw.complete === true,
      },
    ];
  });
}

function unsatisfiedReadsOf(value: unknown): UnsatisfiedRead[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap(item => {
    const raw = record(item);
    const readId = text(raw?.read_id);
    if (!raw || !readId) return [];
    return [{ read_id: readId, reason: text(raw.reason) ?? "" }];
  });
}

function eventSource(value: unknown): ReportEventSource | undefined {
  if (typeof value !== "object" || value === null) return undefined;
  const raw = value as Record<string, unknown>;
  if (raw.kind !== "event") return undefined;
  const triggerName = text(raw.trigger_name);
  const event = text(raw.event);
  if (!triggerName && !event) return undefined;
  return { triggerName: triggerName ?? "", event: event ?? "", summary: text(raw.summary) };
}

function webLink(value: unknown) {
  const url = text(value);
  if (!url) return undefined;
  try {
    const parsed = new URL(url);
    return parsed.protocol === "https:" || parsed.protocol === "http:" ? url : undefined;
  } catch {
    return undefined;
  }
}

function itemSource(value: unknown): ReportItemSource | undefined {
  if (typeof value !== "object" || value === null) return undefined;
  const raw = value as Record<string, unknown>;
  const sourceId = text(raw.source_id);
  if (raw.kind !== "source" || !sourceId) return undefined;
  return {
    sourceId,
    sourceRef: text(raw.source_ref) ?? "",
    itemKey: text(raw.item_key) ?? "",
    url: webLink(raw.url),
  };
}

/** The report's own source, then each proposal's, once each. */
function itemSources(raw: Record<string, unknown>, proposals: readonly unknown[]) {
  const candidates = [
    raw.source,
    ...proposals.flatMap(item => {
      const sources = (item as { sources?: unknown } | null)?.sources;
      return Array.isArray(sources) ? sources : [];
    }),
  ];
  const seen = new Set<string>();
  return candidates.flatMap(candidate => {
    const source = itemSource(candidate);
    const key = source ? `${source.sourceId}\u0000${source.itemKey}` : "";
    if (!source || seen.has(key)) return [];
    seen.add(key);
    return [source];
  });
}

/** The bounded per-kind payload, read defensively: a malformed field reads as absent. */
export function reportPayload(
  data: SessionReportData,
  locale: Locale = getLocale()
): ReportPayload {
  const raw = (
    typeof data.payload === "object" && data.payload !== null ? data.payload : {}
  ) as Record<string, unknown>;
  const proposals = Array.isArray(raw.proposals) ? raw.proposals : [];
  return {
    proposals: proposals.flatMap(proposalOf),
    picksTracked: raw.picks_tracked === true,
    picks: picksOf(raw.picks),
    dispositions: dispositionsOf(raw.dispositions),
    summary: summaryOf(raw.summary, locale),
    toolCalls: toolSummary(raw.tool_calls),
    readStatus: readStatusOf(raw.read_status),
    readEvidence: readEvidenceOf(raw.read_evidence),
    unsatisfiedReads: unsatisfiedReadsOf(raw.unsatisfied_reads),
    occurrenceId: text(raw.occurrence_id),
    skillReviewId: text(raw.skill_review_id),
    source: eventSource(raw.source),
    itemSources: itemSources(raw, proposals),
    detail: text(raw.detail) ?? text(raw.reason),
    reason: text(raw.reason),
    cause: text(raw.cause),
    action: text(raw.action),
    resource: text(raw.resource),
    blockers: Array.isArray(raw.blockers)
      ? raw.blockers.flatMap(item => (text(item) ? [item as string] : []))
      : [],
    sessionId: text(raw.session_id),
    tool: text(raw.tool),
    expiredBy: text(raw.expired_by),
  };
}

/** True when a report is an informational scheduled briefing rather than a write-activity card. */
export function isScheduledBriefingReport(
  data: Pick<SessionReportData, "kind">,
  payload: Pick<ReportPayload, "reason" | "summary">
): boolean {
  if (data.kind === "scheduled_briefing") return true;
  return (
    data.kind === "activity" &&
    (payload.reason === "scheduled_briefing" || payload.summary !== undefined)
  );
}

export type ActiveProposalDisposition =
  | { state: "dismissed" }
  | { state: "snoozed"; snoozedUntil: string };

/** Active disposition for one 0-based proposal index; expired snoozes read as unresolved again. */
export function activeProposalDisposition(
  dispositions: readonly AgentInstanceProposalDisposition[],
  index: number,
  nowMs: number = Date.now()
): ActiveProposalDisposition | null {
  const entry = dispositions.find(item => item.proposal_index === index);
  if (!entry) return null;
  if (entry.state === "dismissed") return { state: "dismissed" };
  if (entry.state === "snoozed" && entry.snoozed_until) {
    const wakeAt = Date.parse(entry.snoozed_until);
    if (Number.isFinite(wakeAt) && wakeAt > nowMs) {
      return { state: "snoozed", snoozedUntil: entry.snoozed_until };
    }
  }
  return null;
}

/** The live fields a report read projects: picks, dispositions, summary, read audit, and tool calls. */
const PROJECTED_FIELDS = [
  "proposals",
  "picks",
  "picks_tracked",
  "dispositions",
  "summary",
  "tool_calls",
  "read_status",
  "read_evidence",
  "unsatisfied_reads",
  "occurrence_id",
];

/**
 * The transcript's copy of a report with the daemon's current projection laid over it. Without a
 * projection (the report aged out of the daemon's keep), the transcript copy stands.
 */
export function withProjection(data: SessionReportData, projected: unknown): SessionReportData {
  const live = record(projected);
  if (!live) return data;
  const payload = { ...record(data.payload) };
  for (const field of PROJECTED_FIELDS) {
    if (live[field] !== undefined) payload[field] = live[field];
  }
  return { ...data, payload };
}

interface ThreadMessageLike {
  role?: string;
  createdAt?: Date;
  content?: unknown;
}

function messageText(message: ThreadMessageLike) {
  if (!Array.isArray(message.content)) return "";
  return message.content
    .map(part =>
      (part as { type?: string; text?: string }).type === "text"
        ? (part as { text?: string }).text
        : ""
    )
    .join("")
    .trim();
}

/** A choice sends its title as an ordinary prompt, so that prompt is the record of the pick. */
export function pickedProposal(
  messages: readonly ThreadMessageLike[],
  proposals: readonly { title: string }[],
  reportedAt: string
): string | undefined {
  const since = Date.parse(reportedAt);
  const titles = new Set(proposals.map(proposal => proposal.title));
  for (const message of messages) {
    if (message.role !== "user") continue;
    if (message.createdAt && message.createdAt.getTime() < since) continue;
    const said = messageText(message);
    if (titles.has(said)) return said;
  }
  return undefined;
}

interface ReportPartLike {
  type?: string;
  name?: string;
  data?: unknown;
}

function reportPartData(part: unknown): SessionReportData | null {
  const candidate = part as ReportPartLike | null;
  if (!candidate || typeof candidate !== "object") return null;
  const named =
    candidate.type === "data-compozy-report" ||
    (candidate.type === "data" && candidate.name === "compozy-report");
  const data = candidate.data as SessionReportData | undefined;
  return named && data && typeof data.report_id === "string" ? data : null;
}

/** A brake pause: the `failure` report with reason `unattended`. */
export function isUnattendedPause(data: SessionReportData, locale: Locale = getLocale()) {
  return data.kind === "failure" && reportPayload(data, locale).reason === "unattended";
}

type PauseIndex = ReadonlyMap<string, SessionReportData>;

const EMPTY_INDEX: PauseIndex = new Map();
// Per message: its brake pauses. Streaming replaces only the growing message, so the rest hit.
const pausesByMessage = new WeakMap<object, readonly SessionReportData[]>();
// Per messages array: every pause report on the thread shares one index.
const indexByThread = new WeakMap<readonly unknown[], PauseIndex>();

function messagePauses(
  message: ThreadMessageLike,
  locale: Locale = getLocale()
): readonly SessionReportData[] {
  const cached = pausesByMessage.get(message);
  if (cached) return cached;
  const pauses = Array.isArray(message.content)
    ? message.content.flatMap(part => {
        const data = reportPartData(part);
        return data && isUnattendedPause(data, locale) ? [data] : [];
      })
    : [];
  pausesByMessage.set(message, pauses);
  return pauses;
}

/**
 * The newest brake pause of each instance in the loaded thread, built once per messages array
 * and shared by every pause report on it.
 */
export function newestUnattendedPauses(
  messages: readonly ThreadMessageLike[] | undefined,
  locale: Locale = getLocale()
): PauseIndex {
  if (!messages) return EMPTY_INDEX;
  const cached = indexByThread.get(messages);
  if (cached) return cached;
  const index = new Map<string, SessionReportData>();
  for (const message of messages) {
    for (const data of messagePauses(message, locale)) {
      const current = index.get(data.instance_id);
      if (!current || data.created_at > current.created_at) index.set(data.instance_id, data);
    }
  }
  indexByThread.set(messages, index);
  return index;
}

/**
 * The newest brake-pause report of an instance in the loaded thread; only it offers a live
 * Resume. Undefined when the thread holds none, so a lone report stays the newest.
 */
export function newestUnattendedReportId(
  messages: readonly ThreadMessageLike[] | undefined,
  instanceId: string,
  locale: Locale = getLocale()
): string | undefined {
  return newestUnattendedPauses(messages, locale).get(instanceId)?.report_id;
}
