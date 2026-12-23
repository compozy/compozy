import type { components } from "@compozy/client";

type Schemas = components["schemas"];

export type Case = Schemas["Case"];
export type CaseSummary = Schemas["CasesSummary"];
export type CasesPage = Schemas["CasesPage"];
export type CaseOrigin = Schemas["CaseOrigin"];
export type CaseCounts = Schemas["Counts"];
export type Step = Schemas["Step"];
export type Attempt = Schemas["Attempt"];
export type CaseLink = Schemas["Link"];
export type GraphNode = Schemas["GraphNode"];
export type GraphEdge = Schemas["GraphEdge"];
export type Gap = Schemas["Gap"];
export type CaseOutcome = Schemas["Outcome"];
export type StatedResult = Schemas["StatedResult"];
export type WithdrawnResult = Schemas["WithdrawnResult"];
/** What the operator can state about a case. */
export type StatementKind = "resolved" | "no_action";
export type Signal = Schemas["Signal"];
export type SessionRef = Schemas["SessionRef"];
export type AgentRef = Schemas["CasesAgentRef"];
export type CaseEvent = Schemas["CasesEvent"];
export type EventsPage = Schemas["EventsPage"];
export type AttemptsPage = Schemas["AttemptsPage"];
export type CaseChange = Schemas["CasesChange"];

/** The kinds that the events read accepts as a filter, in the order of the filter menu. */
export const EVENT_KINDS = [
  "signal_collected",
  "proposed",
  "picked",
  "delegated",
  "prompted",
  "returned",
  "failed",
  "rejected",
  "retried",
  "stalled",
  "resumed",
  "waiting_operator",
  "interrupted",
  "canceled",
  "outcome",
  "withdrawn",
] as const;
export type EventKind = (typeof EVENT_KINDS)[number];

/** The fields that a list row and a case detail share. */
export type CaseFacts = Case | CaseSummary;

export const CASE_STATES = [
  "needs_operator",
  "stalled",
  "in_progress",
  "failed",
  "regressed",
  "delivered",
  "resolved",
  "no_action",
  "settled",
  "unknown",
] as const;
export type CaseState = (typeof CASE_STATES)[number];

export const ATTEMPT_STATUSES = [
  "queued",
  "running",
  "waiting",
  "completed",
  "failed",
  "canceled",
  "interrupted",
  "stalled",
  "unknown",
] as const;
export type AttemptStatus = (typeof ATTEMPT_STATUSES)[number];

export type Evidence = "recorded" | "derived" | "unknown";
export type RelationKind = "retry" | "again" | "resumed" | "separate";
export const RELATION_KINDS: readonly RelationKind[] = ["retry", "again", "resumed", "separate"];
export type PathKind = "main" | "current" | "last_tried";

const isOneOf = <T extends string>(values: readonly T[], value: string | undefined): value is T =>
  value !== undefined && (values as readonly string[]).includes(value);

/** The wire carries plain strings. A value this client does not know reads as unknown, never as another state. */
export const caseStateOf = (value: string | undefined): CaseState =>
  isOneOf(CASE_STATES, value) ? value : "unknown";

export const attemptStatusOf = (value: string | undefined): AttemptStatus =>
  isOneOf(ATTEMPT_STATUSES, value) ? value : "unknown";

export const evidenceOf = (value: string | undefined): Evidence =>
  value === "recorded" || value === "derived" ? value : "unknown";

export const relationKindOf = (value: string | undefined): RelationKind | null =>
  isOneOf(RELATION_KINDS, value) ? value : null;

export const pathKindOf = (value: string): PathKind =>
  value === "current" || value === "last_tried" ? value : "main";

export type QuietRead = Schemas["QuietCheckInsResponse"];
export type QuietGroup = Schemas["QuietCheckGroup"];
export type QuietSource = Schemas["QuietCheckSource"];
export type QuietAgent = Schemas["QuietCheckAgent"];
export type SourceFailure = Schemas["QuietSourceFailure"];
export type QuietCheckIn = Schemas["AgentInstanceCheckInPayload"];
export const QUIET_REASONS = [
  "source_failed",
  "outside_active_window",
  "not_run",
  "nothing_changed",
  "nothing_found",
] as const;
export type QuietReason = (typeof QUIET_REASONS)[number];

/** A reason this client does not know reads as "did not run", never as "nothing found". */
export const quietReasonOf = (value: string): QuietReason =>
  isOneOf(QUIET_REASONS, value) ? value : "not_run";
