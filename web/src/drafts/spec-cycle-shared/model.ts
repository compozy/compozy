export type SpecPhaseId = "spec" | "slices" | "build" | "integrate" | "review" | "deliver";

export type SpecPhaseStatus = "queued" | "running" | "attention" | "done" | "failed";

export type SpecSliceLayer = "backend" | "frontend" | "docs";

export type SpecSliceState =
  | "proposed"
  | "queued"
  | "running"
  | "waiting"
  | "blocked"
  | "conflict"
  | "integrating"
  | "integrated"
  | "failed";

export type SpecRunState =
  | "authoring"
  | "plan_waiting"
  | "running"
  | "blocked"
  | "review"
  | "delivering"
  | "delivered"
  | "failed";

export type SpecCycleTabId =
  | "overview"
  | "slices"
  | "activity"
  | "integration"
  | "review"
  | "delivery";

export interface SpecPhase {
  id: SpecPhaseId;
  label: string;
  status: SpecPhaseStatus;
  meta?: string;
  detail: string;
  duration?: string;
  progress?: number;
}

export interface SpecSendBack {
  id: string;
  from: SpecPhaseId;
  to: SpecPhaseId;
  count: number;
  label: string;
  reasons: readonly string[];
  failed?: boolean;
}

export interface SpecSlice {
  id: string;
  layer: SpecSliceLayer;
  dependsOn: readonly string[];
  /** Concise 1 to 2 word title for compact bars and DAG nodes. */
  shortScope: string;
  scope: string;
  specRefs: readonly string[];
  state: SpecSliceState;
  /** Real elapsed runtime in ms for started/integrated slices, or nominal slot weight when unstarted. */
  durationMs: number;
  estimatedSlot?: boolean;
  sessionId?: string;
  implementerName?: string;
  provider?: "claude" | "codex";
  model?: string;
  worktree?: string;
  sourceHead?: string;
  integratedCommit?: string;
  sendBacks: number;
  statusLine: string;
  startedAt?: string;
  updatedAt?: string;
}

export interface SpecChildSession {
  id: string;
  name: string;
  role: "implementer" | "reviewer";
  sliceId?: string;
  provider: "claude" | "codex";
  model: string;
  effort: "low" | "medium" | "high";
  state: "running" | "waiting" | "needs_you" | "done" | "failed" | "stopped";
  statusLine: string;
  worktree: string;
  startedAt: string;
  updatedAt: string;
  tokens: number;
  costUsd: number;
  usageReported: boolean;
}

/** Real operator-wait cases where the spec conductor stops and waits for a chat reply. */
export type SpecAttentionKind = "plan_acceptance" | "blocked_child" | "merge_ready";

export type SpecAttentionStatus = "open" | "answered";

export interface SpecAttentionItem {
  id: string;
  kind: SpecAttentionKind;
  status: SpecAttentionStatus;
  title: string;
  /** Short plain-language summary explaining what is waiting without jargon. */
  why: string;
  sourceLabel: string;
  agentSeed?: string;
  since: string;
  sliceId?: string;
  unblocks?: readonly string[];
  /** Technical excerpt shown inside collapsed `Technical details`. */
  excerpt?: string;
  /** Pure navigation link label (never mutates conductor state). */
  linkLabel?: string;
  linkTarget?: "pr" | "session";
}

/** Read-only status notice for autonomous conductor work (conflicts, check/review fixes, or stops). */
export interface SpecConductorNotice {
  kind: "conflict" | "ci_fix" | "review_fix" | "stopped";
  /** Short category label shown on the card eyebrow (never repeats the title or story). */
  category: string;
  title: string;
  summary: string;
  partLabel?: string;
  sliceId?: string;
  since: string;
  excerpt?: string;
  /** Pure navigation link label (for example `"View checks"` or `"View integration"`). */
  linkLabel?: string;
  linkDraft?: "integration" | "review" | "delivery" | "session";
}

export interface SpecUsageBreakdown {
  complete: boolean;
  missingSources: readonly string[];
  limitTokens: number | null;
  implementersTokens: number;
  implementersCostUsd: number;
  reviewersTokens: number;
  reviewersCostUsd: number;
  conductorTokens: number;
  conductorCostUsd: number;
}

export interface SpecFileEntry {
  name: string;
  status: "ready" | "draft" | "proposed" | "live";
  summary: string;
  excerpt: string;
}

export interface SpecDeliveryInfo {
  prNumber?: number;
  prHead?: string;
  checksPassed: number;
  checksFailed: number;
  checksPending: number;
  failingCheckName?: string;
  openBlockers: number;
  reviewRound: number;
  merged?: boolean;
}

export interface SpecCycleSnapshot {
  id: string;
  slug: string;
  title: string;
  objective: string;
  state: SpecRunState;
  stateWord: string;
  startedAt: string;
  finishedAt?: string;
  conductorSessionId: string;
  integrationWorktree: string;
  integrationBranch: string;
  integrationHead?: string;
  phases: readonly SpecPhase[];
  sendBacks: readonly SpecSendBack[];
  slices: readonly SpecSlice[];
  children: readonly SpecChildSession[];
  attention: readonly SpecAttentionItem[];
  /** Optional read-only notice for autonomous conductor repair/conflict work or fatal stop. */
  conductorNotice?: SpecConductorNotice;
  usage: SpecUsageBreakdown;
  files: readonly SpecFileEntry[];
  delivery: SpecDeliveryInfo;
  finalSummary?: string;
  /** Total historical child sessions (used by volume stress snapshots). */
  totalChildSessions?: number;
}
