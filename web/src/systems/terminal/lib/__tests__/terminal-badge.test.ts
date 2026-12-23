// Invariant: exact scoped approval metadata combines with owner-filtered input requests.
// Owner: terminal badge projection; canonical suite: this file.
import { describe, expect, it } from "vitest";

import {
  projectTerminalBadge,
  terminalIndicator,
  terminalProgram,
  terminalTabLabel,
} from "../terminal-badge";
import { DEV_SERVER_TERMINAL } from "../../mocks/terminal-fixtures";
import type { TerminalActivity } from "../terminal-contract-schema";
import type { TerminalInputRequest } from "../../types";

function inputRequest(overrides: Partial<TerminalInputRequest> = {}): TerminalInputRequest {
  return {
    id: "req-3f8a",
    terminal_id: "term-9cd7e14b2a66",
    profile_id: "profile-work",
    profile_name: "work",
    reason: "sudo password",
    prompt_excerpt: "Password:",
    redacted: true,
    requested_at: "2026-08-25T12:44:00Z",
    requester: { kind: "agent", id: "agent-coder" },
    ...overrides,
  };
}

describe("projectTerminalBadge", () => {
  it("Should reserve attention for input and bells and keep a manually named tab", () => {
    const terminal = DEV_SERVER_TERMINAL;
    const busy: TerminalActivity = {
      state: "busy",
      revision: "shell.2",
      reasons: ["foreground_process"],
      command: "git",
    };
    const signal = terminalIndicator(terminal, busy, false, false, "en");
    expect(signal).toMatchObject({ state: "running", label: "Running git" });
    expect(terminalTabLabel(terminal, signal, "src", "en")).toBe(terminal.title);
    expect(terminalTabLabel({ ...terminal, title: "" }, signal, "src", "en")).toBe("git · src");
    expect(terminalIndicator(terminal, busy, false, true, "en")?.kind).toBe("bell");
    expect(terminalIndicator(terminal, busy, true, true, "en")?.kind).toBe("input");
    expect(
      terminalIndicator(terminal, { ...busy, command: "git --token=secret" }, false, false, "en")
        ?.label
    ).toBe("Running");
    expect(
      terminalIndicator(terminal, { ...busy, reasons: ["recording"] }, false, false, "en")
    ).toBeUndefined();
    expect(terminalIndicator(terminal, undefined, false, false, "en")).toBeUndefined();
  });

  it("Should read the program from the terminal and fall back to its activity", () => {
    const terminal = {
      ...DEV_SERVER_TERMINAL,
      foreground: { command: "vitest", started_at: "2026-08-25T12:46:10Z" },
    };
    const activity: TerminalActivity = {
      state: "busy",
      revision: "shell.2",
      reasons: ["foreground_process"],
      command: "git",
    };
    expect(terminalProgram(terminal, activity)).toBe("vitest");
    expect(terminalIndicator(terminal, undefined, false, false, "en")).toMatchObject({
      state: "running",
      command: "vitest",
    });
    // An older daemon names the program in the activity only.
    expect(terminalProgram(DEV_SERVER_TERMINAL, activity)).toBe("git");
    expect(terminalProgram({ ...terminal, state: "exited" }, activity)).toBeUndefined();
  });

  it("Should combine scoped exact approvals with only input requests owned by the profile", () => {
    expect(
      projectTerminalBadge({
        scopeKey: "work-scope",
        profileId: "profile-work",
        inputRequests: [
          inputRequest(),
          inputRequest({ id: "req-9c11" }),
          inputRequest({ id: "foreign", profile_id: "profile-personal" }),
        ],
        pendingApprovalCount: 1,
      })
    ).toEqual({ scopeKey: "work-scope", count: 3 });
  });
});
