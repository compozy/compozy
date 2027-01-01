// What CompozyOS adds to a tool part, read from the part and from its provider metadata.

import { isRecord } from "../internal/records";
import type { ToolMetadata } from "../messages/event-payloads";
import { toolCardDetails } from "../messages/tool-details";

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
