import type { PermissionFixture, ToolCategory, ToolFixture } from "./types";
import { descriptorLabel, type TranscriptCopy } from "./use-transcript-copy";

export function isAutomaticApproval(permission: PermissionFixture) {
  return (
    (permission.resolved_by === "policy" || permission.resolved_by === "rule") &&
    (permission.decision === "allow-once" || permission.decision === "allow-always")
  );
}

export function matchesCall(permission: PermissionFixture, id: string) {
  return permission.tool_call_id === id || permission.provider_tool_call_id === id;
}

export function attachedApprovals(call: ToolFixture, permissions: readonly PermissionFixture[]) {
  return permissions.filter(item => isAutomaticApproval(item) && matchesCall(item, call.id));
}

export function hasDetails(call: ToolFixture, permissions: readonly PermissionFixture[]) {
  if (
    call.output ||
    call.error ||
    call.diff ||
    permissions.length ||
    call.exitCode !== undefined ||
    call.cwd ||
    call.steps?.length ||
    call.todos?.length ||
    call.pageTitle ||
    call.matches?.length ||
    call.items?.length ||
    call.tools?.length
  )
    return true;
  const values = Object.values(call.input ?? {});
  if (call.command)
    return call.command !== call.target || values.some(value => value !== call.command);
  if (call.category === "move" && values.length === 2 && call.input) {
    const { source, destination } = call.input;
    if (source && destination && call.target === `${source} → ${destination}`) return false;
  }
  return values.length > 1 || (values.length === 1 && values[0] !== call.target);
}

export function toolFamily(call: ToolFixture): ToolCategory {
  if (call.category === "mcp" && call.toolName.startsWith("ext__")) return "extension";
  return call.intent ?? call.category;
}

export function commandFor(call: ToolFixture) {
  const input = call.input;
  const command = call.command ?? input?.CommandLine ?? input?.command ?? input?.cmd;
  return typeof command === "string" ? command : undefined;
}

export function codeLines(source: string) {
  return source.replace(/\r\n?/g, "\n").replace(/\n$/, "").split("\n");
}

export function lineRange(call: ToolFixture) {
  if (call.firstLine === undefined || !call.output) return undefined;
  const last = call.firstLine + codeLines(call.output).length - 1;
  return last === call.firstLine ? `L${last}` : `L${call.firstLine}–${last}`;
}

export function verbFor(call: ToolFixture, t: TranscriptCopy) {
  if (call.friendlyVerb) return descriptorLabel(t, call.friendlyVerb);
  const family = toolFamily(call);
  const name = call.toolName.split("__").at(-1)?.replaceAll("_", " ") ?? "";
  if (family === "mcp" || family === "extension") {
    return name.charAt(0).toUpperCase() + name.slice(1);
  }
  const blocked = call.outcome === "timed_out" || call.outcome === "declined";
  const verb = t.verbs[family][call.outcome === "running" ? 0 : blocked ? 2 : 1];
  return family === "other" ? `${verb} ${name}` : verb;
}

export function commandPreview(call: ToolFixture) {
  const command = commandFor(call);
  if (!command) return call.target;
  if (call.target && command.startsWith(call.target)) return call.target;
  const first = command.split("\n")[0].trimEnd();
  if (!command.includes("\n")) return first;
  const quote = first.at(-1);
  return quote === '"' || quote === "'" ? first + "…" + quote : first + " …";
}
