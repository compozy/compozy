import * as m from "@compozy/i18n/messages/session_subagents";
import type { SubagentLocationView } from "./types";

export interface SubagentLocationRow {
  label: string;
  value: string;
}

/** Workspace/worktree rows only where the child differs from its parent (UT-W08). */
export function subagentLocationRows(
  child: SubagentLocationView | undefined,
  parent: SubagentLocationView | undefined
): SubagentLocationRow[] {
  const rows: SubagentLocationRow[] = [];
  const workspace = child?.workspace?.trim();
  if (workspace && workspace !== parent?.workspace?.trim()) {
    rows.push({ label: m.session_subagents_workspace(), value: workspace });
  }
  const worktree = child?.worktree?.trim();
  if (worktree && worktree !== parent?.worktree?.trim()) {
    rows.push({ label: m.session_subagents_worktree(), value: worktree });
  }
  return rows;
}
