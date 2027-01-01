import { describe, expect, it } from "vitest";

import {
  DEV_SERVER_TERMINAL,
  endedByRestart,
  PSQL_TERMINAL,
  SSH_STAGING_TERMINAL,
  startedAgain,
} from "../../mocks/terminal-fixtures";
import {
  parseTerminalCatalogEvent,
  reconcileTerminalCatalog,
  terminalCatalogStreamPath,
  TerminalCatalogProtocolError,
} from "../terminal-catalog-stream";

describe("parseTerminalCatalogEvent", () => {
  it.each([
    ["a malformed projection", "terminal.created", { terminal: { id: "incomplete" } }],
    ["an unknown enum", "terminal.mode_changed", { terminal_id: "term-1", mode: "future" }],
    [
      "a non-boolean cleanup flag",
      "terminal.closed",
      {
        terminal_id: DEV_SERVER_TERMINAL.id,
        exit: { ...SSH_STAGING_TERMINAL.exit, background_cleanup_failed: null },
      },
    ],
    [
      "an unknown extra field",
      "terminal.mode_changed",
      { terminal_id: "term-1", mode: "pty", secret: "hidden" },
    ],
  ])("Should make %s explicit for a registered event", (_case, eventName, payload) => {
    expect(() => parseTerminalCatalogEvent(eventName, payload)).toThrow(
      TerminalCatalogProtocolError
    );
  });

  it("Should omit payload details from protocol errors", () => {
    const secret = "do-not-report-this-payload";

    const error = captureProtocolError(() =>
      parseTerminalCatalogEvent("terminal.created", { terminal: { secret } })
    );

    expect(error.message).not.toContain(secret);
  });

  // The daemon names the owner on close and delete frames (aggregate stream, path streams too).
  it("Should accept the owner fields on close and drop a deleted terminal", () => {
    const closed = parseTerminalCatalogEvent("terminal.closed", {
      terminal_id: DEV_SERVER_TERMINAL.id,
      exit: null,
      workspace_id: "ws-atlas",
      profile_id: "prof_1",
    });
    expect(closed).toEqual({
      name: "terminal.closed",
      terminalId: DEV_SERVER_TERMINAL.id,
      exit: null,
    });

    const deleted = parseTerminalCatalogEvent("terminal.deleted", {
      terminal_id: DEV_SERVER_TERMINAL.id,
      workspace_id: "",
      profile_id: "prof_1",
    });
    expect(
      reconcileTerminalCatalog([DEV_SERVER_TERMINAL, PSQL_TERMINAL], deleted!).map(t => t.id)
    ).toEqual([PSQL_TERMINAL.id]);
  });

  it("Should retain cleanup outcomes on a closed terminal and a later snapshot", () => {
    const path = terminalCatalogStreamPath("ws", "work");
    expect(new URL(path, "http://localhost").searchParams.get("include_cleanup")).toBe("true");
    const exit = {
      ...SSH_STAGING_TERMINAL.exit,
      background_processes_stopped: true,
      background_cleanup_failed: false,
    };
    const terminal = { ...DEV_SERVER_TERMINAL, state: "exited", exit };
    const closed = parseTerminalCatalogEvent("terminal.closed", { terminal_id: terminal.id, exit });
    expect(reconcileTerminalCatalog([DEV_SERVER_TERMINAL], closed!)).toStrictEqual([terminal]);
    const snapshot = parseTerminalCatalogEvent("terminal.snapshot", { terminals: [terminal] });
    expect(reconcileTerminalCatalog([], snapshot!)).toStrictEqual([terminal]);
  });

  it("Should not end a run with the close of the run before it", () => {
    const second = startedAgain(endedByRestart());
    const close = (run: number) =>
      parseTerminalCatalogEvent("terminal.closed", {
        terminal_id: second.id,
        exit: null,
        cause: "daemon_restarted",
        run,
      })!;
    expect(reconcileTerminalCatalog([second], close(1))).toEqual([second]);
    expect(reconcileTerminalCatalog([second], close(2))[0]?.state).toBe("exited");
  });

  it("Should replace the list with an aggregate reset snapshot", () => {
    const snapshot = parseTerminalCatalogEvent("terminal.snapshot", {
      terminals: [PSQL_TERMINAL],
      reset: true,
    });
    expect(reconcileTerminalCatalog([DEV_SERVER_TERMINAL], snapshot!)).toEqual([PSQL_TERMINAL]);
  });

  it("Should replace a row on update without reviving a deleted one", () => {
    const running = {
      ...DEV_SERVER_TERMINAL,
      foreground: { command: "vitest", started_at: "2026-08-25T12:46:10Z" },
    };
    const updated = parseTerminalCatalogEvent("terminal.updated", { terminal: running });
    expect(reconcileTerminalCatalog([DEV_SERVER_TERMINAL, PSQL_TERMINAL], updated!)).toEqual([
      running,
      PSQL_TERMINAL,
    ]);
    expect(reconcileTerminalCatalog([PSQL_TERMINAL], updated!)).toEqual([PSQL_TERMINAL]);
  });

  it("Should ignore an unregistered event name", () => {
    expect(parseTerminalCatalogEvent("terminal.future", { anything: true })).toBeNull();
  });

  it.each([
    "terminal.input_requested",
    "terminal.input_provided",
    "terminal.recording_started",
    "terminal.recording_stopped",
  ] as const)("Should ignore hook event %s — it is not a catalog frame", eventName => {
    expect(
      parseTerminalCatalogEvent(eventName, {
        terminal_id: "term-1",
        request_id: "req-3f8a",
        redacted: true,
      })
    ).toBeNull();
  });
});

function captureProtocolError(run: () => void): TerminalCatalogProtocolError {
  try {
    run();
  } catch (error) {
    if (error instanceof TerminalCatalogProtocolError) return error;
    throw error;
  }
  throw new Error("expected a terminal catalog protocol error");
}
