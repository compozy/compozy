import { useQueries } from "@tanstack/react-query";

import { useAgentIdentityByOwner } from "@/systems/agent/hooks/use-agent-identity";
import { isArchived, useProfileReadScope, useProfiles } from "@/systems/profiles";

import { nativeAppName } from "../lib/app-name";
import { nativeAppStatusOptions } from "../lib/query-options";

/** The agent that uses an app now. The daemon permits one at a time, in the profiles on screen. */
export function useNativeAppActivity() {
  const scope = useProfileReadScope();
  const profiles = useProfiles();
  const names = scope.aggregate
    ? (profiles.data ?? []).flatMap(row => (isArchived(row) ? [] : [row.name]))
    : [scope.destination];
  const reads = useQueries({ queries: names.map(name => nativeAppStatusOptions(name)) });
  // After a failed read, the old activity can be over, so the strip does not show it.
  const index = reads.findIndex(read => !read.isError && read.data?.active);
  const activity = reads[index]?.data?.active;
  const owner = {
    workspace_id: activity?.workspace_id,
    profile_name: names[index] ?? scope.destination,
  };
  const identityOf = useAgentIdentityByOwner(activity ? [owner] : []);
  if (!activity) return null;
  return {
    agent: identityOf(activity.agent_name, owner),
    app: nativeAppName(activity),
    sessionId: activity.session_id,
    waiting: activity.waiting,
  };
}

export type NativeAppActivityView = NonNullable<ReturnType<typeof useNativeAppActivity>>;
