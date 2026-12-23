// Suite: terminal launcher
// Invariant: a terminal that waits for input comes first and is selected, then the ones that run a
// program under their session, then the idle ones behind one row, then the new-terminal places.
// An exited terminal never shows. The list keeps the operator's row when its terminal changes
// state, and no row moves under the pointer.
// Boundary IN: TerminalLauncher with catalog rows, open questions and session titles.
// Boundary OUT: worktree folds and destinations (terminal-aggregate-location.test.tsx), and where
// a terminal opens (use-terminal-launcher-sessions.test.tsx).
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import type { TerminalInfo, TerminalInputRequest } from "@/systems/terminal";
import {
  DETECTED_PASSWORD_REQUEST,
  DEV_SERVER_TERMINAL,
  SSH_STAGING_TERMINAL,
} from "@/systems/terminal/mocks/terminal-fixtures";

import type { TerminalLauncherDestination } from "../../lib/terminal-launcher-model";
import { TerminalLauncher, type TerminalLauncherProps } from "../terminal-launcher";

const destination = (id: string, label: string): TerminalLauncherDestination => ({
  value: id,
  workspaceId: id,
  worktreeId: null,
  label,
  unavailableReason: null,
});

function idle(id: string, sessionId?: string, workspaceId = "ws-atlas"): TerminalInfo {
  return {
    ...DEV_SERVER_TERMINAL,
    id,
    title: id,
    workspace_id: workspaceId,
    ...(sessionId === undefined
      ? {}
      : {
          owner: { session_id: sessionId, home_session_id: sessionId, opened_by: "agent" as const },
        }),
  };
}

function busy(id: string, sessionId?: string, workspaceId?: string): TerminalInfo {
  return {
    ...idle(id, sessionId, workspaceId),
    foreground: { command: "vitest", started_at: "2026-08-25T12:46:10Z" },
  };
}

const question = (terminalId: string): TerminalInputRequest => ({
  ...DETECTED_PASSWORD_REQUEST,
  id: `req-${terminalId}`,
  terminal_id: terminalId,
});

function renderLauncher(overrides: Partial<TerminalLauncherProps> = {}) {
  const props: TerminalLauncherProps = {
    destinations: [destination("ws-atlas", "atlas"), destination("ws-beacon", "beacon")],
    defaultDestination: "ws-beacon",
    running: [],
    projectNames: new Map([
      ["ws-atlas", "atlas"],
      ["ws-beacon", "beacon"],
    ]),
    onOpenNew: vi.fn(),
    onAttach: vi.fn(),
    ...overrides,
  };
  const view = render(<TerminalLauncher {...props} />);
  return {
    props,
    update: (next: Partial<TerminalLauncherProps>) =>
      view.rerender(<TerminalLauncher {...props} {...next} />),
  };
}

const rowIds = () =>
  screen
    .getAllByRole("option")
    .map(row => row.dataset.testid?.replace(/^terminal-launcher-(running-)?/u, ""));
const row = (id: string) => screen.getByTestId(`terminal-launcher-running-${id}`);
const idleRow = () => screen.getByTestId("terminal-launcher-idle");

describe("TerminalLauncher", () => {
  it("Should list questions, then new terminals, then programs by session and the idle fold", () => {
    renderLauncher({
      running: [
        busy("own-shell"),
        busy("build", "sess-a"),
        idle("prompt", "sess-a"),
        busy("server", "sess-b", "ws-beacon"),
        busy("tests", "sess-a"),
        SSH_STAGING_TERMINAL,
        idle("sudo", "sess-b", "ws-beacon"),
      ],
      requests: [question("sudo"), question(SSH_STAGING_TERMINAL.id)],
      sessionTitles: new Map([["sess-a", "Migrate the journal"]]),
    });

    expect(rowIds()).toEqual([
      "sudo",
      "new-ws-atlas",
      "new-ws-beacon",
      "build",
      "tests",
      "server",
      "own-shell",
      "idle",
    ]);
    const session = within(screen.getByRole("group", { name: "Migrate the journal" }));
    expect(session.getAllByRole("option")).toHaveLength(2);
    // The session of `server` is not loaded, so its project names it.
    expect(within(screen.getByRole("group", { name: "beacon" })).getByRole("option")).toBe(
      row("server")
    );
    expect(within(screen.getByRole("group", { name: "No session" })).getByRole("option")).toBe(
      row("own-shell")
    );
  });

  it("Should open the waiting terminal with one Enter, else the default destination", async () => {
    const user = userEvent.setup();
    const { props, update } = renderLauncher({ running: [busy("build"), busy("sudo")] });
    expect(screen.getByTestId("terminal-launcher-new-ws-beacon")).toHaveAttribute(
      "aria-selected",
      "true"
    );

    // The question arrives after the list opened, and nobody has moved yet.
    update({ requests: [question("sudo")] });
    expect(row("sudo")).toHaveAttribute("aria-selected", "true");
    await user.keyboard("{Enter}");
    expect(props.onAttach).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ id: "sudo" }));
    expect(props.onOpenNew).not.toHaveBeenCalled();
  });

  it("Should fold the idle terminals behind one row that the keyboard unfolds", async () => {
    const user = userEvent.setup();
    renderLauncher({ running: [idle("first"), idle("second")] });
    expect(rowIds()).toEqual(["new-ws-atlas", "new-ws-beacon", "idle"]);

    await user.keyboard("{ArrowDown}");
    expect(idleRow()).toHaveAttribute("aria-selected", "true");
    await user.keyboard("{ArrowRight}");
    expect(idleRow()).toHaveAttribute("aria-expanded", "true");
    expect(rowIds()).toEqual(["new-ws-atlas", "new-ws-beacon", "idle", "first", "second"]);

    await user.keyboard("{ArrowDown}");
    expect(row("first")).toHaveAttribute("aria-selected", "true");
    await user.keyboard("{ArrowLeft}");
    expect(idleRow()).toHaveAttribute("aria-selected", "true");
    await user.keyboard("{Enter}");
    expect(idleRow()).toHaveAttribute("aria-expanded", "false");
    expect(rowIds()).toEqual(["new-ws-atlas", "new-ws-beacon", "idle"]);
  });

  it("Should reach a folded idle terminal from the search", async () => {
    const user = userEvent.setup();
    const { props } = renderLauncher({
      running: [
        busy("build", "sess-a"),
        ...Array.from({ length: 38 }, (_, index) => idle(`shell-${index}`, "sess-a")),
        idle("psql", "sess-b"),
      ],
      sessionTitles: new Map([["sess-b", "Quarterly report"]]),
    });

    await user.keyboard("quarterly");
    expect(rowIds()).toEqual(["psql"]);
    await user.keyboard("{Enter}");
    expect(props.onAttach).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ id: "psql" }));
  });

  it("Should keep the operator's row selected while its terminal changes state", async () => {
    const user = userEvent.setup();
    const { update } = renderLauncher({
      running: [busy("build"), busy("tests"), idle("prompt")],
    });
    await user.keyboard("{ArrowDown>2/}");
    expect(row("tests")).toHaveAttribute("aria-selected", "true");

    // The program ends: the row stays in the list instead of folding away.
    update({ running: [busy("build"), idle("tests"), idle("prompt")] });
    expect(row("tests")).toHaveAttribute("aria-selected", "true");

    update({ running: [busy("build"), idle("tests")], requests: [question("tests")] });
    expect(rowIds()[0]).toBe("tests");
    expect(row("tests")).toHaveAttribute("aria-selected", "true");

    // The terminal exits: the default row takes the selection.
    update({ running: [busy("build")] });
    expect(screen.queryByTestId("terminal-launcher-running-tests")).not.toBeInTheDocument();
    expect(screen.getByTestId("terminal-launcher-new-ws-beacon")).toHaveAttribute(
      "aria-selected",
      "true"
    );
  });

  it("Should hold each row in place while the pointer is on the list", () => {
    const { update } = renderLauncher({ running: [busy("build"), busy("tests")] });
    fireEvent.pointerEnter(screen.getByRole("listbox"));

    const next = {
      running: [busy("new"), idle("build"), busy("tests")],
      requests: [question("tests")],
    };
    update(next);
    expect(rowIds().slice(2, 5)).toEqual(["build", "tests", "new"]);
    // The place holds, and the row still tells its new state.
    expect(within(row("tests")).getByRole("img", { name: "Input needed" })).toBeInTheDocument();

    fireEvent.pointerLeave(screen.getByRole("listbox"));
    expect(rowIds()).toEqual(["tests", "new-ws-atlas", "new-ws-beacon", "new", "idle"]);
  });
});
