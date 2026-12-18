import {
  ARCHITECT_DEFAULT_RUNTIME,
  DEFAULT_MAIN_RUNTIME,
  REVIEWER_DEFAULT_RUNTIME,
  SAMPLE_ATTACHMENTS,
  SIDE_AGENTS,
  SIDE_MCP_DATA_HEALTHY,
  SIDE_MCP_DATA_WITH_ISSUE,
  SIDE_MCP_SUMMARY_ATTENTION,
  SIDE_MCP_SUMMARY_HEALTHY,
  defaultRuntimeForAgent,
} from "./fixtures-catalog";
import { DELEGATED_SUBAGENT_RECORDS, NATIVE_SUBAGENT_RECORDS } from "./fixtures-subagents";
import type { SideChatV2Item, SideDraftTab } from "./types";

export {
  ARCHITECT_DEFAULT_RUNTIME,
  DEFAULT_MAIN_RUNTIME,
  MAIN_PROJECT_NAME,
  MAIN_SESSION_ID,
  MAIN_SESSION_TITLE,
  MAIN_TRANSCRIPT_TURNS,
  MAIN_WORKTREE_NAME,
  REVIEWER_DEFAULT_RUNTIME,
  SAMPLE_ATTACHMENTS,
  SIDE_AGENTS,
  SIDE_MCP_DATA_HEALTHY,
  SIDE_MCP_DATA_WITH_ISSUE,
  SIDE_MCP_SUMMARY_ATTENTION,
  SIDE_MCP_SUMMARY_HEALTHY,
  SIDE_RUNTIME_ACP_OPTIONS,
  SIDE_RUNTIME_MODELS,
  SIDE_RUNTIME_PROVIDERS,
  agentDisplayLabel,
  defaultRuntimeForAgent,
} from "./fixtures-catalog";
export { DELEGATED_SUBAGENT_RECORDS, NATIVE_SUBAGENT_RECORDS } from "./fixtures-subagents";

export function createInitialOpenSides(): SideChatV2Item[] {
  return [
    {
      id: "sess-side-lock-order",
      name: "Lock ordering & subagent check",
      agent_name: "reviewer",
      runtime: { ...REVIEWER_DEFAULT_RUNTIME },
      speed: "normal",
      state: "active",
      badge: "waiting-for-auth",
      prompting: false,
      has_failure: false,
      last_reply_revision: 4,
      owned_subagent_count: 2,
      delete_family_revision: "rev_a9f1c2e0",
      pending_permission_count: 0,
      pending_clarify_count: 0,
      subagent_summary: {
        live: 1,
        total: 2,
        failed: 0,
        attention: 1,
        most_urgent: "sub-lock-audit",
      },
      archived_at: null,
      created_at: "2026-12-18T15:10:00Z",
      updated_at: "2026-12-18T15:20:10Z",
      switched_from_agent: null,
      busy_switch_refusal:
        "Another session or subagent is still running for this conversation. Try again when it stops.",
      mcp_summary: SIDE_MCP_SUMMARY_ATTENTION,
      mcp_data: SIDE_MCP_DATA_WITH_ISSUE,
      queued_prompts: [],
      subagents: DELEGATED_SUBAGENT_RECORDS,
      messages: [
        {
          id: "m-lock-1",
          role: "user",
          text: "Audit the outer conversation lock ordering between `PromoteSide` and parent `DeleteWithChildren`, and spin up a subagent to verify the `EXPLAIN QUERY PLAN` on `(invoice_id, created_at DESC)`.",
          timestamp: "12:11",
          attachments: [SAMPLE_ATTACHMENTS[0]!],
        },
        {
          id: "m-lock-2",
          role: "assistant",
          text: "The outer multi-key lock order is deadlock-free as long as `lifecycleMu` is never held across `Stop`. I delegated two subagents: the `session_derivations` scan finished clean, and the SQLite `EXPLAIN QUERY PLAN` check is waiting on your approval below.",
          timestamp: "12:16",
          subagentIds: ["sub-lock-audit", "sub-migration-check"],
        },
      ],
    },
    {
      id: "sess-side-backfill",
      name: "Backfill WAL contention",
      agent_name: "general",
      runtime: { ...DEFAULT_MAIN_RUNTIME },
      speed: "fast",
      state: "active",
      badge: "running",
      prompting: true,
      has_failure: false,
      last_reply_revision: 3,
      owned_subagent_count: 1,
      delete_family_revision: "rev_b72d4401",
      pending_permission_count: 0,
      pending_clarify_count: 0,
      subagent_summary: {
        live: 1,
        total: 1,
        failed: 0,
        attention: 0,
        most_urgent: "sub-native-explore",
      },
      archived_at: null,
      created_at: "2026-12-18T15:14:00Z",
      updated_at: "2026-12-18T15:20:02Z",
      switched_from_agent: null,
      busy_switch_refusal: "Wait for the current turn to finish before switching agents.",
      mcp_summary: SIDE_MCP_SUMMARY_HEALTHY,
      mcp_data: SIDE_MCP_DATA_HEALTHY,
      queued_prompts: [],
      subagents: NATIVE_SUBAGENT_RECORDS,
      messages: [
        {
          id: "m-wal-1",
          role: "user",
          text: "Does the dual-read backfill risk SQLITE_BUSY spikes when WAL auto-checkpoint triggers mid-batch?",
          timestamp: "12:14",
        },
        {
          id: "m-wal-2",
          role: "assistant",
          text: "Batching 500 rows per transaction with `PRAGMA busy_timeout = 5000` keeps write locks under 6 ms. Checking the store integration tests with an explore subagent now…",
          timestamp: "12:18",
          subagentIds: ["sub-native-explore"],
        },
      ],
    },
    {
      id: "sess-side-rollback",
      name: "Rollback plan if dual-read diverges",
      agent_name: "architect",
      runtime: { ...ARCHITECT_DEFAULT_RUNTIME },
      speed: "normal",
      state: "active",
      badge: "done",
      prompting: false,
      has_failure: false,
      last_reply_revision: 6,
      owned_subagent_count: 0,
      delete_family_revision: "rev_c41e8802",
      pending_permission_count: 0,
      pending_clarify_count: 0,
      subagent_summary: null,
      archived_at: null,
      created_at: "2026-12-18T15:02:00Z",
      updated_at: "2026-12-18T15:19:15Z",
      switched_from_agent: null,
      busy_switch_refusal: null,
      mcp_summary: SIDE_MCP_SUMMARY_HEALTHY,
      mcp_data: SIDE_MCP_DATA_HEALTHY,
      queued_prompts: [],
      subagents: [],
      messages: [
        {
          id: "m-rb-1",
          role: "user",
          text: "Draft the exact rollback checklist if dual-read checksums diverge in staging.",
          timestamp: "12:03",
        },
        {
          id: "m-rb-2",
          role: "assistant",
          text: "Here is the zero-loss rollback sequence you can paste straight into the main session:\n\n1. Flip `dual_read_enabled = false` in config without dropping the new nullable columns (`promoted_at`, `promoted_from_parent_id`, `promoted_generation`).\n2. Capture the mismatching `invoice_id` rows from `ledger_diff_log` before clearing the staging watermark.\n3. Keep the `(invoice_id, created_at DESC)` index in place—it is strictly additive and speeds up legacy reads too.",
          timestamp: "12:19",
        },
      ],
    },
    {
      id: "sess-side-timeout",
      name: "Staging seed timeout trace",
      agent_name: "sql-analyst",
      runtime: defaultRuntimeForAgent("sql-analyst"),
      speed: "normal",
      state: "active",
      badge: "failed",
      prompting: false,
      has_failure: true,
      last_reply_revision: 2,
      owned_subagent_count: 0,
      delete_family_revision: "rev_d10f9210",
      pending_permission_count: 0,
      pending_clarify_count: 0,
      subagent_summary: null,
      archived_at: null,
      created_at: "2026-12-18T14:52:00Z",
      updated_at: "2026-12-18T15:08:00Z",
      switched_from_agent: null,
      busy_switch_refusal: null,
      mcp_summary: SIDE_MCP_SUMMARY_ATTENTION,
      mcp_data: SIDE_MCP_DATA_WITH_ISSUE,
      queued_prompts: [],
      subagents: [],
      messages: [
        {
          id: "m-err-1",
          role: "user",
          text: "Why did the 50k staging seed script time out after 30s?",
          timestamp: "11:53",
        },
        {
          id: "m-err-2",
          role: "assistant",
          text: "The provider runtime exited unexpectedly (`context deadline exceeded` while opening `sqlite-inspector`). Send another message or check the MCP server status below to retry.",
          timestamp: "12:08",
        },
      ],
    },
    {
      id: "sess-side-stopped",
      name: "Compare Go 1.24 mutex profiling",
      agent_name: "general",
      runtime: { ...DEFAULT_MAIN_RUNTIME },
      speed: "normal",
      state: "stopped",
      badge: "stopped",
      prompting: false,
      has_failure: false,
      last_reply_revision: 1,
      owned_subagent_count: 0,
      delete_family_revision: "rev_e551a009",
      pending_permission_count: 0,
      pending_clarify_count: 0,
      subagent_summary: null,
      archived_at: null,
      created_at: "2026-12-18T14:30:00Z",
      updated_at: "2026-12-18T14:55:00Z",
      switched_from_agent: null,
      busy_switch_refusal: null,
      mcp_summary: SIDE_MCP_SUMMARY_HEALTHY,
      mcp_data: SIDE_MCP_DATA_HEALTHY,
      queued_prompts: [],
      subagents: [],
      messages: [
        {
          id: "m-stop-1",
          role: "user",
          text: "Show how `runtime.SetMutexProfileFraction` captures contention on `conversationLocks`.",
          timestamp: "11:31",
        },
        {
          id: "m-stop-2",
          role: "assistant",
          text: "Stopped before writing the pprof snippet. Sending a follow-up message resumes this side chat with its existing context.",
          timestamp: "11:55",
        },
      ],
    },
  ];
}

export function createInitialClosedSides(): SideChatV2Item[] {
  return [
    {
      id: "sess-side-closed-1",
      name: "Check Goose down-migration policy",
      agent_name: "architect",
      runtime: { ...ARCHITECT_DEFAULT_RUNTIME },
      speed: "normal",
      state: "stopped",
      badge: "done",
      prompting: false,
      has_failure: false,
      last_reply_revision: 3,
      owned_subagent_count: 1,
      delete_family_revision: "rev_closed_01",
      pending_permission_count: 0,
      pending_clarify_count: 0,
      subagent_summary: null,
      archived_at: "2026-12-18T14:40:00Z",
      created_at: "2026-12-18T14:15:00Z",
      updated_at: "2026-12-18T14:40:00Z",
      switched_from_agent: null,
      busy_switch_refusal: null,
      mcp_summary: SIDE_MCP_SUMMARY_HEALTHY,
      mcp_data: SIDE_MCP_DATA_HEALTHY,
      queued_prompts: [],
      subagents: [],
      messages: [
        {
          id: "m-cl-1",
          role: "user",
          text: "Do we ship down migrations for embedded Goose SQLite files?",
          timestamp: "11:15",
        },
        {
          id: "m-cl-2",
          role: "assistant",
          text: "No—SD-013 Regime 1 migrations are strictly append-only and lossless with nullable defaults.",
          timestamp: "11:20",
        },
      ],
    },
    {
      id: "sess-side-closed-2",
      name: "Verify idempotency key fingerprint hash",
      agent_name: "reviewer",
      runtime: { ...REVIEWER_DEFAULT_RUNTIME },
      speed: "normal",
      state: "stopped",
      badge: "done",
      prompting: false,
      has_failure: false,
      last_reply_revision: 2,
      owned_subagent_count: 0,
      delete_family_revision: "rev_closed_02",
      pending_permission_count: 0,
      pending_clarify_count: 0,
      subagent_summary: null,
      archived_at: "2026-12-18T13:50:00Z",
      created_at: "2026-12-18T13:30:00Z",
      updated_at: "2026-12-18T13:50:00Z",
      switched_from_agent: null,
      busy_switch_refusal: null,
      mcp_summary: SIDE_MCP_SUMMARY_HEALTHY,
      mcp_data: SIDE_MCP_DATA_HEALTHY,
      queued_prompts: [],
      subagents: [],
      messages: [
        {
          id: "m-cl-3",
          role: "user",
          text: "Does omitting `agent_name` and `runtime` keep the v1 idempotency hash byte-identical?",
          timestamp: "10:30",
        },
        {
          id: "m-cl-4",
          role: "assistant",
          text: "Yes, omitted v2 fields serialize identically to v1 so existing clients never hit false `idempotency_conflict`.",
          timestamp: "10:35",
        },
      ],
    },
  ];
}

const OVERFLOW_TITLES = [
  "Audit attachment retention pin race",
  "Check SQLite WAL frame limit",
  "Verify SSE replay cursor on reconnect",
  "Compare Sonnet vs Astra on Go tests",
  "Inspect OpenAPI nullable date fields",
  "Review /btw command availability",
  "Check cascade stop order on archive",
  "Validate 64-char rename limit",
  "Profile transcript virtualizer scroll",
  "Confirm keyboard F2 tab focus",
  "Audit provider-native subagent controls",
  "Verify promoted session depthDelta",
  "Test empty draft tab deduplication",
  "Inspect busy_timeout retry jitter",
  "Check MCP reload failure banner",
  "Verify dark/light contrast on unread dot",
  "Audit legacy provenance child preservation",
  "Check 2,000-char quote truncation",
  "Review delete partial error payload",
] as const;

export function createOverflowOpenSides(): SideChatV2Item[] {
  const base = createInitialOpenSides();
  const extra = OVERFLOW_TITLES.map((title, index): SideChatV2Item => {
    const agent = SIDE_AGENTS[index % SIDE_AGENTS.length]!.name;
    const isUnread = index % 4 === 0;
    const isRunning = index === 1 || index === 7;
    return {
      id: `sess-side-overflow-${String(index + 1).padStart(2, "0")}`,
      name: title,
      agent_name: agent,
      runtime: defaultRuntimeForAgent(agent),
      speed: "normal",
      state: "active",
      badge: isRunning ? "running" : "done",
      prompting: isRunning,
      has_failure: false,
      last_reply_revision: isUnread ? 5 : 2,
      owned_subagent_count: index % 5 === 0 ? 1 : 0,
      delete_family_revision: `rev_ov_${index + 1}`,
      pending_permission_count: 0,
      pending_clarify_count: 0,
      subagent_summary: null,
      archived_at: null,
      created_at: `2026-12-18T14:${String(10 + index).padStart(2, "0")}:00Z`,
      updated_at: `2026-12-18T15:${String(index).padStart(2, "0")}:00Z`,
      switched_from_agent: null,
      busy_switch_refusal: null,
      mcp_summary: SIDE_MCP_SUMMARY_HEALTHY,
      mcp_data: SIDE_MCP_DATA_HEALTHY,
      queued_prompts: [],
      subagents: [],
      messages: [
        {
          id: `ov-m-${index}-1`,
          role: "user",
          text: `${title} — give me a concise verdict.`,
          timestamp: "11:40",
        },
        {
          id: `ov-m-${index}-2`,
          role: "assistant",
          text: `Verified **${title}**: implementation aligns with the Side Chat v2 contract with no blocking regressions.`,
          timestamp: "11:42",
        },
      ],
    };
  });
  return [...base, ...extra];
}

export function createEmptyDraftTab(
  draftId: string,
  overrides: Partial<SideDraftTab> = {}
): SideDraftTab {
  return {
    id: draftId,
    text: "",
    agentName: "general",
    runtime: { ...DEFAULT_MAIN_RUNTIME },
    speed: "normal",
    attachments: [],
    openingError: null,
    openingPending: false,
    ...overrides,
  };
}

/** Seeded seen revisions: `sess-side-rollback` (rev 6) starts unseen (seen=2) so it renders the unread dot. */
export function createInitialSeenRevisions(
  sides: readonly SideChatV2Item[]
): Record<string, number> {
  const seen: Record<string, number> = {};
  for (const side of sides) {
    if (side.id === "sess-side-rollback") {
      seen[side.id] = 2;
    } else if (side.id.startsWith("sess-side-overflow-") && side.last_reply_revision === 5) {
      seen[side.id] = 2;
    } else {
      seen[side.id] = side.last_reply_revision;
    }
  }
  return seen;
}
