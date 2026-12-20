import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
// Transcript components (`_uiux.md` S1, S2): the one wire → view mapping for the
// `data-compozy-component` part. The daemon projects one part per rendered
// component (`internal/transcript/ui_messages_component.go`). The UI transcript's
// data parts are untyped in the OpenAPI document, so this DTO mirrors the daemon
// struct and is checked here once. The part carries a display snapshot only:
// the Web never contacts the extension to draw it.

import type { ComponentBlockErrorCode, TranscriptBlock } from "@compozy/ui";

import { isRecord, stringField } from "./timeline-message-parts";

export const SESSION_COMPONENT_PART_NAME = "data-compozy-component";

/** `tool`: rendered after a bound tool call. `agent`: an extension node in an `openui` fence. */
export type SessionComponentOrigin = "tool" | "agent";

/**
 * `pending` is a claim the daemon has not finalized. The daemon projects only
 * `ok` and `error` today, so the skeleton shows only if a later daemon projects
 * pending claims.
 */
export type SessionComponentStatus = "pending" | "ok" | "error";

export interface SessionComponentPart {
  blockId: string;
  origin: SessionComponentOrigin;
  /** `ext.<extension>.<component>`. */
  componentId: string;
  /** The component title from the manifest, for example "Linear issue". */
  title: string;
  /** The extension name, for example `linear`. */
  extension: string;
  /** The ACP tool call the card belongs to; `""` when the provider did not forward it. */
  toolCallId: string;
  /** Agent origin: the fence node's OpenUI name, for example `Ext_Linear_IssueCard`. */
  openuiName: string;
  /** Agent origin: zero-based index of the `openui` fence in the message. */
  fenceIndex: number;
  /** Agent origin: position of the node in the fence, for example `root/1`. */
  nodePath: string;
  status: SessionComponentStatus;
  /** Daemon error code of a failed render; `""` otherwise. */
  errorCode: string;
  live: boolean;
  /** The validated snapshot; `null` for a pending or failed render, or an unreadable block. */
  block: TranscriptBlock | null;
}

const ORIGINS = new Set<string>(["tool", "agent"]);
const STATUSES = new Set<string>(["pending", "ok", "error"]);
const ERROR_CODES = new Set<string>([
  "component_render_timeout",
  "component_extension_unavailable",
  "component_block_invalid",
  "component_extension_inactive",
  "component_render_interrupted",
]);
const INVALID_CODE: ComponentBlockErrorCode = "component_block_invalid";

function transcriptBlock(value: unknown): TranscriptBlock | null {
  if (!isRecord(value) || value.block !== "v1" || !isRecord(value.root)) return null;
  if (typeof value.root.type !== "string") return null;
  const block = value as unknown as TranscriptBlock;
  if (value.footer !== undefined && typeof value.footer !== "string") {
    return { block: "v1", root: block.root };
  }
  return block;
}

/** The part, or `null` when the payload is not a component part this build can read. */
export function sessionComponentPart(name: string, data: unknown): SessionComponentPart | null {
  if (name !== SESSION_COMPONENT_PART_NAME || !isRecord(data)) return null;
  const blockId = stringField(data, "block_id") ?? "";
  const origin = stringField(data, "origin") ?? "";
  const status = stringField(data, "status") ?? "";
  if (blockId === "" || !ORIGINS.has(origin) || !STATUSES.has(status)) return null;
  return {
    blockId,
    origin: origin as SessionComponentOrigin,
    componentId: stringField(data, "component_id") ?? "",
    title: stringField(data, "title") ?? "",
    extension: stringField(data, "extension") ?? "",
    toolCallId: stringField(data, "tool_call_id") ?? "",
    openuiName: stringField(data, "openui_name") ?? "",
    fenceIndex: typeof data.fence_index === "number" ? data.fence_index : 0,
    nodePath: stringField(data, "node_path") ?? "",
    status: status as SessionComponentStatus,
    errorCode: stringField(data, "error_code") ?? "",
    live: data.live === true,
    block: status === "ok" ? transcriptBlock(data.block) : null,
  };
}

/** A tool-origin component part: the transcript draws it as a card or a notice. */
function sessionToolComponentPart(name: string, data: unknown): SessionComponentPart | null {
  const part = sessionComponentPart(name, data);
  return part?.origin === "tool" ? part : null;
}

/**
 * The notice code for a part that cannot draw a card. An `ok` part with an
 * unreadable block, an unknown code, or `component_props_invalid` reads as an
 * invalid component.
 */
export function componentNoticeCode(part: SessionComponentPart): ComponentBlockErrorCode {
  return ERROR_CODES.has(part.errorCode)
    ? (part.errorCode as ComponentBlockErrorCode)
    : INVALID_CODE;
}

/**
 * The extension's display name. The daemon owns it and writes it into the
 * snapshot footer ("From Linear"). A notice has no footer, so it falls back to
 * the extension name.
 */
export function extensionTitleOf(
  block: TranscriptBlock | null,
  extension: string,
  locale: Locale = getLocale()
): string {
  const footer = block?.footer?.trim() ?? "";
  if (
    footer.startsWith(m.transcript_status_from({}, { locale })) &&
    footer.length > m.transcript_status_from({}, { locale }).length
  ) {
    return footer.slice(m.transcript_status_from({}, { locale }).length).trim();
  }
  return extension;
}

/** `ext.linear.issue_card` names the extension `linear`. */
export function componentExtensionName(componentId: string): string {
  const match = /^ext\.([^.]+)\./u.exec(componentId);
  return match?.[1] ?? "";
}

/** `ext__linear__get_issue` reads `linear.get_issue`; other tool ids stay as they are. */
export function componentToolLabel(toolName: string): string {
  const match = /^ext__(.+?)__(.+)$/u.exec(toolName);
  return match ? `${match[1]}.${match[2]}` : toolName;
}

/** True when a message carries a tool-origin component part: the message draws a card or notice. */
export function messageHasComponentPart(content: unknown): boolean {
  return (
    Array.isArray(content) &&
    content.some(part => {
      if (!isRecord(part)) return false;
      const name =
        part.type === "data"
          ? `data-${stringField(part, "name") ?? ""}`
          : stringField(part, "type");
      return name !== undefined && sessionToolComponentPart(name, part.data) !== null;
    })
  );
}
