// Suite: Continue on another computer (`session-machine-handoff` E2E-001–E2E-007).
// Invariant: an operator moves a session between two linked Pro computers of one account from the
// web; the window follows the session, the source copy stays readable and sealed, and refusals and
// reviews happen before anything stops.
// An always-on agent moves the same way: a move that fails before its confirmation gives the agent
// back, and a confirmed move leaves a readable copy that names the other computer (E2E-005 of the
// always-on parity).
// Lab: `remotetest -scenario session-move` (two real daemons, real Cloud replica, loopback Git
// origin, acpmock agents). The agent's proposal and the new writer come from acpmock turns that
// call real hosted native tools ("propose", "spawn"). File barriers in the lab's `barrier_dir`
// hold a turn or the target's setup at an exact point, so no case races a timer.
import { appendFile } from "node:fs/promises";

import { appWindow, openCommandPalette, sessionWindow } from "../fixtures/os-navigation";
import { cliSessionPrompt, expect, test } from "../fixtures/remote-computers";
import {
  awaitBarrier,
  BARRIER,
  chooseTarget,
  cliJSON,
  cliMoveSession,
  cliMoveSessionWithLateEdit,
  closeBarrier,
  expectSessionComputer,
  LAB_ALWAYS_ON_AGENT,
  MOVE_TIMEOUT,
  moveTarget,
  openBarrier,
  openMovedCopy,
  openMoveDialog,
  openSeededSession,
  TURN_TIMEOUT,
  windowOnComputer,
  withHeldTurn,
} from "../fixtures/session-move";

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
    const id = lab.session_id ?? "";
    // Side chats require an existing conversation to inherit.
    await cliSessionPrompt(lab, id, "echo", { timeout: TURN_TIMEOUT });
    await cliJSON(lab, ["session", "side", "open", id, "echo"]);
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

test.describe("Move an always-on agent to another computer", () => {
  test.use({ scenario: "session-move" });

  test("always-on parity E2E-005: a failed move gives the agent back, and the next one moves it", async ({
    page,
    lab,
  }) => {
    const target = moveTarget(lab);
    const { instance } = await cliJSON<{ instance: { main_session_id: string } }>(lab, [
      "agent",
      "instance",
      "create",
      LAB_ALWAYS_ON_AGENT,
      "--workspace",
      lab.workspace_id ?? "",
    ]);
    const main = instance.main_session_id;
    await page.goto(`/session/${main}?workspace=${lab.workspace_id ?? ""}`, {
      waitUntil: "domcontentloaded",
    });
    const session = sessionWindow(page, main);
    const prompt = session.getByRole("textbox", { name: "Session prompt" });
    await expect(prompt).toBeVisible({ timeout: 20_000 });

    const dialog = page.getByTestId("agent-move-dialog");
    const startMove = async () => {
      await session.getByTestId("session-actions-trigger").click();
      await page.getByRole("menuitem", { name: "Move to another computer" }).click();
      // The only other computer is preselected, and its plan has no work that must end first.
      await expect(dialog.getByTestId("agent-move-clear")).toBeVisible({ timeout: 20_000 });
      await dialog.getByRole("button", { name: `Move to ${target.name}` }).click();
    };

    // The account refuses the reservation, so the agent never left this computer.
    await openBarrier(lab, BARRIER.agentMoveRefuse);
    await startMove();
    await expect(dialog).toHaveAttribute("data-stage", "failed", { timeout: MOVE_TIMEOUT });
    await expect(dialog).toContainText("is active here again");
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
    await expect(prompt).toBeVisible();

    await closeBarrier(lab, BARRIER.agentMoveRefuse);
    await startMove();
    await expect(dialog).toHaveAttribute("data-stage", "done", { timeout: MOVE_TIMEOUT });

    // The daemon owns the result: a reload shows the same place, and this copy takes no prompt.
    await page.reload({ waitUntil: "domcontentloaded" });
    const row = session.getByTestId("agent-move-row");
    await expect(row).toHaveAttribute("data-place", "moved", { timeout: 20_000 });
    await expect(row).toContainText(`moved to ${target.name}`);
    await expect(prompt).toHaveCount(0);

    await row.getByRole("button", { name: "Open there" }).click();
    const moved = await windowOnComputer(page, target.id);
    await expect(moved.getByRole("textbox", { name: "Session prompt" })).toBeVisible({
      timeout: MOVE_TIMEOUT,
    });
  });
});
