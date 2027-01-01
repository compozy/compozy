import {
  useSessionEndedTerminals,
  type UseSessionEndedTerminalsOptions,
} from "../hooks/use-session-ended-terminals";
import { SessionEndedTerminalsRow } from "./session-ended-terminals-row";

/** The terminals of one session that a restart ended, until they run again or leave the list. */
export function SessionEndedTerminals(props: UseSessionEndedTerminalsOptions) {
  const { terminals, agentKnows, starting, open, runAgain, showAll } =
    useSessionEndedTerminals(props);
  return (
    <SessionEndedTerminalsRow
      agentKnows={agentKnows}
      onOpen={open ? ({ terminal }) => open(terminal.id) : undefined}
      onRunAgain={runAgain ? ({ terminal }) => runAgain(terminal) : undefined}
      onShowAll={showAll}
      starting={starting}
      terminals={terminals}
    />
  );
}
