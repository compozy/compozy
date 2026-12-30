import { useAuiState } from "@assistant-ui/react";
import { use } from "react";

import { AgentMessageMark } from "@/systems/session/components/agent-messages/agent-message-mark";
import { resolveAgentMessageRow } from "./session-agent-message-parts";
import {
  AgentMessageIndexContext,
  AgentMessagesDrawerContext,
} from "@/systems/session/contexts/agent-messages-context-value";
import { SessionSentCard } from "@/systems/session/components/session-messages/session-sent-card";
import type { SessionSentReplyState } from "@/systems/session/components/session-messages/session-sent-card";
import { SessionMessageReplyTo } from "@/systems/session/components/session-messages/session-message-reply-to";
import { useSessionSentTarget } from "@/systems/session/hooks/use-session-sent-target";
import { useSessionMessageOpen } from "@/systems/session/components/session-messages/use-session-message-open";
import { useSessionRuntimeRenderContext } from "@/systems/session/hooks/use-session-runtime-render-context";
import {
  sessionPromptMessageText,
  sessionSendKey,
  sessionSentMessagePart,
  type SessionSentCallState,
  type SessionSentMessagePart,
} from "@/systems/session/lib/session-message-payload";
import {
  sessionReplyKey,
  sessionSentPeer,
  type SessionMessageReplyIndex,
} from "@/systems/session/lib/session-message-replies";
import type { SessionTimelineToolPart } from "@/systems/session/lib/session-timeline-parts";
import { SessionMessageReplyIndexContext } from "@/systems/session/lib/session-transcript-thread-context-value";
import { isRecord, stringField } from "@/systems/session/lib/timeline-message-parts";

import type { SessionSentMessageRow } from "./session-timeline-rows";

/**
 * `delivery: held` is the send result, so the chip stays only while it is still true: the target
 * agent is paused and has not answered yet.
 */
function sentStillHeld(
  part: SessionSentMessagePart,
  targetPaused: boolean,
  reply: SessionSentReplyState
) {
  return part.held && targetPaused && (reply === "none" || reply === "waiting");
}

function toolError(tool: SessionTimelineToolPart | null): string | null {
  if (!tool?.isError) return null;
  const result = tool.result;
  if (isRecord(result)) {
    const error = result.error;
    if (isRecord(error)) return stringField(error, "message")?.trim() || null;
    return stringField(result, "error")?.trim() || null;
  }
  return typeof result === "string" && result.trim() !== "" ? result.trim() : null;
}

// The call's own state wins over the part's when the call is loaded: a running
// call is still sending, an errored one could not send.
function callState(
  part: SessionSentMessagePart,
  tool: SessionTimelineToolPart | null
): SessionSentCallState {
  if (tool?.isError) return "failed";
  if (tool?.status === "running") return "sending";
  return part.state;
}

// An explicit answer (`in_reply_to`) reads Replied while the watch is still armed; the watch keeps
// running, so its outcome wins once the target's turn settles. An answer that arrived after the watch
// expired still reads Replied rather than No reply.
function sentReplyState(
  part: SessionSentMessagePart,
  index: SessionMessageReplyIndex
): SessionSentReplyState {
  const outcome = part.replyWatchId ? index.outcomes.get(part.replyWatchId) : undefined;
  const key =
    part.messageId === null ? null : sessionReplyKey(sessionSentPeer(part), part.messageId);
  const answered = key !== null && index.answered.has(key);
  if (outcome && !(outcome === "expired" && answered)) return outcome;
  if (answered) return "completed";
  return part.replyWatchId ? "waiting" : "none";
}

/**
 * The "Sent to" card for one `compozy__session_prompt` call (S3). The reply
 * state is derived here: waiting until a reply wake with the same watch id is
 * in the loaded transcript, then that reply's outcome.
 */
export function SessionSentMessageRowView({ row }: { row: SessionSentMessageRow }) {
  const messageId = useAuiState(state => state.message.id);
  // Outside a thread provider (a story, a nested host) no reply is loaded: waiting.
  const index = use(SessionMessageReplyIndexContext);
  const drawer = use(AgentMessagesDrawerContext);
  const agentMessages = use(AgentMessageIndexContext);
  const rowMark = resolveAgentMessageRow(drawer, agentMessages, messageId, row.id);
  if (rowMark?.kind === "mark") return <AgentMessageMark mark={rowMark.mark} />;
  if (rowMark?.kind === "hidden") return null;
  const part = sessionSentMessagePart(row.part.name, row.part.data);
  if (!part) return null;
  // One card per call: a later message that also holds its part draws it (#742).
  const owner = index.owners.get(sessionSendKey(row.turnId ?? messageId, part.toolCallId));
  if (owner !== undefined && owner.messageId !== messageId) return null;
  return (
    <OwnedSentMessage
      row={row}
      part={part}
      text={owner?.text ?? ""}
      reply={sentReplyState(part, index)}
    />
  );
}

function OwnedSentMessage({
  row,
  part,
  text,
  reply,
}: {
  row: SessionSentMessageRow;
  part: SessionSentMessagePart;
  text: string;
  reply: SessionSentReplyState;
}) {
  const context = useSessionRuntimeRenderContext();
  const onOpen = useSessionMessageOpen();
  const index = use(SessionMessageReplyIndexContext);
  const peer = part.replyWatchId ? index.remoteTargets.get(part.replyWatchId) : undefined;
  const { target, paused } = useSessionSentTarget({
    peer,
    part,
    currentWorkspaceId: context?.workspaceId ?? "",
  });
  const tool = row.toolPart;
  const message = sessionPromptMessageText(tool?.args) || text;
  const timestamp = row.timestamp ? Date.parse(row.timestamp) : Number.NaN;
  return (
    <div data-testid="session-sent-message-row" className="flex min-w-0 flex-col">
      <SessionSentCard
        target={target}
        callState={callState(part, tool)}
        mode={part.mode}
        text={message}
        error={toolError(tool)}
        reply={reply}
        replyTo={
          part.inReplyTo ? (
            <SessionMessageReplyTo
              replyDirection="outgoing"
              inReplyTo={part.inReplyTo}
              peer={sessionSentPeer(part)}
            />
          ) : undefined
        }
        timestampMs={Number.isNaN(timestamp) ? null : timestamp}
        onOpenTarget={onOpen}
        held={sentStillHeld(part, paused, reply)}
      />
    </div>
  );
}
