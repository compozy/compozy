/**
 * The setup of the moves between two linked computers (`remotetest -scenario session-move`): its
 * barriers, its windows, and the CLI of the controller.
 */
import { execFile } from "node:child_process";
import { access, rm, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { promisify } from "node:util";

import type { Locator, Page } from "@playwright/test";

import { appWindow, sessionWindow } from "./os-navigation";
import { cliSessionPrompt, expect, type RemoteComputersLab as MoveLab } from "./remote-computers";
import { sessionWindowSelectors } from "./selectors";

const execFileAsync = promisify(execFile);

export const MOVE_TIMEOUT = 90_000;
/** A prompt joins its turn; a gated turn ends only after the test opens its barrier. */
export const TURN_TIMEOUT = MOVE_TIMEOUT * 2;

/** The lab's fixture barriers (`internal/testutil/remotetest/cmd/remotetest/session_move.go`). */
export const BARRIER = {
  /** Releases the proposing turn after its card was confirmed. */
  proposeRelease: "propose-release",
  /** Lets the "spawn" turn open its terminal after the move is admitted. */
  spawnRelease: "spawn-release",
  /** The "hold" turn runs: input sent now queues behind it. */
  holdStarted: "hold-started",
  /** Ends the "hold" turn. */
  holdRelease: "hold-release",
  /** Makes the target's worktree setup hold until `setupRelease`. */
  setupHold: "setup-hold",
  /** The target's setup created it: the move is in `setup_running`. */
  setupStarted: "setup-started",
  setupRelease: "setup-release",
  /** While it exists, the lab's Cloud refuses the reservation of an agent move. */
  agentMoveRefuse: "agent-move-refuse",
} as const;

/** The always-on agent that the lab defines on the controller only. */
export const LAB_ALWAYS_ON_AGENT = "companion";

function barrierPath(lab: MoveLab, name: string): string {
  if (!lab.barrier_dir) throw new Error("The session-move scenario did not seed its barriers.");
  return join(lab.barrier_dir, name);
}

/** Creates a barrier file: the step that waits on it continues. */
export async function openBarrier(lab: MoveLab, name: string): Promise<void> {
  await writeFile(barrierPath(lab, name), "");
}

/** Removes a barrier file: the next step passes it. */
export async function closeBarrier(lab: MoveLab, name: string): Promise<void> {
  await rm(barrierPath(lab, name), { force: true });
}

/** Waits until the lab created a barrier file: the gated step reached that point. */
export async function awaitBarrier(lab: MoveLab, name: string): Promise<void> {
  const path = barrierPath(lab, name);
  await expect
    .poll(
      () =>
        access(path).then(
          () => true,
          () => false
        ),
      { timeout: MOVE_TIMEOUT }
    )
    .toBe(true);
}

export function moveTarget(lab: MoveLab): { id: string; name: string } {
  const host = lab.computers[0];
  if (!host?.id || !lab.session_id || !lab.session_title || !lab.source_computer) {
    throw new Error("The session-move scenario did not seed its computers and session.");
  }
  return { id: host.id, name: host.name };
}

async function sessionSidebar(session: Locator): Promise<Locator> {
  const sidebar = session.getByTestId("session-sidebar");
  await expect(sidebar).toBeAttached();
  if ((await sidebar.getAttribute("data-state")) === "closed") {
    await session.getByRole("button", { name: "Open sessions sidebar" }).click();
  }
  await expect(sidebar).toHaveAttribute("data-state", "open");
  return sidebar;
}

/** The session window that shows a session's copy on `computerId`, once a move retargets it. */
export async function windowOnComputer(page: Page, computerId: string): Promise<Locator> {
  const session = page.locator(
    `[data-slot="os-window-surface"][data-app="session"][data-instance-key^="${computerId}:"]`
  );
  await expect(session).toBeVisible({ timeout: MOVE_TIMEOUT });
  return session;
}

/** Session details names the computer: the head shows a healthy computer only when it has room. */
export async function expectSessionComputer(
  page: Page,
  session: Locator,
  computerId: string
): Promise<void> {
  const details = await sessionWindowSelectors(session).openSessionDetails();
  await expect(details.getByTestId(`session-computer-chip-${computerId}`)).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(details).toBeHidden();
}

/** Opens the seeded session in the session window and returns that window. */
export async function openSeededSession(page: Page, lab: MoveLab): Promise<Locator> {
  await page.goto("/sessions", { waitUntil: "domcontentloaded" });
  const session = appWindow(page, "session");
  await expect(session).toBeVisible();
  const sidebar = await sessionSidebar(session);
  const row = sidebar
    .locator('[data-slot="session-list-row"]')
    .filter({ hasText: lab.session_title ?? "" });
  await expect(row).toBeVisible({ timeout: 20_000 });
  await row.click();
  return session;
}

/** Move ▸ "Continue on another computer…" from the session's row menu. */
export async function openMoveDialog(
  page: Page,
  session: Locator,
  sessionId: string
): Promise<Locator> {
  const actions = session.getByTestId(`session-row-actions-${sessionId}`);
  await actions.hover();
  await actions.click();
  await page.getByRole("menuitem", { name: "Move", exact: true }).hover();
  await page.getByRole("menuitem", { name: "Continue on another computer…" }).click();
  const dialog = page.getByTestId("session-move-dialog");
  await expect(dialog).toBeVisible();
  return dialog;
}

/**
 * Chooses the destination in the dialog's picker: the trigger opens a popup list, the option
 * selects, and the trigger then names the chosen computer.
 */
export async function chooseTarget(
  page: Page,
  dialog: Locator,
  target: { id: string; name: string }
): Promise<void> {
  const trigger = dialog.getByTestId("session-move-target-picker");
  await expect(trigger).toBeEnabled({ timeout: 20_000 });
  await trigger.click();
  const option = page.getByTestId(`session-move-target-${target.id}`);
  await expect(option).toBeVisible({ timeout: 20_000 });
  await option.click();
  await expect(trigger).toHaveAttribute("aria-label", `Destination computer: ${target.name}`);
}

/**
 * Runs `body` while a CLI prompt's turn holds at `barrier`. The prompt returns only when its turn
 * ends, so it starts without an await. `release` opens the barrier. The cleanup opens it if the
 * body did not, then joins the prompt, so no turn or CLI process outlives the case.
 */
export async function withHeldTurn(
  lab: MoveLab,
  message: string,
  barrier: string,
  body: (release: () => Promise<void>) => Promise<void>
): Promise<void> {
  const turn = Promise.allSettled([
    cliSessionPrompt(lab, lab.session_id ?? "", message, { timeout: TURN_TIMEOUT }),
  ]);
  let released = false;
  const release = async () => {
    if (released) return;
    await openBarrier(lab, barrier);
    released = true;
  };
  const [scenario] = await Promise.allSettled([body(release)]);
  const [cleanup] = await Promise.allSettled([release()]);
  const [prompt] = await turn;
  for (const result of [scenario, cleanup, prompt]) {
    if (result.status === "rejected") throw result.reason;
  }
}

function cliEnv(lab: MoveLab): NodeJS.ProcessEnv {
  return {
    ...process.env,
    HOME: lab.controller.operator_home,
    COMPOZY_HOME: lab.controller.home,
    COMPOZY_CLOUD_URL: lab.cloud_url,
    COMPOZY_SESSION_ID: "",
    COMPOZY_AGENT: "",
    COMPOZY_PROFILE: "",
    COMPOZY_WORKSPACE: "",
  };
}

interface MoveRecord {
  move_id: string;
  phase?: string;
  target?: { session_id?: string };
  source_worktree?: { disposition?: string; reason?: string };
}

/** Runs one CLI command on the controller and reads its JSON. */
export async function cliJSON<T>(lab: MoveLab, args: readonly string[]): Promise<T> {
  const binary = process.env.COMPOZY_TEST_DAEMON_BIN;
  if (!binary) throw new Error("COMPOZY_TEST_DAEMON_BIN is required for CLI commands.");
  const { stdout } = await execFileAsync(binary, [...args, "--json"], {
    cwd: lab.controller.operator_home,
    env: cliEnv(lab),
    timeout: MOVE_TIMEOUT,
  });
  return JSON.parse(stdout) as T;
}

function cliMove(lab: MoveLab, args: readonly string[]): Promise<MoveRecord> {
  return cliJSON<MoveRecord>(lab, ["session", "move-to-computer", ...args]);
}

/**
 * Moves a session through the CLI to set up a case. `--yes --json` waits until the move settles
 * and the source decides on its worktree, then prints the move record.
 */
export async function cliMoveSession(
  lab: MoveLab,
  sessionId: string,
  computer: string
): Promise<MoveRecord> {
  return cliMove(lab, [sessionId, "--to", computer, "--yes"]);
}

/**
 * Moves a session and edits its worktree after the capture, while the target's setup holds at its
 * barrier (`setup_running`). The source then keeps the worktree as `changed_after_move` instead of
 * removing it. An edit after `cliMoveSession` returns is too late: the source removes a matching
 * worktree at once.
 */
export async function cliMoveSessionWithLateEdit(
  lab: MoveLab,
  sessionId: string,
  computer: string,
  edit: () => Promise<void>
): Promise<void> {
  await openBarrier(lab, BARRIER.setupHold);
  const started = await cliMove(lab, [sessionId, "--to", computer, "--yes", "--no-wait"]);
  await awaitBarrier(lab, BARRIER.setupStarted);
  await edit();
  await openBarrier(lab, BARRIER.setupRelease);
  await expect
    .poll(
      async () => {
        const move = await cliMove(lab, ["status", started.move_id]);
        return move.source_worktree?.disposition ?? "";
      },
      { timeout: MOVE_TIMEOUT }
    )
    .toBe("retained");
}

/** Opens the source's moved copy: it lives under Archived only, so the test opens it directly. */
export async function openMovedCopy(page: Page, lab: MoveLab): Promise<Locator> {
  const sessionId = lab.session_id ?? "";
  await page.goto(`/session/${sessionId}?workspace=${lab.workspace_id ?? ""}`, {
    waitUntil: "domcontentloaded",
  });
  const session = sessionWindow(page, sessionId);
  await expect(session).toBeVisible({ timeout: 20_000 });
  return session;
}
