import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import {
  AGENT_SUDO_TERMINAL,
  TERMINAL_FIXTURE_SESSION,
} from "@/systems/terminal/mocks/terminal-fixtures";
import { sessionTerminals } from "@/systems/terminal/parts";

import { listedSessionTerminals, sessionTerminalSummary } from "../../lib/session-terminal-summary";
import {
  SESSION_TERMINAL_STATES,
  type SessionTerminalsState,
} from "../../mocks/session-terminal-fixtures";
import { SessionTerminalButton } from "../session-terminal-button";
import { SessionTerminalList } from "../session-terminal-list";

interface HeaderProps {
  state: SessionTerminalsState;
  status?: "ready" | "loading" | "failed";
  /** The first terminal is on screen beside the chat. */
  shown?: boolean;
  listOpen?: boolean;
  /** A session that can only be read. */
  readOnly?: boolean;
  stoppingFirst?: boolean;
  /** The first ended command starts again. */
  startingFirst?: boolean;
}

/** The button and its list, on the same projection that the session header uses. */
function SessionTerminalHeader({
  state,
  status = "ready",
  shown = false,
  listOpen = false,
  readOnly = false,
  stoppingFirst = false,
  startingFirst = false,
}: HeaderProps) {
  const locale = useLocale();
  const { terminals, requests } = SESSION_TERMINAL_STATES[state];
  const model = sessionTerminals(terminals, requests, TERMINAL_FIXTURE_SESSION);
  const first = model.terminals[0]?.terminal.id;
  const firstEnded = model.terminals.find(row => row.terminal.ended)?.terminal.id;
  const idle = model.terminals.filter(row => row.state === "idle");
  return (
    <SessionTerminalButton
      listOpen={listOpen}
      onListOpenChange={fn()}
      onToggle={fn()}
      opensList={listOpen || model.liveCount > 1}
      shortcut="⌥⌘T"
      shown={shown}
      summary={sessionTerminalSummary(model, status === "failed", locale)}
    >
      <SessionTerminalList
        closingIdle={false}
        creating={false}
        onCloseIdle={!readOnly && idle.length > 1 ? fn() : undefined}
        onCreate={readOnly ? undefined : fn()}
        onHide={shown ? fn() : undefined}
        onOpen={fn()}
        onRemove={readOnly ? undefined : fn()}
        onRestartableChange={readOnly ? undefined : fn()}
        onRetry={fn()}
        onRunAgain={readOnly ? undefined : fn()}
        onStop={readOnly ? undefined : fn()}
        rows={listedSessionTerminals(model.terminals).map(row => ({
          row,
          detail: row.terminal.id === AGENT_SUDO_TERMINAL.id ? "Checkout reviewer" : undefined,
          current: shown && row.terminal.id === first,
          starting: startingFirst && row.terminal.id === firstEnded,
        }))}
        status={status}
        stopping={new Set(stoppingFirst && first ? [first] : [])}
      />
    </SessionTerminalButton>
  );
}

/**
 * The Terminal button of the session header, and the list of the terminals that the session and
 * its subagents opened.
 */
const meta = {
  title: "systems/session/components/SessionTerminal",
  component: SessionTerminalHeader,
  parameters: { layout: "centered" },
} satisfies Meta<typeof SessionTerminalHeader>;
export default meta;
type Story = StoryObj<typeof meta>;

/** No terminal: the icon only. A click opens a new one beside the chat. */
export const Empty: Story = { args: { state: "empty" } };

/** An idle shell adds to the count and gives no mark. */
export const OneIdle: Story = { args: { state: "one" } };

export const OneRunning: Story = { args: { state: "running" } };

/** The terminal is on screen beside the chat, so the button is pressed. */
export const OnScreen: Story = { args: { state: "running", shown: true } };

/** Input outranks the running mark. */
export const NeedsInput: Story = { args: { state: "input" } };

export const MoreThan99: Story = { args: { state: "full" } };

export const CouldNotLoad: Story = { args: { state: "empty", status: "failed" } };

/** What needs the operator comes first. A subagent's terminal carries the agent's name. */
export const List: Story = { args: { state: "input", listOpen: true } };

export const ListOnScreen: Story = { args: { state: "many", listOpen: true, shown: true } };

/** The row keeps its place while the program gets the interrupt. */
export const ListStopping: Story = {
  args: { state: "many", listOpen: true, stoppingFirst: true },
};

/** An archived or superseded session, and the view of all profiles. */
export const ListReadOnly: Story = { args: { state: "many", listOpen: true, readOnly: true } };

export const ListLoading: Story = { args: { state: "empty", status: "loading", listOpen: true } };

export const ListCouldNotLoad: Story = {
  args: { state: "empty", status: "failed", listOpen: true },
};

/** After a restart: what runs, then what the restart ended. Only live terminals count. */
export const ListAfterRestart: Story = { args: { state: "restarted", listOpen: true } };

export const ListStartingAgain: Story = {
  args: { state: "restarted", listOpen: true, startingFirst: true },
};

/** An agent marked the dev server, so it starts again after a restart. Its menu turns that off. */
export const ListMarked: Story = { args: { state: "marked", listOpen: true } };

export const ListMarkOff: Story = { args: { state: "mark_off", listOpen: true } };

/** The dev server did not come back, and its row says why. */
export const ListNotStarted: Story = { args: { state: "not_started", listOpen: true } };

/** More than four ended terminals fold behind one button. */
export const ListManyEnded: Story = { args: { state: "restarted_many", listOpen: true } };
