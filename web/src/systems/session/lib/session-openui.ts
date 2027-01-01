// Agent-authored `openui` fences (`_spec.md` "Agent origin"): the wire → view mapping of the
// session component library, the fence snapshots of one message, and the resolver outcomes.

import { isRecord, toTimelineParts } from "@compozy/client-core/transcript";
import {
  scanOpenUIFences,
  type OpenUIComponentStatus,
  type OpenUILibrary,
  type OpenUIResolveResult,
  type OpenUISnapshot,
} from "@compozy/ui";

import type {
  SessionComponentLibraryResponse,
  SessionComponentRecord,
} from "../adapters/session-component-api";
import { SessionApiError } from "../adapters/session-api-errors";
import { componentNoticeCode, sessionComponentPart } from "./component-part";

/** An `openui` fence opener; text without one needs no library read. */
const OPENUI_FENCE = /^ {0,3}(?:`{3,}|~{3,})[ \t]*openui\b/imu;

export function hasOpenUIFence(text: string): boolean {
  return OPENUI_FENCE.test(text);
}

export function toOpenUILibrary(response: SessionComponentLibraryResponse): OpenUILibrary {
  const schema = isRecord(response.library_schema) ? response.library_schema : {};
  return {
    root: response.root,
    schema: { $defs: isRecord(schema.$defs) ? schema.$defs : {} },
    components: response.components.map(component => ({
      openuiName: component.openui_name,
      id: component.id,
      title: component.title,
      status: component.status as OpenUIComponentStatus,
      ...(component.live ? { live: true } : {}),
    })),
  };
}

/** What the fences of one assistant message need from the transcript. */
export interface SessionOpenUIMessage {
  /** The resolve `entry_key`: the transcript message id. */
  entryKey: string;
  snapshots: readonly OpenUISnapshot[];
  /** `openui` fences in the message text before each text part, by timeline part id. */
  fenceOffsets: ReadonlyMap<string, number>;
  /** The code of every `openui` fence in the message, by message fence index. */
  fenceCodes: readonly string[];
}

/**
 * Fence snapshots and fence offsets of a message. Consecutive text parts render as one
 * markdown document, so a part's offset counts the fences of all earlier text. Every message
 * with an id gets a value, so the value does not appear when a streamed fence opens.
 */
export function sessionOpenUIMessage(message: {
  id?: string;
  content?: unknown;
}): SessionOpenUIMessage | null {
  if (typeof message.id !== "string" || message.id === "") return null;
  const snapshots: OpenUISnapshot[] = [];
  const fenceOffsets = new Map<string, number>();
  let before = "";
  for (const part of toTimelineParts(message)) {
    if (part.kind === "text") {
      fenceOffsets.set(part.id, hasOpenUIFence(before) ? scanOpenUIFences(before).length : 0);
      before += part.text;
      continue;
    }
    if (part.kind !== "data") continue;
    const component = sessionComponentPart(part.name, part.data);
    if (component?.origin !== "agent" || component.nodePath === "") continue;
    snapshots.push({
      fenceIndex: component.fenceIndex,
      nodePath: component.nodePath,
      openuiName: component.openuiName,
      componentId: component.componentId,
      title: component.title,
      status: component.status,
      ...(component.status === "error" ? { errorCode: componentNoticeCode(component) } : {}),
      block: component.block,
      blockId: component.blockId,
      ...(component.live ? { live: true } : {}),
    });
  }
  const fenceCodes = hasOpenUIFence(before)
    ? scanOpenUIFences(before).map(fence => fence.code)
    : [];
  return { entryKey: message.id, snapshots, fenceOffsets, fenceCodes };
}

/** The outcome of a resolve that returned a record. */
export function resolvedRecordOutcome(record: SessionComponentRecord): OpenUIResolveResult {
  const part = sessionComponentPart("data-compozy-component", {
    ...record,
    origin: record.origin || "agent",
  });
  if (part?.block) {
    return {
      kind: "block",
      block: part.block,
      blockId: part.blockId,
      ...(part.live ? { live: true } : {}),
    };
  }
  return {
    kind: "notice",
    code: part ? componentNoticeCode(part) : "component_block_invalid",
  };
}

/**
 * The outcome of a refused resolve: a disabled extension shows a notice, the message limit
 * shows the limit row, and an unknown or invalid node renders nothing.
 */
export function refusedResolveOutcome(error: unknown): OpenUIResolveResult {
  const code = error instanceof SessionApiError ? error.code : null;
  switch (code) {
    case "component_extension_inactive":
      return { kind: "notice", code: "component_extension_inactive" };
    case "component_resolve_limit":
      return { kind: "limit" };
    case "component_unknown":
    case "component_props_invalid":
      return { kind: "dropped" };
    default:
      return { kind: "notice", code: "component_extension_unavailable" };
  }
}
