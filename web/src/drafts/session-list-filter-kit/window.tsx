/** The Sessions window in List: the rail beside the open session. */
import { MessageSquare } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import type { TopbarSlotValue } from "@compozy/ui";

import { SessionPanelToggle } from "@/systems/session/components/session-panel-toggle";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
} from "../always-on-agents-shared/transcript";
import { DraftShell } from "../always-on-agents-shared/draft-shell";
import { ViewToggle } from "../sessions-by-computer-kit/windows";

export function FilterWindow({ children }: { children: ReactNode }) {
  const topbar: TopbarSlotValue = {
    overflow: <ViewToggle value="list" />,
    actions: (
      <>
        <SessionPanelToggle onToggle={() => undefined} open panel="sidebar" />
        <SessionPanelToggle onToggle={() => undefined} open={false} panel="inspector" />
      </>
    ),
  };
  return (
    <DraftShell
      app="sessions"
      glyph={<MessageSquare />}
      leading={<WorkspaceBadge identity={{ kind: "project", name: "compozy" }} variant="chrome" />}
      sessionBadge={2}
      title="Archived list shows children flat instead of nested"
      topbar={topbar}
    >
      <div className="flex min-h-0 min-w-0 flex-1">
        {children}
        <div className="flex min-w-0 flex-1 flex-col border-l border-line">
          <TranscriptColumn>
            <UserTurn>
              The archived list shows subagents and child sessions flat. Nest them under their
              parent and fold them.
            </UserTurn>
            <AgentTurn>
              The archive drops parents that are not archived, so their children land as roots.
              Which parent should hold an archived child whose parent still runs?
            </AgentTurn>
          </TranscriptColumn>
          <div className="mx-auto w-full max-w-3xl px-6 pb-5">
            <DraftComposer placeholder="Type here to answer the agent's question" />
          </div>
        </div>
      </div>
    </DraftShell>
  );
}
