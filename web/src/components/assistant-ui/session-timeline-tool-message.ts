import { resolveToolResult } from "@compozy/client-core";
import { toolMetadata } from "@/systems/session/lib/message-part-metadata";
import { type UIMessage } from "@/systems/session";

import type { SessionTimelineToolPart } from "./session-timeline.logic";

/** The `UIMessage` shape `SessionToolCallRow` renders, from a derived tool part. */
export function toolMessageFromPart(part: SessionTimelineToolPart): UIMessage {
  return {
    ...toolMetadata(part),
    id: part.toolCallId,
    role:
      part.status === "settled" || part.result !== undefined || part.isError
        ? "tool_result"
        : "tool_call",
    content: "",
    toolName: part.toolName,
    toolTitle: part.toolTitle,
    toolInput: part.args,
    toolResult: resolveToolResult(part.result, part.details),
    toolError: part.isError,
    isStreaming: part.status === "running",
    timestamp: part.timestamp ? Date.parse(part.timestamp) : Date.now(),
  };
}
