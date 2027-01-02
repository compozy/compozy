import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { use, type ReactNode } from "react";

import type { SubagentOpenOptions } from "../components/subagents/subagent-card";
import { SubagentSeenAction } from "../components/subagents/subagent-seen-action";
import type { SubagentView } from "../components/subagents/types";
import { SubagentDrawerContext } from "./subagent-drawer-context";
import { useSubagentComputers } from "../hooks/use-subagent-computers";
import { useSubagentTarget } from "../hooks/use-subagent-target";
import {
  SessionSubagentsContext,
  SubagentNavigationContext,
  SubagentSeenContext,
} from "./session-subagents-context-value";

const renderSeenAction = (subagent: SubagentView) => <SubagentSeenAction subagent={subagent} />;

/**
 * Names the rendered session's roster for the transcript's cards, the composer
 * banner and the status line (S1–S7), and wires card drill-in to the window.
 */
export function SessionSubagentsProvider({
  workspaceId,
  sessionId,
  children,
}: {
  workspaceId: string;
  sessionId: string;
  children: ReactNode;
}) {
  const navigation = use(SubagentNavigationContext);
  const drawer = use(SubagentDrawerContext);
  const computerId = useCurrentComputerId();
  const remote = isRemoteComputerId(computerId);
  const targetOf = useSubagentTarget();
  const withComputers = useSubagentComputers();
  const onOpen = drawer
    ? (subagent: SubagentView, options: SubagentOpenOptions) =>
        drawer.open(
          { ...subagent, parent_session_id: subagent.parent_session_id || sessionId },
          options,
          workspaceId,
          ...(remote ? ([computerId] as const) : [])
        )
    : navigation
      ? (subagent: SubagentView, { newWindow }: SubagentOpenOptions) => {
          const target = targetOf(subagent, workspaceId);
          if (target) navigation.openSession(target, { newWindow });
        }
      : undefined;
  return (
    <SessionSubagentsContext value={{ workspaceId, sessionId, onOpen, withComputers }}>
      <SubagentSeenContext value={renderSeenAction}>{children}</SubagentSeenContext>
    </SessionSubagentsContext>
  );
}
