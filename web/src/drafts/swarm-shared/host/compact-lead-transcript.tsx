/**
 * Lead transcript and composer for compact split windows (S1 narrow head and S2 drawer splits).
 */
import {
  AgentTurn,
  TranscriptColumn,
  UserTurn,
  WorkingLine,
} from "../../always-on-agents-shared/transcript";
import { LEAD_TRANSCRIPT_TURNS } from "../fixtures/sessions";
import { HostComposer } from "./host-session-window";
import { DEFAULT_HOST_COMPOSER_PLACEHOLDER } from "./host-window-constants";

export function CompactLeadTranscript() {
  return (
    <>
      <TranscriptColumn className="px-4 py-4">
        {LEAD_TRANSCRIPT_TURNS.map(turn =>
          turn.role === "user" ? (
            <UserTurn key={turn.id}>{turn.text}</UserTurn>
          ) : (
            <AgentTurn key={turn.id}>{turn.text}</AgentTurn>
          )
        )}
        <WorkingLine who="Lead" />
      </TranscriptColumn>
      <HostComposer placeholder={DEFAULT_HOST_COMPOSER_PLACEHOLDER} />
    </>
  );
}
