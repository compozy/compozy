import { toolCardDetails, type ToolMetadata } from "@compozy/client-core";
import type { SessionMessage } from "../types";

type SessionMessagePart = NonNullable<SessionMessage["parts"]>[number];

/** What CompozyOS adds to a part and the AI SDK type does not name. */
export interface PartMetadata extends ToolMetadata {
  turnId?: string;
  timestamp?: string;
  bytes?: number;
  width?: number;
  height?: number;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function stringField(record: Record<string, unknown>, key: string): string | undefined {
  const value = record[key];
  return typeof value === "string" && value.length > 0 ? value : undefined;
}

function numberField(record: Record<string, unknown>, key: string): number | undefined {
  const value = record[key];
  return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

const identityFields = [
  "canonicalToolId",
  "toolCategory",
  "toolKind",
  "mcpServer",
  "mcpTool",
  "toolTarget",
] as const;

const toolFields = [
  ...identityFields,
  "toolVisibility",
  "toolOutcome",
  "parentToolCallId",
] as const;

export function toolMetadata(value: unknown): ToolMetadata {
  if (!isRecord(value)) return {};
  const metadata: ToolMetadata = {};
  const details = toolCardDetails(value.details);
  if (details) {
    metadata.details = details;
    const revision = value.toolRevision;
    if (
      isRecord(revision) &&
      typeof revision.entryId === "string" &&
      typeof revision.sequence === "number" &&
      typeof revision.epoch === "number" &&
      typeof revision.generation === "number"
    ) {
      metadata.toolRevision = {
        entryId: revision.entryId,
        epoch: revision.epoch,
        generation: revision.generation,
        sequence: revision.sequence,
      };
    }
  }
  const sources = [
    value.callProviderMetadata,
    value.providerMetadata,
    value.resultProviderMetadata,
  ].flatMap(provider =>
    isRecord(provider) && isRecord(provider.compozy) ? [provider.compozy] : []
  );
  for (const source of [...sources, value]) {
    const strength = numberField(source, "toolIdentityStrength");
    const currentStrength = metadata.toolIdentityStrength ?? 0;
    const nextStrength = strength ?? 0;
    const promoted = nextStrength > currentStrength;
    const weaker = source !== value && nextStrength < currentStrength;
    if (promoted) {
      for (const key of identityFields) delete metadata[key];
      delete metadata.toolPresentation;
    }
    for (const key of toolFields) {
      const field = stringField(source, key);
      if (!field) continue;
      if (promoted || !metadata[key] || key === "toolOutcome" || key === "toolVisibility") {
        metadata[key] = field;
      } else if (!weaker && source === value) {
        metadata[key] = field;
      }
    }
    if (strength !== undefined && !weaker) metadata.toolIdentityStrength = strength;
    const presentation = source.toolPresentation;
    if (isRecord(presentation) && typeof presentation.source === "string") {
      if (promoted || !metadata.toolPresentation) {
        metadata.toolPresentation = {
          source: presentation.source,
          label: stringField(presentation, "label"),
          preview: stringField(presentation, "preview"),
        };
      } else if (!weaker) {
        metadata.toolPresentation = {
          source: metadata.toolPresentation.source || presentation.source,
          label: metadata.toolPresentation.label ?? stringField(presentation, "label"),
          preview: metadata.toolPresentation.preview ?? stringField(presentation, "preview"),
        };
      }
    }
  }
  return metadata;
}

export function toolMetadataEqual(a: ToolMetadata, b: ToolMetadata) {
  return (
    a.details === b.details &&
    a.toolRevision?.entryId === b.toolRevision?.entryId &&
    a.toolRevision?.generation === b.toolRevision?.generation &&
    a.toolRevision?.epoch === b.toolRevision?.epoch &&
    a.toolRevision?.sequence === b.toolRevision?.sequence &&
    toolFields.every(key => a[key] === b[key]) &&
    a.toolIdentityStrength === b.toolIdentityStrength &&
    a.toolPresentation?.source === b.toolPresentation?.source &&
    a.toolPresentation?.label === b.toolPresentation?.label &&
    a.toolPresentation?.preview === b.toolPresentation?.preview
  );
}

// `validateUIMessages` parses every part against the AI SDK's schema, which drops
// unknown sibling keys — so CompozyOS's custom metadata fields never survive
// validation. Turn folding and attachment rendering need their turn, time, and
// attachment metadata, so capture it before validation and re-attach afterward. Validation
// preserves part order/count (an invalid part fails the whole message and throws),
// so index alignment is sound; the length guard is purely defensive.
export function capturePartMetadata(messages: unknown): PartMetadata[][] {
  if (!Array.isArray(messages)) {
    return [];
  }
  return messages.map(message => {
    if (!isRecord(message) || !Array.isArray(message.parts)) {
      return [];
    }
    return message.parts.map((part): PartMetadata => {
      if (!isRecord(part)) {
        return {};
      }
      const metadata: PartMetadata =
        typeof part.type === "string" &&
        (part.type.startsWith("tool-") || part.type === "dynamic-tool")
          ? toolMetadata(part)
          : {};
      const turnId = stringField(part, "turnId") ?? stringField(part, "turn_id");
      if (turnId) {
        metadata.turnId = turnId;
      }
      const timestamp = stringField(part, "timestamp");
      if (timestamp) {
        metadata.timestamp = timestamp;
      }
      const parentToolCallId = stringField(part, "parentToolCallId");
      if (parentToolCallId) {
        metadata.parentToolCallId = parentToolCallId;
      }
      const bytes = numberField(part, "bytes");
      if (bytes !== undefined) {
        metadata.bytes = bytes;
      }
      const width = numberField(part, "width");
      if (width !== undefined) {
        metadata.width = width;
      }
      const height = numberField(part, "height");
      if (height !== undefined) {
        metadata.height = height;
      }
      return metadata;
    });
  });
}

export function reattachPartMetadata(
  validated: SessionMessage[],
  captured: PartMetadata[][]
): SessionMessage[] {
  return validated.map((message, index) => {
    const parts = message.parts;
    const metas = captured[index];
    if (!metas || !Array.isArray(parts) || parts.length !== metas.length) {
      return message;
    }
    let mutated = false;
    const nextParts = parts.map((part, partIndex) => {
      const meta = metas[partIndex];
      if (!meta || Object.keys(meta).length === 0) return part;
      mutated = true;
      return { ...part, ...meta } as SessionMessagePart;
    });
    return mutated ? ({ ...message, parts: nextParts } as SessionMessage) : message;
  });
}
