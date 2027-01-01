import type { NativeAppAccess, NativeAppGrant, NativeAppHolder } from "../types";

export interface NativeAppHolderGrants extends NativeAppHolder {
  key: string;
  grants: NativeAppGrant[];
}

export function holderKey({ agentName, workspaceId }: NativeAppHolder): string {
  return JSON.stringify([workspaceId, agentName]);
}

/** The holder that the daemon names in a row: a permission, an activity or a stopped session. */
export function holderOf(row: {
  agent_name: string;
  workspace_id?: string | null;
}): NativeAppHolder {
  return { agentName: row.agent_name, workspaceId: row.workspace_id ?? "" };
}

/** One block for each agent in a project, in the order of the daemon. */
export function groupByHolder(grants: readonly NativeAppGrant[]): NativeAppHolderGrants[] {
  const holders = new Map<string, NativeAppHolderGrants>();
  for (const grant of grants) {
    const holder = holderOf(grant);
    const key = holderKey(holder);
    const block = holders.get(key);
    if (block) block.grants.push(grant);
    else holders.set(key, { ...holder, key, grants: [grant] });
  }
  return [...holders.values()];
}

/** An access that this version does not know reads as the smaller one. */
export function grantAccess(grant: Pick<NativeAppGrant, "access">): NativeAppAccess {
  return grant.access === "control" ? "control" : "read";
}
