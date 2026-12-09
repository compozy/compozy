// Suite: Continue on another computer (`session-machine-handoff` E2E-001–E2E-006).
// Invariant: an operator moves a session between two linked Pro computers of one account from the
// web; the window follows the session, the source copy stays readable and sealed, and refusals and
// reviews happen before anything stops.
// Lab: `remotetest -scenario session-move` (two real daemons, real Cloud replica, loopback Git
// origin, acpmock agents). Seams for routes that later slices add are the `pending*` helpers.
import { execFile } from "node:child_process";
import { appendFile } from "node:fs/promises";
import { promisify } from "node:util";

import type { APIRequestContext, Locator, Page } from "@playwright/test";

import { appWindow, openCommandPalette, sessionWindow } from "../fixtures/os-navigation";
import {
  cliSessionPrompt,
  expect,
  type RemoteComputersLab as MoveLab,
  test,
} from "../fixtures/remote-computers";

const execFileAsync = promisify(execFile);

const MOVE_TIMEOUT = 90_000;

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

async function chooseTarget(dialog: Locator, target: { id: string }): Promise<void> {
  const row = dialog.getByTestId(`session-move-target-${target.id}`);
  await expect(row).toBeVisible({ timeout: 20_000 });
  await row.click();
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
  target?: { session_id?: string };
}

/** Moves a session through the CLI (`_dx.md` `session move-to-computer --yes`) to set up a case. */
async function cliMoveSession(
  lab: MoveLab,
  sessionId: string,
  computer: string
): Promise<MoveRecord> {
  const binary = process.env.COMPOZY_TEST_DAEMON_BIN;
  if (!binary) throw new Error("COMPOZY_TEST_DAEMON_BIN is required for CLI session moves.");
  const { stdout } = await execFileAsync(
    binary,
    ["session", "move-to-computer", sessionId, "--to", computer, "--yes", "--json"],
    { cwd: lab.controller.operator_home, env: cliEnv(lab), timeout: MOVE_TIMEOUT }
  );
  return JSON.parse(stdout) as MoveRecord;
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

/**
 * Seam for S7: the agent's proposal tool (`compozy__session_computer_move_propose`, `_dx.md`),
 * invoked on the session's behalf through the daemon's tool route.
 */
async function pendingProposeMove(
  request: APIRequestContext,
  lab: MoveLab,
  computer: string
): Promise<void> {
  const response = await request.post(
    `${lab.controller.web_url}/api/tools/compozy__session_computer_move_propose/invoke`,
    {
      data: {
        workspace_id: lab.workspace_id,
        session_id: lab.session_id,
        input: {
          computer,
          continuation_prompt: "echo",
          reason: "The e2e suite runs faster there.",
        },
      },
    }
  );
  expect(response.ok()).toBe(true);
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
    await chooseTarget(dialog, target);
    await expect(dialog.getByText(`Profile on ${target.name}`)).toBeVisible();
    await expect(dialog.getByText("Ignored files such as .env are not copied.")).toBeVisible();

    await dialog.getByRole("button", { name: `Move to ${target.name}` }).click();
    await expect(dialog.getByTestId("session-move-steps")).toBeVisible();

    // The window retargets to the copy on the other computer.
    await expect(session.getByTestId(`session-computer-chip-${target.id}`)).toBeVisible({
      timeout: MOVE_TIMEOUT,
    });
    await expect(dialog).toBeHidden();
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
    await expect(moved.getByTestId(`session-computer-chip-${target.id}`)).toBeVisible({
      timeout: MOVE_TIMEOUT,
    });

    // Move back to this computer from the copy on the other computer, through the palette.
    const palette = await openCommandPalette(page);
    await palette
      .getByPlaceholder("Search apps, sessions, and actions…")
      .fill("Continue on another computer");
    await palette.getByText("Continue on another computer…").first().click();
    const back = page.getByTestId("session-move-dialog");
    await expect(back).toBeVisible();
    await back.locator('[data-testid^="session-move-target-"]').first().click();
    await back.getByRole("button", { name: /^Move to / }).click();
    await expect(moved.getByTestId(`session-computer-chip-${target.id}`)).toHaveCount(0, {
      timeout: MOVE_TIMEOUT,
    });

    // The first moved copy stays sealed and still reads where the session went.
    const first = await openMovedCopy(page, lab);
    await expect(first.getByTestId("session-moved-banner")).toBeVisible();
  });

  test("E2E-003 the agent proposes a move that waits for the running turn", async ({
    page,
    lab,
    request,
  }) => {
    const target = moveTarget(lab);
    const session = await openSeededSession(page, lab);
    await pendingProposeMove(request, lab, target.name);
    const card = session.getByTestId("session-move-request");
    await expect(card).toBeVisible({ timeout: 20_000 });
    await expect(card.getByTestId(`session-move-target-${target.id}`)).toHaveAttribute(
      "aria-checked",
      "true"
    );

    await cliSessionPrompt(lab, lab.session_id ?? "", "hold");
    await card.getByRole("button", { name: `Move to ${target.name}` }).click();
    await card.getByRole("button", { name: `Move to ${target.name}` }).click();
    await expect(session.getByTestId("session-status-move")).toContainText(
      `Moves to ${target.name} after this turn`,
      { timeout: 20_000 }
    );
    await expect(session.getByTestId(`session-computer-chip-${target.id}`)).toBeVisible({
      timeout: MOVE_TIMEOUT,
    });
  });

  test("E2E-004 remove the kept worktree, then fork the moved copy", async ({ page, lab }) => {
    const target = moveTarget(lab);
    await cliMoveSession(lab, lab.session_id ?? "", target.id);
    // A change after the move makes the source keep its worktree (changed_after_move).
    await appendFile(`${lab.source_worktree}/README.md`, "Edited after the move.\n");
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
    await page.getByRole("button", { name: "Fork", exact: true }).last().click();
    await expect(session.getByTestId("session-inherited-conversation")).toBeVisible({
      timeout: MOVE_TIMEOUT,
    });
  });

  test("E2E-005 a queued message refuses the move before anything stops", async ({ page, lab }) => {
    const target = moveTarget(lab);
    const session = await openSeededSession(page, lab);
    await cliSessionPrompt(lab, lab.session_id ?? "", "hold");
    await cliSessionPrompt(lab, lab.session_id ?? "", "echo");
    const dialog = await openMoveDialog(page, session, lab.session_id ?? "");
    await expect(dialog.getByTestId("session-move-refusal")).toContainText(
      "Clear or send its queued messages first.",
      { timeout: 20_000 }
    );
    await expect(dialog.getByRole("button", { name: `Move to ${target.name}` })).toHaveCount(0);
    // Nothing started: the source keeps its composer.
    await page.keyboard.press("Escape");
    await expect(session.getByRole("textbox", { name: "Session prompt" })).toBeVisible();
  });

  test("E2E-006 new writers during the turn ask for a review before the freeze", async ({
    page,
    lab,
  }) => {
    const target = moveTarget(lab);
    const session = await openSeededSession(page, lab);
    await cliSessionPrompt(lab, lab.session_id ?? "", "spawn");
    const dialog = await openMoveDialog(page, session, lab.session_id ?? "");
    await chooseTarget(dialog, target);
    await dialog.getByRole("button", { name: `Move to ${target.name}` }).click();

    // S7: `pending{writers_changed}` and the public confirm route.
    await expect(session.getByTestId("session-status-move")).toContainText(
      `Move to ${target.name} needs your review`,
      { timeout: MOVE_TIMEOUT }
    );
    const review = page.getByTestId("session-move-writers-review");
    await expect(review).toContainText("New");
    await page.getByRole("button", { name: "Stop and move" }).click();
    await expect(session.getByTestId(`session-computer-chip-${target.id}`)).toBeVisible({
      timeout: MOVE_TIMEOUT,
    });
  });
});
