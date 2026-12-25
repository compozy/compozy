import { toolMetadataEqual } from "@/systems/session/lib/message-part-metadata";
// Semantic row equality for the memoized timeline renderer. Fresh derivations
// may allocate new row objects; this comparator keeps unchanged row subtrees
// from rendering again without feeding derived data back into React state.

import type {
  ChangedFileEntry,
  SessionChangedFilesRow,
  SessionComponentRow,
  SessionDataRow,
  SessionLiveToolRow,
  SessionReasoningRow,
  SessionRow,
  SessionSentMessageRow,
  SessionSubagentRow,
  SessionTextRow,
  SessionTimelinePart,
  SessionTimelineDataPart,
  SessionWorkEntry,
  SessionTurnFoldRow,
  SessionWorkingRow,
  SessionWorkRow,
} from "./session-timeline.logic";

/** Shallow, per-variant content comparison — avoids serialization cost. */
export function sessionRowEqual(a: SessionRow, b: SessionRow): boolean {
  if (a.kind !== b.kind || a.id !== b.id) return false;

  switch (a.kind) {
    case "text": {
      const other = b as SessionTextRow;
      return (
        a.part.text === other.part.text &&
        a.part.state === other.part.state &&
        a.parts.length === other.parts.length &&
        a.parts.every((part, index) => part.partIndex === other.parts[index]?.partIndex) &&
        a.turnId === other.turnId &&
        a.timestamp === other.timestamp
      );
    }
    case "reasoning": {
      const other = b as SessionReasoningRow;
      return (
        a.text === other.text &&
        a.streaming === other.streaming &&
        a.updateCount === other.updateCount &&
        a.turnId === other.turnId &&
        a.timestamp === other.timestamp
      );
    }
    case "data": {
      const other = b as SessionDataRow;
      return (
        a.pairedPermission === other.pairedPermission &&
        a.count === other.count &&
        a.timestamp === other.timestamp &&
        dataPartsEqual(a.parts, other.parts)
      );
    }
    case "working": {
      const other = b as SessionWorkingRow;
      return a.startedAt === other.startedAt && a.timestamp === other.timestamp;
    }
    case "work": {
      const other = b as SessionWorkRow;
      return (
        a.groupId === other.groupId &&
        a.active === other.active &&
        a.expanded === other.expanded &&
        (a.summary?.label ?? null) === (other.summary?.label ?? null) &&
        (a.summary?.failedCount ?? 0) === (other.summary?.failedCount ?? 0) &&
        workEntriesEqual(a.entries, other.entries) &&
        dataPartsEqual(a.audit ?? [], other.audit ?? []) &&
        partMapsEqual(a.approvals, other.approvals) &&
        partMapsEqual(a.components, other.components)
      );
    }
    case "live-tool": {
      const other = b as SessionLiveToolRow;
      return a.expanded === other.expanded && workEntriesEqual(a.entries, other.entries);
    }
    case "turn-fold": {
      const other = b as SessionTurnFoldRow;
      return (
        a.turnId === other.turnId &&
        a.label === other.label &&
        a.durationMs === other.durationMs &&
        a.cause === other.cause &&
        a.counts === other.counts &&
        a.open === other.open &&
        rowsEqual(a.rows, other.rows)
      );
    }
    case "subagents": {
      const other = b as SessionSubagentRow;
      return (
        a.live === other.live &&
        a.expanded === other.expanded &&
        a.subagentIds.join("\n") === other.subagentIds.join("\n") &&
        dataPartsEqual(a.parts, other.parts) &&
        nestedPartsEqual(a.nested, other.nested)
      );
    }
    case "session-message": {
      const other = b as SessionSentMessageRow;
      return (
        dataPartsEqual([a.part], [other.part]) &&
        toolMetadataEqual(a.toolPart ?? {}, other.toolPart ?? {}) &&
        a.toolPart?.args === other.toolPart?.args &&
        a.toolPart?.status === other.toolPart?.status &&
        a.toolPart?.state === other.toolPart?.state &&
        a.toolPart?.isError === other.toolPart?.isError &&
        a.toolPart?.result === other.toolPart?.result
      );
    }
    case "component": {
      const other = b as SessionComponentRow;
      return a.toolName === other.toolName && dataPartsEqual([a.part], [other.part]);
    }
    case "changed-files": {
      const other = b as SessionChangedFilesRow;
      return (
        a.turnId === other.turnId &&
        a.additions === other.additions &&
        a.deletions === other.deletions &&
        a.expanded === other.expanded &&
        changedFilesEqual(a.files, other.files)
      );
    }
  }
}

// Provider-native inner parts: the same streaming-relevant fields per part.
function nestedPartsEqual(
  a: ReadonlyMap<string, readonly SessionTimelinePart[]>,
  b: ReadonlyMap<string, readonly SessionTimelinePart[]>
): boolean {
  if (a.size !== b.size) return false;
  for (const [id, parts] of a) {
    const other = b.get(id);
    if (!other || other.length !== parts.length) return false;
    const same = parts.every((part, index) => {
      const peer = other[index]!;
      if (peer.kind !== part.kind || peer.id !== part.id || peer.state !== part.state) return false;
      if (part.kind === "text" || part.kind === "reasoning") {
        return part.text === (peer as typeof part).text;
      }
      if (part.kind === "tool") {
        const tool = peer as typeof part;
        return (
          toolMetadataEqual(part, tool) &&
          part.toolName === tool.toolName &&
          part.toolTitle === tool.toolTitle &&
          part.status === tool.status &&
          part.result === tool.result &&
          part.isError === tool.isError
        );
      }
      return part.kind !== "data" || part.data === (peer as typeof part).data;
    });
    if (!same) return false;
  }
  return true;
}

function dataPartsEqual(
  a: readonly SessionTimelineDataPart[],
  b: readonly SessionTimelineDataPart[]
): boolean {
  if (a.length !== b.length) return false;
  return a.every((part, index) => {
    const other = b[index];
    return (
      other !== undefined &&
      part.name === other.name &&
      part.data === other.data &&
      part.state === other.state &&
      part.timestamp === other.timestamp
    );
  });
}

// Data parts a work row carries per tool call: approval receipts and component cards.
function partMapsEqual(
  a: ReadonlyMap<string, readonly SessionTimelineDataPart[]> | undefined,
  b: ReadonlyMap<string, readonly SessionTimelineDataPart[]> | undefined
): boolean {
  if ((a?.size ?? 0) !== (b?.size ?? 0)) return false;
  for (const [toolCallId, parts] of a ?? []) {
    const other = b?.get(toolCallId);
    if (!other || !dataPartsEqual(parts, other)) return false;
  }
  return true;
}

function changedFilesEqual(
  a: readonly ChangedFileEntry[],
  b: readonly ChangedFileEntry[]
): boolean {
  if (a.length !== b.length) return false;
  return a.every((file, index) => {
    const other = b[index];
    return (
      other !== undefined &&
      file.path === other.path &&
      file.additions === other.additions &&
      file.deletions === other.deletions
    );
  });
}

/**
 * CompozyOS tool inputs arrive complete (not token-streamed), so a tool's meaningful
 * change is always accompanied by a status/state/error transition. Comparing
 * those primitives — not the re-parsed `args`/`result` object references — keeps
 * settled entries stable across the hook's per-message re-parse.
 */
function workEntriesEqual(a: readonly SessionWorkEntry[], b: readonly SessionWorkEntry[]): boolean {
  if (a.length !== b.length) return false;
  return a.every((tool, index) => {
    const other = b[index];
    if (
      !other ||
      tool.kind !== other.kind ||
      tool.id !== other.id ||
      tool.partIndex !== other.partIndex ||
      tool.turnId !== other.turnId
    )
      return false;
    if (tool.kind === "data") {
      return (
        other.kind === "data" &&
        tool.data === other.data &&
        tool.timestamp === other.timestamp &&
        tool.state === other.state
      );
    }
    if (tool.kind === "reasoning") {
      return (
        other.kind === "reasoning" &&
        tool.text === other.text &&
        tool.state === other.state &&
        tool.timestamp === other.timestamp
      );
    }
    return (
      other.kind === "tool" &&
      toolMetadataEqual(tool, other) &&
      tool.toolCallId === other.toolCallId &&
      tool.toolName === other.toolName &&
      tool.toolTitle === other.toolTitle &&
      tool.status === other.status &&
      tool.state === other.state &&
      tool.isError === other.isError &&
      (!tool.isError || failureText(tool.result) === failureText(other.result)) &&
      tool.timestamp === other.timestamp
    );
  });
}

// The client words a failure that came without a text, so the text changes with the language.
function failureText(result: unknown): unknown {
  return typeof result === "object" && result !== null && "error" in result
    ? result.error
    : undefined;
}

function rowsEqual(a: readonly SessionRow[], b: readonly SessionRow[]): boolean {
  if (a.length !== b.length) return false;
  return a.every((row, index) => {
    const other = b[index];
    return other !== undefined && sessionRowEqual(row, other);
  });
}
