/** What sits behind the palette: the list and one open session. */
import type { ReactNode } from "react";

import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
} from "../always-on-agents-shared/transcript";
import { ACTIVE, ARCHIVE_CONTEXT, ARCHIVED } from "../session-list-filter-kit/fixtures";
import { FilterRail } from "../session-list-filter-kit/rail";
import { corpusSession } from "./corpus";
import { SearchDesk } from "./desk";

const OPEN_ID = "a2";
const DATA = { active: ACTIVE, archived: ARCHIVED, archiveContext: ARCHIVE_CONTEXT };

export function OpenSession() {
  return (
    <>
      <TranscriptColumn>
        <UserTurn>
          The archived list shows subagents and child sessions flat. Nest them under their parent
          and fold them.
        </UserTurn>
        <AgentTurn>
          The archive drops parents that are not archived, so their children land as roots. Which
          parent should hold an archived child whose parent still runs?
        </AgentTurn>
      </TranscriptColumn>
      <div className="mx-auto w-full max-w-3xl px-6 pb-5">
        <DraftComposer placeholder="Type here to answer the agent's question" />
      </div>
    </>
  );
}

export function PaletteDesk({ palette, scope }: { palette: ReactNode; scope?: string }) {
  return (
    <SearchDesk
      overlay={palette}
      rail={<FilterRail currentRow={OPEN_ID} data={DATA} initialShelf="active" />}
      scope={scope}
      session={corpusSession(OPEN_ID)!.session}
    >
      <OpenSession />
    </SearchDesk>
  );
}
