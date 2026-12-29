import type { PendingInteraction } from "@compozy/client-core";
import type { AgentAppearance } from "@compozy/client-core/identity";

import { fixtureLabelCatalog } from "./fixture-session-details";
import { minutesAgo } from "./fixtures";
import type { SessionLabel } from "./session-actions";
import type { SessionAgentOption, SessionOptions, SessionSummary } from "./sessions";

/**
 * Fixture sessions of the two computers that answer or answered: `cmp_studio` is online and
 * `cmp_home` is offline. Times are relative to `FIXTURE_NOW`.
 */
const PLATFORM = {
  workspace_id: "ws_platform",
  workspace_name: "platform",
  workspace_path: "/Users/maya/work/platform",
};
const STOREFRONT = {
  workspace_id: "ws_storefront",
  workspace_name: "storefront",
  workspace_path: "/Users/maya/work/storefront",
};
const HOME_LAB = {
  workspace_id: "ws_homelab",
  workspace_name: "home-lab",
  workspace_path: "/Users/maya/home-lab",
};

/** Model of each fixture provider, as the computer names it. */
const RUNTIMES: Record<string, { model: string; reasoning_effort?: string }> = {
  claude: { model: "claude-opus-5-6", reasoning_effort: "high" },
  codex: { model: "gpt-6.3", reasoning_effort: "high" },
  cursor: { model: "composer-3" },
  copilot: { model: "gpt-6.3", reasoning_effort: "medium" },
};

type SessionPullRequest = NonNullable<SessionSummary["pull_request"]>;

/** A label of the catalog, so the label sheet knows every label of a fixture session. */
function label(id: string): SessionLabel {
  const found = fixtureLabelCatalog.labels.find(item => item.id === id);
  if (!found) throw new Error(`The fixture catalog has no label ${id}.`);
  return found;
}

export const fixtureLabels = {
  urgent: label("lbl_urgent"),
  payments: label("lbl_payments"),
  storefront: label("lbl_storefront"),
  release: label("lbl_release"),
};

export const fixturePullRequest: SessionPullRequest = {
  provider: "github",
  number: 418,
  title: "Fix partial refunds for Mexico",
  url: "https://github.com/acme/platform/pull/418",
  state: "open",
  draft: false,
  head_sha: "8c1f0b7d2e",
  mergeable: "mergeable",
  ready_to_merge: false,
  review_decision: "review_required",
  checks: { state: "passing", passed: 12, failed: 0, pending: 0, failed_names: [] },
};

/** A complete session. The runtime follows the provider unless the caller gives one. */
export function fixtureSessionSummary(
  session: Partial<SessionSummary> & Pick<SessionSummary, "id" | "updated_at">
): SessionSummary {
  const provider = session.provider === undefined ? "claude" : session.provider;
  return {
    type: "user",
    agent_name: "claude",
    profile_name: "default",
    provider,
    badge: "idle",
    board_column: "done",
    state: "active",
    turn_running: false,
    created_at: session.updated_at,
    archived_at: null,
    pull_request: null,
    pull_request_lookup: null,
    supervision: null,
    available_commands: [],
    pending_interactions: [],
    runtime: {
      status: "ready",
      selection_revision: 0,
      effective: provider ? { provider, ...RUNTIMES[provider] } : null,
    },
    ...PLATFORM,
    ...session,
  };
}

/** What the agent of a session that ran reports after "/". */
export const fixtureCommands: SessionSummary["available_commands"] = [
  { name: "compact", description: "Summarize the conversation to free context" },
  { name: "commit", description: "Commit the current changes" },
  { name: "code-review", description: "Review the current diff" },
  { name: "context", description: "Show what fills the context" },
  { name: "cost", description: "Show what this session has used" },
  { name: "init", description: "Write the instructions of this project" },
  { name: "review", description: "Review a pull request" },
  { name: "security-review", description: "Look for security problems in the changes" },
];

export const fixturePermission: PendingInteraction = {
  interaction_id: "int_01JFREFUND",
  provider_request_id: "perm_01JFREFUND",
  session_id: "ses_refund_migration",
  turn_id: "turn_refund_2",
  kind: "permission",
  status: "pending",
  title: "Bash",
  decisions: ["allow-once", "allow-always", "reject-once"],
  created_at: minutesAgo(3),
};

export const fixtureQuestion: PendingInteraction = {
  interaction_id: "int_01JFCUTOVER",
  provider_request_id: "clarify_01JFCUTOVER",
  session_id: "ses_ledger_v2",
  turn_id: "turn_ledger_4",
  kind: "clarify",
  status: "pending",
  title: "Which partners move to ledger v2 first?",
  choices: ["The three smallest partners", "One large partner", "All partners at the same time"],
  recommended: 0,
  created_at: minutesAgo(9),
};

export const fixtureStudioSessions: SessionSummary[] = [
  fixtureSessionSummary({
    id: "ses_refund_migration",
    name: "Ship the Mexico partial-refund fix",
    agent_name: "release-watch",
    badge: "waiting-for-auth",
    attention_acknowledgeable: true,
    board_column: "needs_you",
    turn_running: true,
    updated_at: minutesAgo(3),
    pending_interactions: [fixturePermission],
    branch: "fix/partial-refund-mx",
    pull_request: fixturePullRequest,
    session_labels: [fixtureLabels.urgent, fixtureLabels.payments],
  }),
  fixtureSessionSummary({
    id: "ses_ledger_v2",
    name: "Cut settlement reads over to ledger v2",
    agent_name: "ledger",
    provider: "codex",
    badge: "waiting-for-input",
    attention_acknowledgeable: true,
    board_column: "needs_you",
    turn_running: true,
    updated_at: minutesAgo(9),
    pending_interactions: [fixtureQuestion],
    branch: "ledger/v2-reads",
  }),
  fixtureSessionSummary({
    id: "ses_replay",
    name: "Partner replay analysis",
    agent_name: "analyst",
    badge: "running",
    board_column: "working",
    turn_running: true,
    updated_at: minutesAgo(0),
    branch: "fix/early-refunds",
  }),
  fixtureSessionSummary({
    id: "ses_replay_kiosko",
    name: "Replay the Kiosko MX events",
    agent_name: "worker",
    provider: "codex",
    runtime: {
      status: "ready",
      selection_revision: 0,
      effective: { provider: "codex", model: "gpt-6.3", reasoning_effort: "medium" },
    },
    badge: "running",
    board_column: "working",
    turn_running: true,
    updated_at: minutesAgo(0),
    tree_parent_session_id: "ses_replay",
  }),
  fixtureSessionSummary({
    id: "ses_replay_early",
    name: "Check early captures",
    agent_name: "checker",
    badge: "failed",
    board_column: "needs_you",
    attention_dismissible: true,
    updated_at: minutesAgo(4),
    tree_parent_session_id: "ses_replay",
  }),
  fixtureSessionSummary({
    id: "ses_checkout",
    name: "Move the checkout form to server actions",
    agent_name: "frontend",
    provider: "cursor",
    badge: "running",
    board_column: "working",
    turn_running: true,
    updated_at: minutesAgo(2),
    branch: "checkout/server-actions",
    session_labels: [fixtureLabels.storefront],
    ...STOREFRONT,
  }),
  fixtureSessionSummary({
    id: "ses_spei",
    name: "Fix the SPEI report totals",
    agent_name: "ledger",
    provider: "codex",
    badge: "done",
    updated_at: minutesAgo(24),
    attention_dismissible: true,
    branch: "fix/spei-rounding",
  }),
  fixtureSessionSummary({
    id: "ses_rollback",
    name: "Rollback drill for the 25% canary",
    agent_name: "release-watch",
    badge: "failed",
    updated_at: minutesAgo(71),
    board_column: "needs_you",
    attention_dismissible: true,
  }),
  fixtureSessionSummary({
    id: "ses_images",
    name: "Product images load slowly on the category page and shift the layout on small phones",
    agent_name: "frontend",
    provider: "copilot",
    updated_at: minutesAgo(190),
    session_labels: [fixtureLabels.storefront, fixtureLabels.urgent, fixtureLabels.release],
    ...STOREFRONT,
  }),
  fixtureSessionSummary({
    id: "ses_retry",
    name: "Settlement retry investigation",
    agent_name: "analyst",
    updated_at: minutesAgo(60 * 26),
    badge: "stopped",
    state: "stopped",
  }),
];

export const fixtureHomeSessions: SessionSummary[] = [
  fixtureSessionSummary({
    id: "ses_backup",
    name: "Check the nightly backup of the photo library",
    badge: "running",
    board_column: "working",
    turn_running: true,
    updated_at: minutesAgo(44),
    ...HOME_LAB,
  }),
  fixtureSessionSummary({
    id: "ses_router",
    name: "Update the router configuration",
    agent_name: "codex",
    provider: "codex",
    updated_at: minutesAgo(60 * 7),
    ...HOME_LAB,
  }),
];

const LONG_LIST_WORK = [
  "Retry the settlement export",
  "Trim the partner webhook payload",
  "Document the refund states",
  "Speed up the statement query",
  "Remove the old currency table",
  "Add a trace to the payout worker and compare it with the numbers of the last three releases",
  "Review the reconciliation report",
];
const LONG_LIST_AGENTS = [
  { agent_name: "analyst", provider: "claude" },
  { agent_name: "ledger", provider: "codex" },
  { agent_name: "frontend", provider: "cursor" },
  { agent_name: "docs", provider: "copilot" },
];

/** Fifty finished sessions, for a list that needs more than one screen. */
export const fixtureManySessions: SessionSummary[] = Array.from({ length: 50 }, (_, index) =>
  fixtureSessionSummary({
    id: `ses_many_${index}`,
    name: LONG_LIST_WORK[index % LONG_LIST_WORK.length],
    ...LONG_LIST_AGENTS[index % LONG_LIST_AGENTS.length],
    badge: index % 3 === 0 ? "done" : "idle",
    session_labels: index % 6 === 0 ? [fixtureLabels.release] : [],
    updated_at: minutesAgo(200 + index * 97),
    ...(index % 4 === 0 ? STOREFRONT : PLATFORM),
  })
);

/** The faces that agents saved. The others get a face from their name, as on the computer. */
const SAVED_FACES: Record<string, AgentAppearance> = {
  analyst: { version: 1, avatar: "character", character: "animals/owl" },
  checker: { version: 1, avatar: "icon", icon: "shield-check", color: "#4db6ac" },
  frontend: { version: 1, avatar: "generated", seed: "frontend", color: "#f0a860" },
  ledger: { version: 1, avatar: "emoji", emoji: "📒", color: "#a78bfa" },
  "release-watch": { version: 1, avatar: "icon", icon: "radar", color: "#f48498" },
};

/** An agent of the new session sheet. */
function agentOption(
  name: string,
  displayName: string,
  provider: string,
  runtime: { model: string; reasoning_effort?: string } = RUNTIMES[provider]!
): SessionAgentOption {
  return {
    name,
    displayName,
    appearance: SAVED_FACES[name] ?? null,
    provider,
    model: runtime.model,
    reasoningEffort: runtime.reasoning_effort ?? null,
    isDefault: name === "analyst",
  };
}

export const fixtureSessionOptions: SessionOptions = {
  projects: [
    { id: PLATFORM.workspace_id, name: PLATFORM.workspace_name },
    { id: STOREFRONT.workspace_id, name: STOREFRONT.workspace_name },
    { id: "ws_docs", name: "docs-site" },
    { id: "ws_infra", name: "infrastructure" },
  ],
  agents: [
    agentOption("analyst", "Analyst", "claude"),
    agentOption("frontend", "Frontend", "cursor"),
    agentOption("ledger", "Ledger", "codex"),
    agentOption("release-watch", "Release Watch", "claude", { model: "claude-sonnet-5-6" }),
  ],
};

/** The agent that only the first project has. */
const PROJECT_AGENT = agentOption("checker", "Checker", "codex");

/** The options of one project, as the computer lists them by name. */
export function fixtureSessionOptionsFor(workspaceId?: string): SessionOptions {
  if (workspaceId !== PLATFORM.workspace_id) return fixtureSessionOptions;
  return {
    ...fixtureSessionOptions,
    agents: [...fixtureSessionOptions.agents, PROJECT_AGENT].sort((a, b) =>
      a.name.localeCompare(b.name)
    ),
  };
}
