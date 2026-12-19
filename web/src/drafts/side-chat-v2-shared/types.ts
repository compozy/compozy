import type { StateGlyphState } from "@compozy/ui";

import type { RuntimeSpeed } from "@/lib/api-contract";
import type { RuntimeSelectorValue } from "@/systems/runtime/components/runtime-selector";
import type { SessionMCPResponse } from "@/systems/session/adapters/session-mcp-api";
import type { SubagentView } from "@/systems/session/components/subagents/types";
import type { SessionMCPSummary } from "@/systems/session/lib/session-mcp-view";
import type { PermissionRequest } from "@/systems/session/types";

export interface SideChatStagedAttachment {
  localId: string;
  serverId: string;
  name: string;
  mimeType: string;
  bytes: number;
  state: "ready" | "uploading" | "error";
  error?: string;
}

export interface SideChatMessage {
  id: string;
  role: "user" | "assistant";
  text: string;
  timestamp: string;
  attachments?: readonly SideChatStagedAttachment[];
  subagentIds?: readonly string[];
  switchedFromAgent?: string;
}

export interface SideChatClarificationRequest {
  id: string;
  question: string;
  description: string;
  options: readonly {
    id: string;
    label: string;
    detail?: string;
    recommended?: boolean;
  }[];
  answeredOptionId?: string | null;
}

export interface SideChatSubagentRecord {
  view: SubagentView;
  messages: readonly SideChatMessage[];
  pendingPermission?: PermissionRequest | null;
  pendingClarification?: SideChatClarificationRequest | null;
  observedSteps?: readonly {
    id: string;
    tool: string;
    detail: string;
    status: "done" | "running";
  }[];
}

export interface SideChatQueuedPrompt {
  id: string;
  text: string;
}

export interface SideChatSubagentSummary {
  live: number;
  total: number;
  failed: number;
  attention: number;
  most_urgent: string;
}

export interface SideChatV2Item {
  id: string;
  name: string;
  agent_name: string;
  runtime: RuntimeSelectorValue;
  speed: RuntimeSpeed;
  state: "active" | "stopped";
  badge:
    | "running"
    | "waiting-for-auth"
    | "waiting-for-input"
    | "needs-attention"
    | "done"
    | "failed"
    | "stopped";
  prompting: boolean;
  has_failure: boolean;
  last_reply_revision: number;
  owned_subagent_count: number;
  delete_family_revision: string;
  pending_permission_count: number;
  pending_clarify_count: number;
  subagent_summary: SideChatSubagentSummary | null;
  archived_at: string | null;
  created_at: string;
  updated_at: string;
  switched_from_agent?: string | null;
  busy_switch_refusal?: string | null;
  messages: readonly SideChatMessage[];
  subagents: readonly SideChatSubagentRecord[];
  mcp_summary: SessionMCPSummary;
  mcp_data: SessionMCPResponse;
  queued_prompts: readonly SideChatQueuedPrompt[];
}

export interface SideDraftTab {
  id: string;
  text: string;
  agentName: string;
  runtime: RuntimeSelectorValue;
  speed: RuntimeSpeed;
  attachments: readonly SideChatStagedAttachment[];
  openingError: string | null;
  openingPending: boolean;
  quotedFromMain?: boolean;
}

export type SideTabSelection = { kind: "side"; id: string } | { kind: "draft"; draftId: string };

export type SideTabVisualState = "needs_you" | "running" | "failed" | "unread" | "stopped" | "idle";

export interface SideTabSignal {
  kind: SideTabVisualState;
  label: string;
  glyph: StateGlyphState | null;
  unreadDot: boolean;
}

/**
 * Canonical 6-level tab status priority from `_uiux.md` §Signal & State Mapping:
 * `needs_you` > `running` > `failed` > `unread` > `stopped` > `idle`.
 */
export function resolveSideTabSignal(
  side: SideChatV2Item,
  seenReplyRevision: number,
  isActiveVisible: boolean
): SideTabSignal {
  const needsYou =
    side.pending_permission_count > 0 ||
    side.pending_clarify_count > 0 ||
    side.badge === "waiting-for-auth" ||
    side.badge === "waiting-for-input" ||
    side.badge === "needs-attention" ||
    (side.subagent_summary?.attention ?? 0) > 0;
  if (needsYou) {
    return { kind: "needs_you", label: "Needs you", glyph: "attention", unreadDot: false };
  }

  const running =
    side.prompting || side.badge === "running" || (side.subagent_summary?.live ?? 0) > 0;
  if (running) {
    return { kind: "running", label: "Working", glyph: "running", unreadDot: false };
  }

  const failed = side.has_failure || side.badge === "failed";
  if (failed) {
    return { kind: "failed", label: "Failed", glyph: "failed", unreadDot: false };
  }

  const unread = !isActiveVisible && side.last_reply_revision > seenReplyRevision;
  if (unread) {
    return { kind: "unread", label: "Unread reply", glyph: null, unreadDot: true };
  }

  const stopped = side.state === "stopped" || side.badge === "stopped";
  if (stopped) {
    return { kind: "stopped", label: "Stopped", glyph: "stopped", unreadDot: false };
  }

  return { kind: "idle", label: "Idle", glyph: null, unreadDot: false };
}

export interface MainTranscriptTurn {
  id: string;
  role: "user" | "assistant";
  text: string;
  selectableExcerpt?: string;
}
