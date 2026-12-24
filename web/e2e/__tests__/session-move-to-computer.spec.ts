// Suite: Continue on another computer (`session-machine-handoff` E2E-001–E2E-007).
// Invariant: an operator moves a session between two linked Pro computers of one account from the
// web; the window follows the session, the source copy stays readable and sealed, and refusals and
// reviews happen before anything stops.
// Lab: `remotetest -scenario session-move` (two real daemons, real Cloud replica, loopback Git
// origin, acpmock agents). The agent's proposal and the new writer come from acpmock turns that
// call real hosted native tools ("propose", "spawn"). File barriers in the lab's `barrier_dir`
// hold a turn or the target's setup at an exact point, so no case races a timer.
import { execFile } from "node:child_process";
import { access, appendFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { promisify } from "node:util";

import type { Locator, Page } from "@playwright/test";

import { appWindow, openCommandPalette, sessionWindow } from "../fixtures/os-navigation";
import { sessionWindowSelectors } from "../fixtures/selectors";
import {
  cliSessionPrompt,
  expect,
  type RemoteComputersLab as MoveLab,
  test,
} from "../fixtures/remote-computers";

const execFileAsync = promisify(execFile);

const MOVE_TIMEOUT = 90_000;
/** A prompt joins its turn; a gated turn ends only after the test opens its barrier. */
const TURN_TIMEOUT = MOVE_TIMEOUT * 2;

/** The lab's fixture barriers (`internal/testutil/remotetest/cmd/remotetest/session_move.go`). */
const BARRIER = {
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
} as const;

function barrierPath(lab: MoveLab, name: string): string {
  if (!lab.barrier_dir) throw new Error("The session-move scenario did not seed its barriers.");
  return join(lab.barrier_dir, name);
}

/** Creates a barrier file: the step that waits on it continues. */
async function openBarrier(lab: MoveLab, name: string): Promise<void> {
  await writeFile(barrierPath(lab, name), "");
}

/** Waits until the lab created a barrier file: the gated step reached that point. */
async function awaitBarrier(lab: MoveLab, name: string): Promise<void> {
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

function moveTarget(lab: MoveLab): { id: string; name: string } {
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
async function windowOnComputer(page: Page, computerId: string): Promise<Locator> {
  const session = page.locator(
    `[data-slot="os-window-surface"][data-app="session"][data-instance-key^="${computerId}:"]`
  );
  await expect(session).toBeVisible({ timeout: MOVE_TIMEOUT });
  return session;
}

/** Session details names the computer: the head shows a healthy computer only when it has room. */
async function expectSessionComputer(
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
async function openSeededSession(page: Page, lab: MoveLab): Promise<Locator> {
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
async function openMoveDialog(page: Page, session: Locator, sessionId: string): Promise<Locator> {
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
async function chooseTarget(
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
async function withHeldTurn(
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

async function cliMove(lab: MoveLab, args: readonly string[]): Promise<MoveRecord> {
  const binary = process.env.COMPOZY_TEST_DAEMON_BIN;
  if (!binary) throw new Error("COMPOZY_TEST_DAEMON_BIN is required for CLI session moves.");
  const { stdout } = await execFileAsync(binary, ["session", "move-to-computer", ...args], {
    cwd: lab.controller.operator_home,
    env: cliEnv(lab),
    timeout: MOVE_TIMEOUT,
  });
  return JSON.parse(stdout) as MoveRecord;
}

/**
 * Moves a session through the CLI to set up a case. `--yes --json` waits until the move settles
 * and the source decides on its worktree, then prints the move record.
 */
async function cliMoveSession(
  lab: MoveLab,
  sessionId: string,
  computer: string
): Promise<MoveRecord> {
  return cliMove(lab, [sessionId, "--to", computer, "--yes", "--json"]);
}

/**
 * Moves a session and edits its worktree after the capture, while the target's setup holds at its
 * barrier (`setup_running`). The source then keeps the worktree as `changed_after_move` instead of
 * removing it. An edit after `cliMoveSession` returns is too late: the source removes a matching
 * worktree at once.
 */
async function cliMoveSessionWithLateEdit(
  lab: MoveLab,
  sessionId: string,
  computer: string,
  edit: () => Promise<void>
): Promise<void> {
  await openBarrier(lab, BARRIER.setupHold);
  const started = await cliMove(lab, [sessionId, "--to", computer, "--yes", "--no-wait", "--json"]);
  await awaitBarrier(lab, BARRIER.setupStarted);
  await edit();
  await openBarrier(lab, BARRIER.setupRelease);
  await expect
    .poll(
      async () => {
        const move = await cliMove(lab, ["status", started.move_id, "--json"]);
        return move.source_worktree?.disposition ?? "";
      },
      { timeout: MOVE_TIMEOUT }
    )
    .toBe("retained");
}

/** Opens the source's moved copy: it lives under Archived only, so the test opens it directly. */
async function openMovedCopy(page: Page, lab: MoveLab): Promise<Locator> {
  const sessionId = lab.session_id ?? "";
  await page.goto(`/session/${sessionId}?workspace=${lab.workspace_id ?? ""}`, {
    waitUntil: "domcontentloaded",
  });
  const session = sessionWindow(page, sessionId);
  await expect(session).toBeVisible({ timeout: 20_000 });
  return session;
}

test.describe("Continue on another computer", () => {
  test.use({ scenario: "session-move" });

  test("E2E-001 move a dirty session from the menu and follow it to the other computer", async ({
    page,
    lab,
  }) => {
    const target = moveTarget(lab);
    const session = await openSeededSession(page, lab);
    const dialog = await openMoveDialog(page, session, lab.session_id ?? "");
    await chooseTarget(page, dialog, target);
    await expect(dialog.getByText(`Profile on ${target.name}`)).toBeVisible();
    await expect(dialog.getByText("Ignored files such as .env are not copied.")).toBeVisible();

    await dialog.getByRole("button", { name: `Move to ${target.name}` }).click();
    await expect(dialog.getByTestId("session-move-steps")).toBeVisible();

    // The window retargets to the copy on the other computer.
    const moved = await windowOnComputer(page, target.id);
    await expect(dialog).toBeHidden();
    await expectSessionComputer(page, moved, target.id);
    const divider = session.getByTestId("session-move-divider");
    await expect(divider).toHaveAccessibleName(
      `Session moved from ${lab.source_computer} to ${target.name}`,
      { timeout: MOVE_TIMEOUT }
    );
    await expect(session.getByTestId("session-move-arrival-notice")).toBeVisible();
    await expect(session.getByText("Arrived. Continuing here.")).toBeVisible({
      timeout: MOVE_TIMEOUT,
    });
  });

  test("E2E-002 the moved copy is read-only, opens the new copy, and a move back succeeds", async ({
    page,
    lab,
  }) => {
    const target = moveTarget(lab);
    const move = await cliMoveSession(lab, lab.session_id ?? "", target.id);
    expect(move.target?.session_id).toBeTruthy();
    const session = await openMovedCopy(page, lab);

    const banner = session.getByTestId("session-moved-banner");
    await expect(banner).toContainText(`This session moved to ${target.name}.`);
    await expect(session.getByRole("textbox", { name: "Session prompt" })).toHaveCount(0);

    await banner.getByRole("button", { name: `Open on ${target.name}` }).click();
    const moved = sessionWindow(page, `${target.id}:${move.target?.session_id ?? ""}`);
    await expect(moved).toBeVisible({ timeout: MOVE_TIMEOUT });
    await expectSessionComputer(page, moved, target.id);

    // Move back to this computer from the copy on the other computer, through the palette.
    const palette = await openCommandPalette(page);
    await palette
      .getByPlaceholder("Search apps, sessions, messages, and actions…")
      .fill("Continue on another computer");
    await palette.getByText("Continue on another computer…").first().click();
    const back = page.getByTestId("session-move-dialog");
    await expect(back).toBeVisible();
    // The only other computer is preselected; the picker names it.
    await expect(back.getByTestId("session-move-target-picker")).toHaveAttribute(
      "aria-label",
      /^Destination computer: /,
      { timeout: 20_000 }
    );
    await back.getByRole("button", { name: /^Move to / }).click();
    // The window follows the session back to this computer.
    await expect(moved).toHaveCount(0, { timeout: MOVE_TIMEOUT });

    // The first moved copy stays sealed and still reads where the session went.
    const first = await openMovedCopy(page, lab);
    await expect(first.getByTestId("session-moved-banner")).toBeVisible();
  });

  test("E2E-003 the agent proposes a move that waits for the running turn", async ({
    page,
    lab,
  }) => {
    const target = moveTarget(lab);
    const session = await openSeededSession(page, lab);
    // The agent calls `compozy__session_computer_move_propose` from its own turn: the tool
    // refuses an operator call. The proposal names no computer, so the only target is preselected.
    // The proposing turn holds at its barrier while the test confirms the card. A human prompt
    // here would dismiss the card (BR-7).
    await withHeldTurn(lab, "propose", BARRIER.proposeRelease, async release => {
      const card = session.getByTestId("session-move-request");
      await expect(card).toBeVisible({ timeout: 20_000 });
      await expect(card.getByTestId(`session-move-target-${target.id}`)).toHaveAttribute(
        "aria-checked",
        "true"
      );

      // The first click opens the review, the second confirms it.
      const confirm = card.getByTestId("session-move-request-confirm");
      await confirm.click();
      await expect(card).toHaveAttribute("data-status", "confirming");
      await confirm.click();
      await expect(session.getByTestId("session-status-move")).toContainText(
        `Moves to ${target.name} after this turn`,
        { timeout: 20_000 }
      );
      await release();
    });
    await expectSessionComputer(page, await windowOnComputer(page, target.id), target.id);
  });

  test("E2E-004 remove the kept worktree, then fork the moved copy", async ({ page, lab }) => {
    const target = moveTarget(lab);
    // The lab session starts empty. One turn gives the fork an earlier conversation to inherit.
    await cliSessionPrompt(lab, lab.session_id ?? "", "echo", { timeout: TURN_TIMEOUT });
    // A change after the capture makes the source keep its worktree (changed_after_move).
    await cliMoveSessionWithLateEdit(lab, lab.session_id ?? "", target.id, () =>
      appendFile(`${lab.source_worktree}/README.md`, "Edited after the move.\n")
    );
    const session = await openMovedCopy(page, lab);

    const kept = session.getByTestId("session-moved-banner-worktree");
    await expect(kept).toBeVisible({ timeout: MOVE_TIMEOUT });
    // S5: the release preview and the digest-guarded removal.
    await kept.getByRole("button", { name: "Remove worktree" }).click();
    const release = page.getByTestId("session-release-dialog");
    await expect(release.getByTestId("session-release-files")).toContainText("README.md");
    await release.getByTestId("session-release-confirm").click();
    await expect(kept).toBeHidden({ timeout: 20_000 });

    // S9: the fork of a moved copy names its code source.
    await session.getByTestId("session-moved-banner").getByRole("button", { name: "Fork" }).click();
    await expect(page.getByTestId("session-fork-diverge")).toContainText(
      `The session on ${target.name} keeps going.`
    );
    await expect(page.getByTestId("session-fork-code-source")).toHaveText(
      "Code: changes as of the move"
    );
    await page
      .getByRole("dialog", { name: "Fork session" })
      .getByRole("button", { name: "Fork session" })
      .click();
    // The fork opens in this window, so the window now shows the child under its own key.
    const child = appWindow(page, "session");
    await expect(child.getByTestId("session-inherited-conversation")).toBeVisible({
      timeout: MOVE_TIMEOUT,
    });
  });

  test("E2E-005 a queued message refuses the move before anything stops", async ({ page, lab }) => {
    const target = moveTarget(lab);
    const session = await openSeededSession(page, lab);
    // "hold" keeps its turn running until the test releases it, so "echo" queues behind it and
    // stays queued across the refusal.
    await withHeldTurn(lab, "hold", BARRIER.holdRelease, async release => {
      await awaitBarrier(lab, BARRIER.holdStarted);
      const queued = cliSessionPrompt(lab, lab.session_id ?? "", "echo", {
        queue: true,
        timeout: TURN_TIMEOUT,
      }).then(
        () => null,
        (error: unknown) => error
      );
      const dialog = await openMoveDialog(page, session, lab.session_id ?? "");
      await expect(dialog.getByTestId("session-move-refusal")).toContainText(
        "Clear or send its queued messages first.",
        { timeout: 20_000 }
      );
      await expect(dialog.getByRole("button", { name: `Move to ${target.name}` })).toHaveCount(0);
      const retry = dialog.getByRole("button", { name: "Try again" });
      await expect(retry).toBeEnabled();
      // An early retry still sees the blocked queue. Once "echo" runs the open
      // dialog must recover without another click or a move starting.
      const reread = page.waitForResponse(
        response =>
          new URL(response.url()).pathname === "/api/session-moves/preflight" && response.ok()
      );
      await retry.click();
      await reread;
      await expect(retry).toBeEnabled();
      await release();
      const error = await queued;
      if (error) throw error;
      await expect(session.getByText("echo from the source", { exact: true })).toBeVisible({
        timeout: MOVE_TIMEOUT,
      });
      await chooseTarget(page, dialog, target);
      await expect(dialog.getByRole("button", { name: `Move to ${target.name}` })).toBeEnabled();
      await page.keyboard.press("Escape");
      await expect(session.getByRole("textbox", { name: "Session prompt" })).toBeVisible();
    });
  });

  test("E2E-006 new writers during the turn ask for a review before the freeze", async ({
    page,
    lab,
  }) => {
    const target = moveTarget(lab);
    const session = await openSeededSession(page, lab);
    // "spawn" holds the turn at its barrier. The move is admitted during the hold, then the turn
    // opens a session-owned terminal, so the turn end finds a writer the operator did not confirm.
    await withHeldTurn(lab, "spawn", BARRIER.spawnRelease, async release => {
      const dialog = await openMoveDialog(page, session, lab.session_id ?? "");
      await chooseTarget(page, dialog, target);
      await dialog.getByRole("button", { name: `Move to ${target.name}` }).click();
      await expect(session.getByTestId("session-status-move")).toContainText(
        `Moves to ${target.name} after this turn`,
        { timeout: 20_000 }
      );
      await release();
    });

    // S7: `pending{writers_changed}` and the public confirm route.
    await expect(session.getByTestId("session-status-move")).toContainText(
      `Move to ${target.name} needs your review`,
      { timeout: MOVE_TIMEOUT }
    );
    const review = page.getByTestId("session-move-writers-review");
    await expect(review).toContainText("New");
    await page.getByRole("button", { name: "Stop and move" }).click();
    await expectSessionComputer(page, await windowOnComputer(page, target.id), target.id);
  });

  test("E2E-007 close an open side chat and review the destination without moving", async ({
    page,
    lab,
  }) => {
    const target = moveTarget(lab);
    const binary = process.env.COMPOZY_TEST_DAEMON_BIN;
    if (!binary) throw new Error("COMPOZY_TEST_DAEMON_BIN is required for side chats.");
    const id = lab.session_id ?? "";
    // Side chats require an existing conversation to inherit.
    await cliSessionPrompt(lab, id, "echo", { timeout: TURN_TIMEOUT });
    await execFileAsync(binary, ["session", "side", "open", id, "echo", "--json"], {
      cwd: lab.controller.operator_home,
      env: cliEnv(lab),
      timeout: MOVE_TIMEOUT,
    });
    const session = await openSeededSession(page, lab);
    const dialog = await openMoveDialog(page, session, id);
    await dialog
      .getByRole("button", { name: "Close side chat", exact: true })
      .click({ timeout: 20_000 });
    await expect(dialog.getByTestId("session-move-refusal")).toBeVisible();
    await dialog.getByRole("button", { name: "Stop and close" }).click();
    await chooseTarget(page, dialog, target);
    await expect(dialog.getByRole("button", { name: `Move to ${target.name}` })).toBeEnabled();
    await page.keyboard.press("Escape");
    await expect(session.getByRole("textbox", { name: "Session prompt" })).toBeVisible();
  });
});
