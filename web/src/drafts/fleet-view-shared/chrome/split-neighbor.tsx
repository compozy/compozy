/** The session window that shares the tab with a narrow map. */
import { OsWindowSurface } from "@/systems/os/components/os-window-surface";

import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
} from "../../always-on-agents-shared/transcript";
import { AgentTileMark } from "./agent-tile-mark";

export function SplitNeighbor() {
  return (
    <OsWindowSurface
      className="min-w-0 flex-1 border-r border-line"
      glyph={<AgentTileMark name="Release watch" />}
      onClose={() => undefined}
      title="Release watch"
    >
      <div className="flex min-h-0 flex-1 flex-col">
        <TranscriptColumn>
          <UserTurn>Tell me when the new release is out.</UserTurn>
          <AgentTurn>
            The last release is v0.8.20. I check again at 15:00 and write here when I find a new
            one.
          </AgentTurn>
        </TranscriptColumn>
        <DraftComposer placeholder="Ask for a follow-up" />
      </div>
    </OsWindowSurface>
  );
}
