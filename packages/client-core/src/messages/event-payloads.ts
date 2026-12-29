/**
 * The payloads of the session's transcript data parts (`data-compozy-*`). The generated schema
 * types a message part as open JSON, so these shapes state what the daemon writes into it.
 */
import type { components } from "@compozy/client";

import type { ToolCardDetails, ToolEntryRevision } from "./tool-details";

export type ToolArtifactRef = components["schemas"]["ArtifactRef"];

export interface ToolMetadata {
  details?: ToolCardDetails;
  toolRevision?: ToolEntryRevision;
  canonicalToolId?: string;
  toolCategory?: string;
  toolKind?: string;
  mcpServer?: string;
  mcpTool?: string;
  toolTarget?: string;
  toolVisibility?: string;
  toolOutcome?: string;
  parentToolCallId?: string;
  toolIdentityStrength?: number;
  toolPresentation?: { source: string; label?: string; preview?: string };
}

/** One image of a tool output. `digest` is the SHA-256 of the bytes and their address. */
export interface ToolImageRef {
  mime: string;
  bytes: number;
  digest: string;
}

export interface ToolUseResult {
  stdout?: string;
  stderr?: string;
  filePath?: string;
  content?: string;
  structuredPatch?: unknown[];
  error?: string;
  preview?: string;
  truncated?: boolean;
  artifacts?: ToolArtifactRef[];
  images?: ToolImageRef[];
  rawOutput?: unknown;
}

export interface TokenUsagePayload {
  meta?: Record<string, unknown>;
  sequence?: number;
  turn_id?: string;
  input_tokens?: number;
  output_tokens?: number;
  total_tokens?: number;
  thought_tokens?: number;
  cache_read_tokens?: number;
  cache_write_tokens?: number;
  context_used?: number;
  context_size?: number;
  cost_amount?: number;
  cost_currency?: string;
  timestamp?: string;
}

export interface RuntimeActivityPayload {
  turn_id?: string;
  turn_source?: string;
  turn_started_at?: string | null;
  deadline_at?: string | null;
  last_activity_at?: string | null;
  last_activity_kind?: string;
  last_activity_detail?: string;
  current_tool?: string;
  tool_call_id?: string;
  last_progress_at?: string | null;
  iteration_current?: number;
  iteration_max?: number;
  idle_seconds?: number;
  elapsed_ms: number;
  elapsed_seconds?: number;
}

export interface PromptDeliveryPayload {
  turn_id: string;
  sent_at: string;
  estimate: string;
  /** `null` when the delivery sent no sections (a literal maintenance prompt). */
  spans: Array<{
    key: string;
    kind: string;
    bytes: number;
    tokens?: number | null;
    delivery?: string;
    name?: string;
    unchanged?: boolean;
    startup_dedup?: boolean;
    hook_modified?: boolean;
  }> | null;
}

export interface AgentEventPayload extends ToolMetadata {
  provider_tool_call_id?: string;
  original_denial_actor?: string;
  type: string;
  session_id?: string;
  turn_id?: string;
  message_id?: string;
  request_id?: string;
  timestamp?: string;
  text?: string;
  title?: string;
  tool_call_id?: string;
  stop_reason?: string;
  action?: string;
  resource?: string;
  decision?: string;
  /** Who settled a permission ask: `operator`, `timeout`, `policy`, `rule`, `repeat_denied`, … */
  resolved_by?: string;
  /** The agent that settled the ask. Absent for a person and in an old record. */
  resolver?: components["schemas"]["InteractionResolver"];
  error?: string;
  failure?: components["schemas"]["SessionFailurePayload"];
  provider_error?: components["schemas"]["ProviderErrorDiagnostic"] | null;
  usage?: TokenUsagePayload;
  delivery?: PromptDeliveryPayload;
  runtime?: RuntimeActivityPayload;
  marker?: components["schemas"]["TranscriptMarkerPayload"];
  goal?: components["schemas"]["GoalPromptMeta"];
  /** The images that a page read with `tool_images=reference` took out of `raw`. */
  tool_images?: ToolImageRef[];
  raw?: unknown;
}

export interface CompozyPermissionData extends AgentEventPayload {
  request_id: string;
  raw?: Record<string, unknown>;
}

/** An always-on agent's report, carried by a `data-compozy-report` transcript part. */
export interface SessionReportData {
  report_id: string;
  instance_id: string;
  kind: string;
  payload: unknown;
  created_at: string;
}

/**
 * One observed agent compaction, carried by a `data-compozy-compaction` transcript
 * part (`internal/transcript/projection_compaction.go`). `status` is
 * `in_progress | completed | failed | cancelled` or a vendor value passed through
 * verbatim; the item updates in place under the same `compaction_id`.
 */
export interface SessionCompactionItemData {
  kind: "compaction";
  compaction_id: string;
  status: string;
  summary?: string;
  error?: string;
  started_at: string;
  ended_at?: string;
}
