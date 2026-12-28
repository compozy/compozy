import { SubagentSeenContext } from "../contexts/session-subagents-context-value";
import { SubagentSeenAction } from "./subagents/subagent-seen-action";
import { SubagentDrawerContext } from "../contexts/subagent-drawer-context";
import { use, useEffect, useRef } from "react";

import { useSessionInspectorFocus } from "../hooks/use-session-inspector-focus";
import { useSessionSubagents } from "../hooks/use-session-subagents";
import { sessionSubagentCounts } from "../lib/session-subagent-summary";
import type { SessionPayload } from "../types";
import { SessionInspectorSubagentsSection } from "./subagents/session-inspector-subagents-section";
import type { SubagentOpenOptions } from "./subagents/subagent-card";
import type { SubagentView } from "./subagents/types";

const renderSeenAction = (subagent: SubagentView) => <SubagentSeenAction subagent={subagent} />;

export interface SessionInspectorSubagentsProps {
  session: SessionPayload;
  /** Drill-in (S1 rule): this window, or a new one with ⌘/Ctrl. */
  onOpen?: (subagent: SubagentView, options: SubagentOpenOptions) => void;
}

/**
 * Mounts the inspector's Subagents roster (S10) from the paged list route: the
 * session's direct children only. The host mounts it only while the session's
 * summary reports subagents; it lands in view when the sidebar chip asked.
 */
export function SessionInspectorSubagents({ session, onOpen }: SessionInspectorSubagentsProps) {
  const drawer = use(SubagentDrawerContext);
  const roster = useSessionSubagents(session.workspace_id ?? "", session.id);
  const focus = useSessionInspectorFocus(session.id, "subagents");
  const anchor = useRef<HTMLDivElement>(null);
  const ready = roster.subagents.length > 0;
  const { requested, land } = focus;
  // The summary already says how many there are, so the section keeps its place while they load.
  const summary = sessionSubagentCounts(session);
  const loading = !ready && !roster.complete && !roster.failed && summary !== null;

  useEffect(() => {
    if (!requested || !ready) return;
    anchor.current?.scrollIntoView({ block: "start" });
    land();
  }, [requested, ready, land]);

  return (
    <div ref={anchor}>
      <SubagentSeenContext value={renderSeenAction}>
        <SessionInspectorSubagentsSection
          subagents={roster.subagents}
          pending={loading ? summary : undefined}
          onOpen={
            drawer
              ? (subagent, options) => drawer.open(subagent, options, session.workspace_id ?? "")
              : onOpen
          }
          onStop={roster.stop}
        />
      </SubagentSeenContext>
    </div>
  );
}
