import {
  useSessionTerminalActions,
  type SessionTerminalProps,
} from "../hooks/use-session-terminal-actions";
import { SessionTerminalButton } from "./session-terminal-button";
import { SessionTerminalList } from "./session-terminal-list";

export type { SessionTerminalProps };

/** The Terminal button of the session header, with the session's terminals behind it. */
export function SessionTerminalActions({
  shortcut,
  ...props
}: SessionTerminalProps & { windowId: string; shortcut?: string }) {
  const actions = useSessionTerminalActions(props);
  if (!actions) return null;
  const { summary, shown, toggle, opensList, listOpen, setListOpen, list } = actions;
  return (
    <SessionTerminalButton
      listOpen={listOpen}
      onListOpenChange={setListOpen}
      onToggle={toggle}
      opensList={opensList}
      shortcut={shortcut}
      shown={shown}
      summary={summary}
    >
      <SessionTerminalList {...list} />
    </SessionTerminalButton>
  );
}
