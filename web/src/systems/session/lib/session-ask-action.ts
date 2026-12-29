import {
  isReachRequest,
  pendingInteractionPermission,
  permissionParameters,
  reachQuestion,
  type IncompletePermission,
  type PermissionParameter,
} from "@compozy/client-core";

import {
  isTerminalPermission,
  reachTerminalPermissionDetail,
  terminalPermissionDetail,
} from "@/systems/terminal/lib/terminal-permission";

import type { SessionPendingInteraction } from "../types";

/** What an approval runs, for a surface that shows it as plain text. */
export interface SessionAskAction {
  /** The full action. Empty when only the title of the ask names it. */
  readonly text: string;
  /** Present when the text cannot tell the operator all that an approval allows. */
  readonly incomplete?: IncompletePermission;
}

const lineOf = ({ name, value }: PermissionParameter) => `${name}: ${value ?? ""}`;

/** Plain text cannot show a protected value, so its field reads as hidden. */
function protectedFields(parameters: readonly PermissionParameter[]) {
  const hiddenFields = parameters.flatMap(field => (field.protected ? [field.name] : []));
  return hiddenFields.length > 0 ? { hiddenFields } : undefined;
}

/**
 * The final action of a pending permission. A command that nobody can undo, or that the daemon
 * cannot classify, needs the warning of the session, so plain text is not enough for it.
 */
export function sessionAskAction(ask: SessionPendingInteraction): SessionAskAction {
  const request = pendingInteractionPermission(ask);
  const reach = reachQuestion(request);
  const { toolInput, resource, incomplete } = reach?.action ?? request;
  const toolId = ask.tool_id ?? "";
  const detail = reach
    ? reachTerminalPermissionDetail(toolId, toolInput)
    : terminalPermissionDetail(toolId, toolInput);

  if (detail?.kind === "exec") {
    const { command, cwd, terminalId, parameters, risk } = detail;
    const fields = [...permissionParameters({ cwd, terminal_id: terminalId }), ...parameters];
    const unclear = risk === "ordinary" ? undefined : { hiddenFields: [] };
    return {
      text: [command, ...fields.map(lineOf)].join("\n"),
      incomplete: incomplete ?? protectedFields(fields) ?? unclear,
    };
  }
  const fields = permissionParameters(toolInput);
  // The session can say why a command is not readable. Plain text cannot.
  const unreadable = isTerminalPermission(toolId) && !detail ? { hiddenFields: [] } : undefined;
  const lines = [resource, ...fields.map(lineOf)];
  // The title of a reach question names the place only, so the tool needs its own line.
  if (isReachRequest(request)) lines.unshift(toolId);
  const text = [...new Set(lines.map(line => line.trim()))].filter(Boolean).join("\n");
  return {
    text: text === ask.title?.trim() ? "" : text,
    incomplete: incomplete ?? protectedFields(fields) ?? unreadable,
  };
}
