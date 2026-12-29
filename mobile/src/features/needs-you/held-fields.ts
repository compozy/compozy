import type { Approval } from "@/data/held-actions";

import { commandLine, isTerminalExec, permissionToolName } from "./terminal-request";

function atPointer(input: unknown, path: string): unknown {
  if (!path.startsWith("/")) return;
  let value = input;
  for (const segment of path.slice(1).split("/")) {
    const key = segment.replaceAll("~1", "/").replaceAll("~0", "~");
    if (!value || typeof value !== "object" || !Object.prototype.hasOwnProperty.call(value, key))
      return;
    value = (value as Record<string, unknown>)[key];
  }
  return value;
}

export function editableFields(approval: Approval) {
  if (approval.origin !== "hosted_tool") return [];
  return (approval.editable ?? []).flatMap(field => {
    const value = atPointer(approval.input, field.path);
    if (!["email_list", "multiline", "text"].includes(field.kind)) return [];
    if (typeof value === "string") return [{ ...field, text: value, list: false }];
    if (
      field.kind === "email_list" &&
      Array.isArray(value) &&
      value.every(item => typeof item === "string")
    ) {
      return [{ ...field, text: value.join(", "), list: true }];
    }
    return [];
  });
}

/** Split addresses outside quoted names, preserving a comma in a display name. */
function recipients(text: string) {
  const parts: string[] = [];
  let quoted = false,
    escaped = false,
    start = 0;
  for (let index = 0; index < text.length; index++) {
    const char = text[index];
    if (escaped) {
      escaped = false;
      continue;
    }
    if (char === "\\") {
      escaped = true;
      continue;
    }
    if (char === '"') quoted = !quoted;
    if (char === "," && !quoted) {
      parts.push(text.slice(start, index).trim());
      start = index + 1;
    }
  }
  return [...parts, text.slice(start).trim()];
}

export function editsFor(approval: Approval, draft: Record<string, string>) {
  const edits: Record<string, unknown> = {};
  for (const field of editableFields(approval)) {
    const text = draft[field.path];
    if (text !== undefined && text !== field.text)
      edits[field.path] = field.list ? recipients(text) : text;
  }
  return edits;
}

export function displayValue(value: unknown): string {
  if (value === undefined || value === null) return "";
  if (typeof value === "string") return value;
  return JSON.stringify(value, null, 2) ?? "";
}

function fixedInput({ tool_id, input }: Approval) {
  const tool = permissionToolName(null, tool_id ?? "");
  if ((!isTerminalExec(tool) && tool !== "Bash") || !input || typeof input !== "object") {
    return displayValue(input);
  }
  const { command, args, ...options } = input as Record<string, unknown>;
  if (typeof command !== "string" || !command.trim()) return displayValue(input);
  const line = commandLine(command, args);
  if (!line) return displayValue(input);
  return Object.keys(options).length ? line + "\n" + displayValue(options) : line;
}

// Keep undeclared arguments visible. A field declaration can cover one nested leaf.
export function fixedArguments(approval: Approval) {
  const paths = new Set(editableFields(approval).map(field => field.path));
  if (!paths.size) return fixedInput(approval);
  const fixed: Record<string, unknown> = {};
  function collect(value: unknown, path: string) {
    if (paths.has(path)) return;
    if (value && typeof value === "object" && Object.keys(value).length) {
      for (const [key, item] of Object.entries(value)) {
        const token = key.replaceAll("~", "~0").replaceAll("/", "~1");
        collect(item, path + "/" + token);
      }
    } else fixed[path] = value;
  }
  collect(approval.input, "");
  return Object.keys(fixed).length ? displayValue(fixed) : "";
}
