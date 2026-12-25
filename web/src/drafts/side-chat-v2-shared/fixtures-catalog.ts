import type { AgentPayload } from "@/systems/agent/types";
import type {
  RuntimeACPOption,
  RuntimeModelOption,
  RuntimeProviderOption,
  RuntimeSelectorValue,
} from "@/systems/runtime/components/runtime-selector";
import type { SessionMCPResponse } from "@/systems/session/adapters/session-mcp-api";
import type { SessionMCPSummary } from "@/systems/session/lib/session-mcp-view";

import type { MainTranscriptTurn, SideChatStagedAttachment } from "./types";

export const MAIN_SESSION_ID = "sess-7f2a91c04b1e";
export const MAIN_SESSION_TITLE = "Migrate ledger entries to SQLite";
export const MAIN_PROJECT_NAME = "compozy";
export const MAIN_WORKTREE_NAME = "feat/ledger-dual-read";

export const DEFAULT_MAIN_RUNTIME: RuntimeSelectorValue = {
  provider: "claude",
  model: "claude-opus-5-5",
  reasoning_effort: "high",
  acp_options: [{ id: "mode", value_id: "default" }],
};

export const REVIEWER_DEFAULT_RUNTIME: RuntimeSelectorValue = {
  provider: "codex",
  model: "gpt-6-astra",
  reasoning_effort: "xhigh",
  acp_options: [{ id: "mode", value_id: "review" }],
};

export const ARCHITECT_DEFAULT_RUNTIME: RuntimeSelectorValue = {
  provider: "claude",
  model: "claude-sonnet-5-5",
  reasoning_effort: "medium",
  acp_options: [{ id: "mode", value_id: "default" }],
};

export const SIDE_RUNTIME_PROVIDERS: RuntimeProviderOption[] = [
  { id: "claude", name: "Claude", runtime_provider: "claude", harness: "acp" },
  { id: "codex", name: "Codex", runtime_provider: "codex", harness: "acp" },
  { id: "cursor", name: "Cursor", runtime_provider: "cursor", harness: "acp" },
];

export const SIDE_RUNTIME_MODELS: RuntimeModelOption[] = [
  {
    id: "claude-opus-5-5",
    provider: "claude",
    name: "Claude Opus 5.5",
    featured: true,
    efforts: ["low", "medium", "high"],
    default_effort: "high",
    availability: "live",
    curated: true,
    supports_tools: true,
    configurations: [{ fast: true }],
  },
  {
    id: "claude-sonnet-5-5",
    provider: "claude",
    name: "Claude Sonnet 5.5",
    featured: true,
    efforts: ["low", "medium", "high"],
    default_effort: "medium",
    availability: "live",
    curated: true,
    supports_tools: true,
    configurations: [{ fast: true }],
  },
  {
    id: "gpt-6-astra",
    provider: "codex",
    name: "GPT-6 Astra",
    featured: true,
    efforts: ["low", "medium", "high", "xhigh"],
    default_effort: "high",
    availability: "live",
    curated: true,
    supports_tools: true,
    configurations: [{ fast: true }],
  },
  {
    id: "cursor-composer-2",
    provider: "cursor",
    name: "Composer 2",
    featured: true,
    efforts: ["low", "medium", "high"],
    default_effort: "medium",
    availability: "live",
    curated: true,
    supports_tools: true,
  },
];

export function sideModelName(id: string) {
  return SIDE_RUNTIME_MODELS.find(model => model.id === id)?.name ?? "Default model";
}

export const SIDE_RUNTIME_ACP_OPTIONS: RuntimeACPOption[] = [
  {
    id: "mode",
    label: "Session mode",
    description: "Choose when the agent can edit files.",
    category: "mode",
    kind: "select",
    current_value_id: "default",
    values: [
      { value: "default", label: "Ask before writes" },
      { value: "review", label: "Read-only review" },
      { value: "auto", label: "Auto-approve workspace edits" },
    ],
  },
];

export const SIDE_AGENTS: AgentPayload[] = [
  {
    name: "general",
    display_name: "General",
    provider: "claude",
    model: "claude-opus-5-5",
    description: "Handles general engineering questions.",
    category_path: ["Engineering"],
    appearance: { version: 1, avatar: "generated", seed: "general" },
  },
  {
    name: "reviewer",
    display_name: "Code Reviewer",
    provider: "codex",
    model: "gpt-6-astra",
    description: "Reviews concurrent changes and database queries.",
    category_path: ["Engineering"],
    appearance: { version: 1, avatar: "generated", seed: "reviewer" },
  },
  {
    name: "architect",
    display_name: "Schema Architect",
    provider: "claude",
    model: "claude-sonnet-5-5",
    description: "Plans database changes that preserve existing data.",
    category_path: ["Architecture"],
    appearance: { version: 1, avatar: "generated", seed: "architect" },
  },
  {
    name: "sql-analyst",
    display_name: "SQLite Analyst",
    provider: "cursor",
    model: "cursor-composer-2",
    description: "Checks how SQLite uses indexes.",
    category_path: ["Data"],
    appearance: { version: 1, avatar: "generated", seed: "sql-analyst" },
  },
] as unknown as AgentPayload[];

export function defaultRuntimeForAgent(agentName: string): RuntimeSelectorValue {
  if (agentName === "reviewer") return { ...REVIEWER_DEFAULT_RUNTIME };
  if (agentName === "architect") return { ...ARCHITECT_DEFAULT_RUNTIME };
  if (agentName === "sql-analyst") {
    return {
      provider: "cursor",
      model: "cursor-composer-2",
      reasoning_effort: "medium",
      acp_options: [{ id: "mode", value_id: "review" }],
    };
  }
  return { ...DEFAULT_MAIN_RUNTIME };
}

export function agentDisplayLabel(agentName: string): string {
  const found = SIDE_AGENTS.find(agent => agent.name === agentName);
  return found?.display_name ?? agentName;
}

export const SIDE_MCP_SUMMARY_HEALTHY: SessionMCPSummary = {
  usable: 3,
  attention: 0,
  pending_reload: false,
};

export const SIDE_MCP_SUMMARY_ATTENTION: SessionMCPSummary = {
  usable: 2,
  attention: 1,
  pending_reload: false,
};

export const SIDE_MCP_DATA_HEALTHY: SessionMCPResponse = {
  runtime: "claude",
  runtime_display_name: "Claude Code",
  pending_reload: false,
  compozy_servers: [
    { name: "sqlite-inspector", owner: "", state: "ready", tool_count: 8 },
    { name: "github", owner: "", state: "ready", tool_count: 14 },
    { name: "context7", owner: "", state: "ready", tool_count: 4 },
  ],
  runtime_servers: {
    runtime_mcp: "enabled",
    servers: [{ name: "claude-ide", state: "loaded_by_runtime" }],
  },
} as unknown as SessionMCPResponse;

export const SIDE_MCP_DATA_WITH_ISSUE: SessionMCPResponse = {
  runtime: "codex",
  runtime_display_name: "Codex",
  pending_reload: false,
  compozy_servers: [
    {
      name: "sqlite-inspector",
      owner: "",
      state: "failed",
      tool_count: 0,
      error: "The server did not respond within five seconds.",
    },
    { name: "github", owner: "", state: "ready", tool_count: 14 },
    { name: "linear", owner: "", state: "ready", tool_count: 11 },
  ],
  runtime_servers: {
    runtime_mcp: "enabled",
    servers: [{ name: "codex-fs", state: "loaded_by_runtime" }],
  },
} as unknown as SessionMCPResponse;

export const SAMPLE_ATTACHMENTS: readonly SideChatStagedAttachment[] = [
  {
    localId: "loc-att-lock-trace",
    serverId: "att_8e91f0c4a21b",
    name: "sqlite-lock-trace.log",
    mimeType: "text/plain",
    bytes: 18_420,
    state: "ready",
  },
  {
    localId: "loc-att-schema-diff",
    serverId: "att_2d74b9e1f038",
    name: "migration-042.sql",
    mimeType: "application/sql",
    bytes: 4_120,
    state: "ready",
  },
  {
    localId: "loc-att-flamegraph",
    serverId: "att_7c31a5d902fe",
    name: "wal-checkpoint-flame.png",
    mimeType: "image/png",
    bytes: 214_800,
    state: "ready",
  },
];

export const MAIN_TRANSCRIPT_TURNS: readonly MainTranscriptTurn[] = [
  {
    id: "main-1",
    role: "user",
    text: "Move ledger entries to SQLite without downtime. Keep both read paths active until the results match.",
  },
  {
    id: "main-2",
    role: "assistant",
    text: "The migration is ready. I checked two risks before switching reads.\n\n1. Taking locks in the same order prevents a deadlock when someone promotes a side chat while another person deletes its parent.\n\n2. The new index returns invoices in date order. Even during the backfill, 99% of reads took less than 4 ms.",
    selectableExcerpt:
      "Taking locks in the same order prevents a deadlock when someone promotes a side chat while another person deletes its parent.",
  },
  {
    id: "main-3",
    role: "user",
    text: "Keep both read paths in place while I check the lock order and backfill cost.",
  },
  {
    id: "main-4",
    role: "assistant",
    text: "I’m comparing the results from both paths now. I’ll flag any invoices that differ.",
  },
];
