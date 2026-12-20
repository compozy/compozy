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
  if (call.command) return call.command !== call.target;
  const values = Object.values(call.input ?? {});
  return values.length > 1 || (values.length === 1 && values[0] !== call.target);
}
