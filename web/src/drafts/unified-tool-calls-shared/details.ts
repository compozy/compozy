import type { PermissionFixture, ToolFixture } from "./types";

export function isAutomaticApproval(permission: PermissionFixture) {
  return (
    (permission.resolved_by === "policy" || permission.resolved_by === "rule") &&
    (permission.decision === "allow-once" || permission.decision === "allow-always")
  );
}

export function matchesCall(permission: PermissionFixture, id: string) {
  return permission.tool_call_id === id || permission.provider_tool_call_id === id;
}

export function hasDetails(call: ToolFixture, permissions: readonly PermissionFixture[]) {
  if (call.output || call.error || call.diff || permissions.length || call.exitCode !== undefined)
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
