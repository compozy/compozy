import {
  isSubagentLive,
  isSubagentStoppable,
  subagentCounts,
} from "@/systems/session/components/subagents/subagent-format";
import type { RuntimeSpeed } from "@/lib/api-contract";
import type { RuntimeSelectorValue } from "@/systems/runtime/components/runtime-selector";

import {
  DEFAULT_MAIN_RUNTIME,
  SAMPLE_ATTACHMENTS,
  SIDE_MCP_DATA_HEALTHY,
  SIDE_MCP_SUMMARY_HEALTHY,
  agentDisplayLabel,
  defaultRuntimeForAgent,
  sideModelName,
} from "./fixtures-catalog";
import {
  resolveSideTabSignal,
  type SideChatStagedAttachment,
  type SideChatV2Item,
  type SideChatSubagentRecord,
  type SideDraftTab,
  type SideTabSelection,
} from "./types";

export interface SideChatSummaryStats {
  openCount: number;
  attention: boolean;
  attentionCount: number;
  runningCount: number;
  unreadCount: number;
}

export function summarizeSideChats(input: {
  openSides: readonly SideChatV2Item[];
  panelOpen: boolean;
  subagentDrillIn: { sideId: string; subagentId: string } | null;
  selection: SideTabSelection | null;
  seenRevisions: Readonly<Record<string, number>>;
}): SideChatSummaryStats {
  let attentionCount = 0;
  let runningCount = 0;
  let unreadCount = 0;
  const activeId = input.selection?.kind === "side" ? input.selection.id : null;
  for (const side of input.openSides) {
    const isActiveVisible = input.panelOpen && !input.subagentDrillIn && activeId === side.id;
    const signal = resolveSideTabSignal(side, input.seenRevisions[side.id] ?? 0, isActiveVisible);
    if (signal.kind === "needs_you") attentionCount += 1;
    else if (signal.kind === "running") runningCount += 1;
    else if (signal.kind === "unread") unreadCount += 1;
  }
  return {
    openCount: input.openSides.length,
    attention: attentionCount > 0,
    attentionCount,
    runningCount,
    unreadCount,
  };
}

export function formatAttachmentBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function isDraftEmpty(draft: SideDraftTab): boolean {
  return (
    draft.text.trim() === "" &&
    draft.attachments.length === 0 &&
    draft.agentName === "general" &&
    draft.runtime.provider === DEFAULT_MAIN_RUNTIME.provider &&
    draft.runtime.model === DEFAULT_MAIN_RUNTIME.model &&
    draft.openingError === null
  );
}

export function formatQuotedExcerpt(excerpt: string): string {
  const capped = excerpt.length > 2000 ? `${excerpt.slice(0, 1999)}…` : excerpt;
  return `${capped
    .split("\n")
    .map(line => `> ${line}`)
    .join("\n")}\n\n`;
}

export function nextSampleAttachment(
  existing: readonly SideChatStagedAttachment[],
  prefix: string,
  id: string
): SideChatStagedAttachment {
  const unused = SAMPLE_ATTACHMENTS.find(
    sample => !existing.some(item => item.localId === sample.localId)
  );
  if (unused) return unused;
  return {
    localId: `loc-${prefix}-${id}`,
    serverId: `att_${prefix}_${id}`,
    name: `trace-${existing.length + 1}.log`,
    mimeType: "text/plain",
    bytes: 6_420,
    state: "ready",
  };
}

export function buildCreatedSideItem(input: {
  id: string;
  title: string;
  agentName: string;
  runtime: RuntimeSelectorValue;
  speed: RuntimeSpeed;
  userText: string;
  assistantText: string;
  attachments: readonly SideChatStagedAttachment[];
}): SideChatV2Item {
  const now = new Date().toISOString();
  return {
    id: input.id,
    name: input.title,
    agent_name: input.agentName,
    runtime: { ...input.runtime },
    speed: input.speed,
    state: "active",
    badge: "done",
    prompting: false,
    has_failure: false,
    last_reply_revision: 1,
    owned_subagent_count: 0,
    delete_family_revision: `rev_${input.id}`,
    pending_permission_count: 0,
    pending_clarify_count: 0,
    subagent_summary: null,
    archived_at: null,
    created_at: now,
    updated_at: now,
    switched_from_agent: null,
    busy_switch_refusal: null,
    mcp_summary: SIDE_MCP_SUMMARY_HEALTHY,
    mcp_data: SIDE_MCP_DATA_HEALTHY,
    queued_prompts: [],
    subagents: [],
    messages: [
      {
        id: `${input.id}-u1`,
        role: "user",
        text: input.userText,
        timestamp: "12:22",
        attachments: input.attachments,
      },
      {
        id: `${input.id}-a1`,
        role: "assistant",
        text: input.assistantText,
        timestamp: "12:22",
      },
    ],
  };
}

export function buildDraftSideItem(id: string, draft: SideDraftTab): SideChatV2Item {
  const title =
    draft.text.trim().replace(/^>\s*/gm, "").split("\n")[0]?.slice(0, 48).trim() ||
    draft.attachments[0]?.name ||
    "Side chat";
  const userText =
    draft.text.trim() ||
    `[${draft.attachments.length} attachment${draft.attachments.length === 1 ? "" : "s"}]`;
  const assistantText = `**${agentDisplayLabel(draft.agentName)}** is reviewing your question with ${sideModelName(draft.runtime.model)}.`;
  return buildCreatedSideItem({
    id,
    title,
    agentName: draft.agentName,
    runtime: draft.runtime,
    speed: draft.speed,
    userText,
    assistantText,
    attachments: draft.attachments,
  });
}

function stopDelegatedRecord(record: SideChatSubagentRecord): SideChatSubagentRecord {
  if (!isSubagentStoppable(record.view)) return record;
  return settleRecord(record);
}

function settleRecord(record: SideChatSubagentRecord): SideChatSubagentRecord {
  return {
    ...record,
    pendingPermission: null,
    pendingClarification: null,
    view: { ...record.view, status: "canceled", child_activity: "stopped", progress: "" },
  };
}

export function stopSideSubagent(item: SideChatV2Item, subagentId: string): SideChatV2Item {
  const subagents = item.subagents.map(record =>
    record.view.id === subagentId ? stopDelegatedRecord(record) : record
  );
  const counts = subagentCounts(subagents.map(record => record.view));
  const settled = !item.prompting && counts.live === 0;
  return {
    ...item,
    subagents,
    subagent_summary: item.subagent_summary ? { ...item.subagent_summary, ...counts } : null,
    badge: settled ? "done" : item.badge,
    busy_switch_refusal: settled ? null : item.busy_switch_refusal,
  };
}

export function buildStoppedSideItem(item: SideChatV2Item): SideChatV2Item {
  return {
    ...item,
    state: "stopped",
    badge: "stopped",
    prompting: false,
    busy_switch_refusal: null,
    subagent_summary: item.subagent_summary
      ? { ...item.subagent_summary, live: 0, attention: 0 }
      : null,
    // Stopping the whole side chat stops every live subagent, provider-native ones included;
    // an individual Stop stays delegated-only (`stopSideSubagent`).
    subagents: item.subagents.map(record =>
      isSubagentLive(record.view.status) ? settleRecord(record) : record
    ),
  };
}

export function applyAgentSwitchToSide(
  item: SideChatV2Item,
  nextAgent: string,
  text: string
): SideChatV2Item {
  const prevAgent = item.agent_name;
  const nextRuntime = defaultRuntimeForAgent(nextAgent);
  return {
    ...item,
    agent_name: nextAgent,
    runtime: nextRuntime,
    state: "active",
    badge: "done",
    prompting: false,
    has_failure: false,
    switched_from_agent: prevAgent,
    last_reply_revision: item.last_reply_revision + 1,
    messages: [
      ...item.messages,
      {
        id: `sw-u-${item.messages.length}`,
        role: "user",
        text,
        timestamp: "12:23",
        switchedFromAgent: prevAgent,
      },
      {
        id: `sw-a-${item.messages.length + 1}`,
        role: "assistant",
        text: `**${agentDisplayLabel(nextAgent)}** is reviewing your message with ${sideModelName(nextRuntime.model)}.`,
        timestamp: "12:23",
      },
    ],
  };
}

export function applyReplyToSide(
  item: SideChatV2Item,
  text: string,
  attachments: readonly SideChatStagedAttachment[]
): SideChatV2Item {
  return {
    ...item,
    state: "active",
    badge: "done",
    has_failure: false,
    last_reply_revision: item.last_reply_revision + 1,
    messages: [
      ...item.messages,
      {
        id: `m-u-${item.messages.length}`,
        role: "user",
        text: text || `[${attachments.length} attachment${attachments.length === 1 ? "" : "s"}]`,
        timestamp: "12:23",
        attachments,
      },
      {
        id: `m-a-${item.messages.length + 1}`,
        role: "assistant",
        text: "I’ll check that next.",
        timestamp: "12:23",
      },
    ],
  };
}

export function applyMcpCheckToSide(item: SideChatV2Item, serverName: string): SideChatV2Item {
  const nextServers = item.mcp_data.compozy_servers.map(row =>
    row.name === serverName
      ? { ...row, state: "ready" as const, tool_count: row.tool_count || 8, error: undefined }
      : row
  );
  const attentionCount = nextServers.filter(
    row =>
      row.state === "failed" || row.state === "needs_sign_in" || row.state === "waiting_approval"
  ).length;
  const usableCount = nextServers.filter(row => row.state === "ready").length;
  return {
    ...item,
    mcp_summary: { ...item.mcp_summary, usable: usableCount, attention: attentionCount },
    mcp_data: { ...item.mcp_data, compozy_servers: nextServers },
  };
}

export function applySubagentPermissionToSide(
  side: SideChatV2Item,
  subagentId: string,
  decision: string
): SideChatV2Item {
  const approved = decision === "allow-once" || decision === "allow-always";
  const nextSubagents = side.subagents.map(record => {
    if (record.view.id !== subagentId) return record;
    return {
      ...record,
      pendingPermission: null,
      view: {
        ...record.view,
        status: approved ? ("completed" as const) : ("canceled" as const),
        child_activity: "idle" as const,
        progress: "",
        result_preview: approved
          ? "SQLite used the index without an extra sort."
          : "Permission declined.",
      },
      messages: [
        ...record.messages,
        {
          id: `sub-res-${record.messages.length}`,
          role: "assistant" as const,
          text: approved
            ? "SQLite used the new index without an extra sort. The median scan took 1.8 ms."
            : "I stopped before running the query.",
          timestamp: "12:24",
        },
      ],
    };
  });
  const remainingAttention = nextSubagents.filter(
    rec => rec.pendingPermission || rec.pendingClarification?.answeredOptionId === null
  ).length;
  return settleSideDecision(side, nextSubagents, remainingAttention, "waiting-for-input");
}

/**
 * A side chat after a subagent decision: live counts come from the records, as in
 * `stopSideSubagent`, and a settled side chat drops its busy switch refusal.
 */
function settleSideDecision(
  side: SideChatV2Item,
  subagents: SideChatSubagentRecord[],
  attention: number,
  waitingBadge: SideChatV2Item["badge"]
): SideChatV2Item {
  const counts = subagentCounts(subagents.map(record => record.view));
  const settled = !side.prompting && counts.live === 0 && attention === 0;
  return {
    ...side,
    badge: attention > 0 ? waitingBadge : "done",
    subagents,
    subagent_summary: side.subagent_summary
      ? { ...side.subagent_summary, ...counts, attention }
      : null,
    busy_switch_refusal: settled ? null : side.busy_switch_refusal,
  };
}

export function applySubagentClarificationToSide(
  side: SideChatV2Item,
  subagentId: string,
  optionId: string
): SideChatV2Item {
  const nextSubagents = side.subagents.map(record =>
    record.view.id !== subagentId || !record.pendingClarification
      ? record
      : {
          ...record,
          pendingClarification: { ...record.pendingClarification, answeredOptionId: optionId },
        }
  );
  const remainingAttention = nextSubagents.filter(
    rec =>
      rec.pendingPermission ||
      (rec.pendingClarification && !rec.pendingClarification.answeredOptionId)
  ).length;
  return settleSideDecision(side, nextSubagents, remainingAttention, side.badge);
}
