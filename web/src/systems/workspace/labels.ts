import * as m from "@compozy/i18n/messages/workspace";
/** Spoken and tooltip form of a workspace's working-session count. */
export function workspaceWorkingLabel(count: number): string {
  return count === 1 ? m.workspace_working_one() : m.workspace_working_many({ count: count });
}
