import type { TranscriptEntry } from "@compozy/client-core";

import type { TranscriptMessage, TranscriptMessagePart } from "./sessions";

export type FixtureEntry = TranscriptEntry<TranscriptMessage>;

/** Numbers messages as the computer does: each one starts after the one before it. */
export function fixtureTranscript(messages: readonly TranscriptMessage[]): FixtureEntry[] {
  return messages.map((message, index) => ({
    message,
    sequence: (index + 1) * 10,
    start_sequence: (index + 1) * 10,
  }));
}

export function userMessage(
  id: string,
  text: string,
  images: readonly { id: string; name: string; width: number; height: number }[] = [],
  metadata: Record<string, unknown> = {}
): TranscriptMessage {
  return {
    id,
    role: "user",
    metadata: { ...metadata, attachments: images },
    parts: [
      ...(text ? [{ type: "text", text }] : []),
      ...images.map(image => ({
        type: "file",
        url: `compozy://session-attachments/${image.id}`,
        filename: image.name,
        mediaType: "image/jpeg",
      })),
    ],
  };
}

export function agentMessage(
  id: string,
  parts: TranscriptMessagePart[],
  metadata?: Record<string, unknown>
): TranscriptMessage {
  return { id, role: "assistant", parts, metadata };
}

/** A time on the day of the fixtures: `fixtureTime(2, 14)` is 17:02:14 UTC. */
export function fixtureTime(minute: number, second = 0): string {
  return new Date(Date.UTC(2026, 11, 21, 17, minute, second)).toISOString();
}

/** The computer reports the context of the agent during a turn. The report has a time. */
export function usagePart(at: string, contextUsed: number): TranscriptMessagePart {
  return {
    type: "data-compozy-event",
    data: {
      type: "usage",
      timestamp: at,
      usage: { context_used: contextUsed, context_size: 200_000 },
    },
  };
}

interface FixtureTurn {
  startedAt: string;
  /** Omit it for a turn that still runs. */
  endedAt?: string;
  parts: TranscriptMessagePart[];
}

/** The messages of the agent in one turn, with the times that the computer records. */
export function agentTurn(id: string, { startedAt, endedAt, parts }: FixtureTurn) {
  return agentMessage(
    id,
    [usagePart(startedAt, 62_000), ...parts, ...(endedAt ? [usagePart(endedAt, 76_000)] : [])],
    { turn_id: `turn_${id}` }
  );
}

export const textPart = (text: string): TranscriptMessagePart => ({ type: "text", text });

export const thoughtPart = (text: string): TranscriptMessagePart => ({ type: "reasoning", text });

export function toolPart(
  id: string,
  toolName: string,
  toolKind: string,
  input: Record<string, unknown>,
  result: Partial<TranscriptMessagePart>
): TranscriptMessagePart {
  return { type: "dynamic-tool", toolCallId: id, toolName, toolKind, input, ...result };
}

export const done = (stdout: string, more: object = {}): Partial<TranscriptMessagePart> => ({
  state: "output-available",
  output: { stdout, ...more },
});
export const running: Partial<TranscriptMessagePart> = { state: "input-available" };

/** An edit with the text before and after it, so the row can draw its diff. */
export function editPart(
  id: string,
  path: string,
  before: string,
  after: string,
  result: Partial<TranscriptMessagePart> = done("Updated the file.")
): TranscriptMessagePart {
  return toolPart(
    id,
    "Edit",
    "edit",
    { file_path: path, old_string: before, new_string: after },
    result
  );
}

/** A subagent of the coding agent: its call, and the card that names the agent. */
export function subagentParts(
  id: string,
  title: string,
  agent: { name: string; model: string },
  result: Partial<TranscriptMessagePart>
): TranscriptMessagePart[] {
  return [
    toolPart(id, "Task", "agent", { description: title }, result),
    {
      type: "data-compozy-subagent",
      data: {
        subagent_id: `sub_${id}`,
        tool_call_id: id,
        origin: "native",
        title,
        runtime_agent: agent.name,
        runtime_model: agent.model,
      },
    },
  ];
}
