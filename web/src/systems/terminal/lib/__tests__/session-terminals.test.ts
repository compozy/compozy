// Invariant: a session owns the terminals that it or its subagents opened, and the one that needs
// a person comes first. An agent on another computer owns its terminal from there, so no session
// here lists it, also when an ID matches. Owner: session terminal projection; canonical suite: this file.
import { describe, expect, it } from "vitest";

import {
  AGENT_IDLE_TERMINAL,
  AGENT_RUNNING_TERMINAL,
  AGENT_SUDO_TERMINAL,
  DETECTED_PASSWORD_REQUEST,
  DEV_SERVER_TERMINAL,
  REMOTE_AGENT_TERMINAL,
  serverDidNotStart,
  TERMINAL_FIXTURE_SESSION,
  TERMINAL_FIXTURE_SUBAGENT_SESSION,
} from "../../mocks/terminal-fixtures";
import { sessionTerminals, sessionTerminalTitle } from "../session-terminals";

const CATALOG = [
  DEV_SERVER_TERMINAL,
  AGENT_IDLE_TERMINAL,
  AGENT_RUNNING_TERMINAL,
  AGENT_SUDO_TERMINAL,
];

describe("sessionTerminals", () => {
  it("Should list own and subagent terminals with the open question first", () => {
    const model = sessionTerminals(CATALOG, [DETECTED_PASSWORD_REQUEST], TERMINAL_FIXTURE_SESSION);
    expect(model.terminals.map(row => [row.terminal.id, row.state])).toEqual([
      [AGENT_SUDO_TERMINAL.id, "input"],
      [AGENT_RUNNING_TERMINAL.id, "running"],
      [AGENT_IDLE_TERMINAL.id, "idle"],
    ]);
    expect(model).toMatchObject({ liveCount: 3, mark: "input" });
  });

  it("Should keep a subagent's list to its own terminals", () => {
    const model = sessionTerminals(CATALOG, [], TERMINAL_FIXTURE_SUBAGENT_SESSION);
    expect(model.terminals.map(row => row.terminal.id)).toEqual([AGENT_SUDO_TERMINAL.id]);
    expect(model.mark).toBe("running");
  });

  it("Should give an idle shell no mark and an exited terminal no count", () => {
    const exited = { ...AGENT_RUNNING_TERMINAL, state: "exited" as const, foreground: undefined };
    const model = sessionTerminals([exited, AGENT_IDLE_TERMINAL], [], TERMINAL_FIXTURE_SESSION);
    expect(model).toMatchObject({ liveCount: 1, mark: null });
    expect(model.terminals.map(row => row.state)).toEqual(["idle", "exited"]);
  });

  it.each([
    { reason: "port_in_use", mark: "input" },
    { reason: "a_reason_of_a_later_daemon", mark: "input" },
    { reason: "operator_stop", mark: "running" },
    { reason: "disabled", mark: "running" },
  ])("Should mark a command that did not start again: $reason", ({ reason, mark }) => {
    const server = serverDidNotStart({ reason });
    const model = sessionTerminals([AGENT_RUNNING_TERMINAL, server], [], TERMINAL_FIXTURE_SESSION);
    // It waits for a person only when nobody chose that it stays ended.
    expect(model).toMatchObject({ liveCount: 1, mark });
  });

  it("Should claim nothing from a daemon that names no owner", () => {
    expect(sessionTerminals([DEV_SERVER_TERMINAL], [], TERMINAL_FIXTURE_SESSION).terminals).toEqual(
      []
    );
  });

  it("Should not give a session here the terminal of an agent on another computer", () => {
    const owner = {
      ...REMOTE_AGENT_TERMINAL.owner!,
      session_id: TERMINAL_FIXTURE_SESSION,
      home_session_id: TERMINAL_FIXTURE_SESSION,
    };
    const model = sessionTerminals(
      [{ ...REMOTE_AGENT_TERMINAL, owner }],
      [],
      TERMINAL_FIXTURE_SESSION
    );
    expect(model.terminals).toEqual([]);
  });

  it("Should name a terminal by its program, then its title, then its folder", () => {
    expect(sessionTerminalTitle(AGENT_RUNNING_TERMINAL, "en")).toBe("vitest");
    expect(sessionTerminalTitle(DEV_SERVER_TERMINAL, "en")).toBe("dev server");
    expect(sessionTerminalTitle(AGENT_IDLE_TERMINAL, "en")).toBe("atlas-api");
  });
});
