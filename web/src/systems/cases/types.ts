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
export type Gap = Schemas["Gap"];
export type CaseOutcome = Schemas["Outcome"];
export type Signal = Schemas["Signal"];
export type SessionRef = Schemas["SessionRef"];
export type AgentRef = Schemas["CasesAgentRef"];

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
