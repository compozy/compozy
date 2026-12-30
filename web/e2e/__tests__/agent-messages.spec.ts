import path from "node:path";
import { fileURLToPath } from "node:url";

import { sessionWindow } from "../fixtures/os-navigation";
import { sessionClarifySelectors, sessionWindowSelectors } from "../fixtures/selectors";
import {
  createNamedSession,
  createTempFixtureHandle,
  drawerBubbleByBody,
  messagesDrawer,
  messagesDrawerDialog,
  openNamedSession,
  prepareSessionMessageScene,
  promptSession,
  sendFromComposer,
  waitForSessionEventText,
} from "../fixtures/session-messages";
import { expect, test } from "../fixtures/test";

// Agent messages beside the conversation (`.compozy/tasks/agent-messages/_tests.md` E2E-001…E2E-006,
// titled AM-E2E-001…AM-E2E-006). Every journey runs real `compozy__session_prompt` and
// `compozy__clarify` calls through `acpmock`. Sessions load the fixture on their first prompt, so
// two-way tests create all sessions first, write every runtime session ID into the temp fixture,
// and only then send the first prompt.
const sourceFixturePath = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../../internal/testutil/acpmock/testdata/browser_agent_messages_fixture.json"
);
const TARGET_PLACEHOLDER = "__TARGET_SESSION_ID__";
const SENDER_PLACEHOLDER = "__SENDER_SESSION_ID__";
const HELPER_PLACEHOLDER = "__HELPER_SESSION_ID__";
const fixture = createTempFixtureHandle(sourceFixturePath, "compozy-agent-messages-fixture-");

const senderAgent = "agent-message-sender";
const receiverAgent = "agent-message-receiver";

const senderAlphaTitle = "Refactor billing";
const senderBetaTitle = "Webhook worker";
const receiverTitle = "Billing reviewer";
const helperTitle = "Cache auditor";

test.use({
  runtimeOptions: {
    seed: {
      mockAgents: [
        { fixturePath: fixture.path, fixtureAgent: senderAgent },
        { fixturePath: fixture.path, fixtureAgent: receiverAgent },
      ],
    },
  },
});

test("AM-E2E-001: two sessions land in one mark with no cards, open in order in the drawer, and link back to the sender", async ({
  appPage,
  runtime,
}) => {
  const scene = await prepareSessionMessageScene(appPage, runtime);
  const receiverId = await createNamedSession(scene, receiverAgent, receiverTitle);
  fixture.writeReplacements({ [TARGET_PLACEHOLDER]: receiverId });
  const senderAlphaId = await createNamedSession(scene, senderAgent, senderAlphaTitle);
  const senderBetaId = await createNamedSession(scene, senderAgent, senderBetaTitle);

  const receiver = await openNamedSession(scene, receiverAgent, receiverId);
  await sendFromComposer(scene, receiver, "hello reviewer");
  await expect(receiver.window.getByText("Ready to review.")).toBeVisible();

  await promptSession(scene, senderAlphaId, "send alpha note");
  const mark = receiver.window.getByTestId("agent-message-mark");
  const count = mark.getByTestId("agent-message-count");
  await expect(count).toContainText("1 message");

  await promptSession(scene, senderBetaId, "send beta note");
  await expect(receiver.window.getByText("Checked both billing and webhooks.")).toBeVisible();
  await expect(mark).toHaveCount(1);
  await expect(receiver.window.getByTestId("session-message-card")).toHaveCount(0);
  await expect(mark.getByTestId("agent-message-face")).toHaveCount(2);
  await expect(count).toContainText("2 messages");

  await count.click();
  await expect(count).toHaveAttribute("aria-expanded", "true");
  const drawer = messagesDrawer(receiver.window);
  await expect(drawer).toBeVisible();

  const bubbles = drawer.getByTestId("agent-message-bubble");
  await expect(bubbles).toHaveCount(2);
  await expect(bubbles.nth(0)).toHaveAttribute("data-direction", "in");
  await expect(bubbles.nth(0)).toContainText(senderAlphaTitle);
  await expect(bubbles.nth(0)).toContainText("First billing check: confirm the retry cap.");
  await expect(bubbles.nth(1)).toHaveAttribute("data-direction", "in");
  await expect(bubbles.nth(1)).toContainText(senderBetaTitle);
  await expect(bubbles.nth(1)).toContainText("Second webhook check: confirm the timeout window.");

  await bubbles.nth(0).getByRole("button", { name: senderAlphaTitle }).click();
  await expect(sessionWindow(appPage, senderAlphaId)).toBeVisible();
});

test("AM-E2E-002: a watched message that asks a clarify question keeps the question and final text in the transcript and shows the text in the drawer", async ({
  appPage,
  runtime,
}) => {
  const scene = await prepareSessionMessageScene(appPage, runtime);
  const receiverId = await createNamedSession(scene, receiverAgent, receiverTitle);
  const senderId = await createNamedSession(scene, senderAgent, senderAlphaTitle);
  fixture.writeReplacements({
    [TARGET_PLACEHOLDER]: receiverId,
    [SENDER_PLACEHOLDER]: senderId,
  });

  const receiver = await openNamedSession(scene, receiverAgent, receiverId);
  await sendFromComposer(scene, receiver, "hello reviewer");
  await expect(receiver.window.getByText("Ready to review.")).toBeVisible();

  await promptSession(scene, senderId, "ask with clarify");

  const clarify = sessionClarifySelectors(receiver.window);
  await expect(clarify.card).toBeVisible();
  await expect(clarify.question).toContainText("Which billing tier migrates first?");
  await expect(receiver.window.getByTestId("session-message-card")).toHaveCount(0);
  await expect(receiver.window.getByTestId("agent-message-mark")).toHaveCount(1);

  await clarify.choice(1).click();
  await expect(clarify.choice(1)).toHaveAttribute("aria-pressed", "true");
  await clarify.submit.click();
  await expect(clarify.card).toBeHidden();

  await expect(clarify.receipt).toBeVisible();
  await expect(clarify.receipt).toHaveAttribute("data-status", "resolved");
  await clarify.receiptToggle.click();
  await expect(clarify.receiptDetails).toContainText("Which billing tier migrates first?");
  await expect(clarify.receiptAnswer).toHaveText("Enterprise");
  const finalAnswer = receiver.window
    .getByTestId("assistant-message")
    .filter({ hasText: "Migrating the chosen billing tier first." });
  await expect(finalAnswer).toBeVisible();
  await expect(finalAnswer.getByTestId("session-sent-replies")).toContainText("Sent to");

  await receiver.window.getByTestId("agent-message-count").click();
  const drawer = messagesDrawer(receiver.window);
  await expect(drawer).toBeVisible();
  const incoming = drawerBubbleByBody(drawer, "in", "Which billing tier should we migrate first?");
  const outgoing = drawerBubbleByBody(drawer, "out", "Migrating the chosen billing tier first.");
  await expect(incoming).toHaveCount(1);
  await expect(incoming).toBeVisible();
  await expect(outgoing).toHaveCount(1);
  await expect(outgoing).toBeVisible();
});

test("AM-E2E-003: scrolling up keeps the transcript and old drawer mark still as messages arrive, and Next mark lights the last mark", async ({
  appPage,
  runtime,
}) => {
  const scene = await prepareSessionMessageScene(appPage, runtime);
  const receiverId = await createNamedSession(scene, receiverAgent, receiverTitle);
  fixture.writeReplacements({ [TARGET_PLACEHOLDER]: receiverId });
  const senderId = await createNamedSession(scene, senderAgent, senderAlphaTitle);

  // Seed Mark 1 (old mark), filler operator turns for transcript overflow, and Mark 2 (5 silent
  // messages so the drawer list overflows vertically well past Mark 1).
  await promptSession(scene, receiverId, "hello reviewer");
  await promptSession(scene, senderId, "send old mark");
  await waitForSessionEventText(scene, receiverId, "Recorded the old mark anchor.");
  for (let turn = 1; turn <= 5; turn += 1) {
    await promptSession(scene, receiverId, `filler turn ${turn}`);
  }
  for (let note = 1; note <= 5; note += 1) {
    await promptSession(scene, senderId, `send scroll note ${note}`);
    await waitForSessionEventText(scene, receiverId, `Scroll batch note ${note}.`);
  }

  const receiver = await openNamedSession(scene, receiverAgent, receiverId);
  const ui = sessionWindowSelectors(receiver.window, appPage);

  // The virtualized transcript opens at the end, so assert the last mark while it is mounted and
  // capture its stable `data-anchor` before scrolling up.
  const initialLastMark = receiver.window.getByTestId("agent-message-mark").filter({
    has: appPage.getByTestId("agent-message-count").filter({ hasText: "5 messages" }),
  });
  await expect(initialLastMark).toHaveCount(1);
  await expect(initialLastMark).toBeVisible();
  const lastMarkAnchor = await initialLastMark.getAttribute("data-anchor");
  expect(lastMarkAnchor).toBeTruthy();
  const markByAnchor = (anchor: string) =>
    receiver.window.locator(
      `[data-testid="agent-message-mark"][data-anchor=${JSON.stringify(anchor)}]`
    );
  const lastMark = markByAnchor(lastMarkAnchor!);
  const lastMarkCount = lastMark.getByTestId("agent-message-count");
  await expect(lastMarkCount).toContainText("5 messages");

  // Scroll up with real wheel input until the old mark mounts inside the visible transcript
  // viewport and the transcript is detached from the bottom pin (the last mark may unmount).
  const otherMark = receiver.window.locator(
    `[data-testid="agent-message-mark"]:not([data-anchor=${JSON.stringify(lastMarkAnchor!)}])`
  );
  await ui.chatView.hover();
  await expect
    .poll(
      async () => {
        if ((await otherMark.count()) > 0) {
          const inView = await otherMark.first().evaluate(element => {
            const viewport = element.closest<HTMLElement>('[data-testid="chat-view"]');
            if (!viewport) return false;
            const viewportRect = viewport.getBoundingClientRect();
            const rect = element.getBoundingClientRect();
            const gap = viewport.scrollHeight - viewport.clientHeight - viewport.scrollTop;
            return rect.top >= viewportRect.top && rect.bottom <= viewportRect.bottom && gap > 50;
          });
          if (inView) return true;
        }
        await appPage.mouse.wheel(0, -400);
        return false;
      },
      { intervals: [150], timeout: 15_000 }
    )
    .toBe(true);
  const oldMarkAnchor = await otherMark.first().getAttribute("data-anchor");
  expect(oldMarkAnchor).toBeTruthy();
  const oldMark = markByAnchor(oldMarkAnchor!);
  const oldMarkCount = oldMark.getByTestId("agent-message-count");
  await expect(oldMarkCount).toBeVisible();

  let readingTop = -1;
  await expect
    .poll(async () => {
      const { top, gap } = await ui.chatView.evaluate(view => ({
        top: view.scrollTop,
        gap: view.scrollHeight - view.clientHeight - view.scrollTop,
      }));
      const settled = top === readingTop && gap > 50;
      readingTop = top;
      return settled;
    })
    .toBe(true);

  // A new message grows the last mark without moving the reader's transcript position.
  await promptSession(scene, senderId, "send live scroll note 1");
  await waitForSessionEventText(
    scene,
    receiverId,
    "Live arrival one: transcript stays still while scrolled up."
  );
  await appPage.evaluate(
    () =>
      new Promise<void>(resolve =>
        requestAnimationFrame(() => requestAnimationFrame(() => resolve()))
      )
  );
  const afterArrivalTop = await ui.chatView.evaluate(view => view.scrollTop);
  expect(Math.abs(afterArrivalTop - readingTop)).toBeLessThanOrEqual(1);

  // Open the drawer at the old mark and confirm it starts well above the bottom.
  await oldMarkCount.click();
  const drawerDialog = messagesDrawerDialog(receiver.window);
  const drawer = messagesDrawer(receiver.window);
  await expect(drawer).toBeVisible();
  await expect(oldMarkCount).toHaveAttribute("aria-expanded", "true");

  const list = drawer.getByTestId("agent-message-list");
  await expect(list).toBeVisible();
  const listMetrics = () =>
    list.evaluate(element => {
      const scroller =
        element.scrollHeight > element.clientHeight
          ? element
          : (element.closest<HTMLElement>('[data-testid="session-messages-drawer"]') ?? element);
      return {
        top: scroller.scrollTop,
        height: scroller.scrollHeight,
        gap: scroller.scrollHeight - scroller.clientHeight - scroller.scrollTop,
      };
    });
  await expect.poll(async () => (await listMetrics()).gap).toBeGreaterThan(80);
  const drawerBefore = await listMetrics();

  // Another new message arrives at the end; reading an old mark does not move the drawer.
  await promptSession(scene, senderId, "send live scroll note 2");
  await waitForSessionEventText(
    scene,
    receiverId,
    "Live arrival two: drawer stays still at the old mark."
  );
  await expect.poll(async () => (await listMetrics()).height).toBeGreaterThan(drawerBefore.height);
  const drawerAfter = await listMetrics();
  expect(Math.abs(drawerAfter.top - drawerBefore.top)).toBeLessThanOrEqual(2);
  await expect(oldMarkCount).toHaveAttribute("aria-expanded", "true");

  // Pressing Next mark moves the drawer to the last mark, reveals and lights it in the transcript,
  // and disables Next mark.
  const nextButton = drawerDialog.getByRole("button", { name: "Next mark" });
  await expect(nextButton).toBeEnabled();
  await nextButton.click();
  await expect(lastMarkCount).toBeVisible();
  await expect(lastMarkCount).toContainText("7 messages");
  await expect(lastMarkCount).toHaveAttribute("aria-expanded", "true");
  await expect(
    oldMark.locator('[data-testid="agent-message-count"][aria-expanded="true"]')
  ).toHaveCount(0);
  await expect(nextButton).toBeDisabled();
});

test("AM-E2E-004: at 390 px width, the keyboard opens and closes the drawer from a mark and returns focus", async ({
  appPage,
  runtime,
}) => {
  const scene = await prepareSessionMessageScene(appPage, runtime);
  const receiverId = await createNamedSession(scene, receiverAgent, receiverTitle);
  fixture.writeReplacements({ [TARGET_PLACEHOLDER]: receiverId });
  const senderId = await createNamedSession(scene, senderAgent, senderAlphaTitle);

  await promptSession(scene, receiverId, "hello reviewer");
  await promptSession(scene, senderId, "send beta note");
  await waitForSessionEventText(scene, receiverId, "Checked both billing and webhooks.");

  await appPage.setViewportSize({ width: 390, height: 844 });
  const receiver = await openNamedSession(scene, receiverAgent, receiverId);
  await expect(receiver.window.getByTestId("session-message-card")).toHaveCount(0);

  const count = receiver.window.getByTestId("agent-message-count");
  await expect(count).toBeVisible();
  await count.focus();
  await expect(count).toBeFocused();
  await appPage.keyboard.press("Enter");

  // Below 960 px ResizableDrawer opens in overlay mode (portaled outside the window).
  const drawer = messagesDrawer(appPage);
  const overlay = messagesDrawerDialog(appPage);
  await expect(drawer).toBeVisible();
  await expect(overlay).toHaveAttribute("data-mode", "overlay");
  await expect(drawer.getByTestId("agent-message-bubble")).toContainText(
    "Second webhook check: confirm the timeout window."
  );

  await appPage.keyboard.press("Escape");
  await expect(drawer).toHaveCount(0);
  await expect(count).toBeFocused();
  await expect(count).toHaveAttribute("aria-expanded", "false");
});

test("AM-E2E-005: the receiver answers with the header message ID so the question waits, then the answer quotes it across reload", async ({
  appPage,
  runtime,
}) => {
  const scene = await prepareSessionMessageScene(appPage, runtime);
  const receiverId = await createNamedSession(scene, receiverAgent, receiverTitle);
  const helperId = await createNamedSession(scene, receiverAgent, helperTitle);
  const senderId = await createNamedSession(scene, senderAgent, senderAlphaTitle);
  // Write every runtime session ID before any session starts and loads its acpmock fixture.
  fixture.writeReplacements({
    [TARGET_PLACEHOLDER]: receiverId,
    [SENDER_PLACEHOLDER]: senderId,
    [HELPER_PLACEHOLDER]: helperId,
  });

  const sender = await openNamedSession(scene, senderAgent, senderId);
  await sendFromComposer(scene, sender, "ask with tracked id");

  const firstMarkCount = sender.window.getByTestId("agent-message-count").first();
  await expect(firstMarkCount).toBeVisible();
  await firstMarkCount.click();

  const drawer = messagesDrawer(sender.window);
  await expect(drawer).toBeVisible();
  const questionText = "Does the retry budget reset per job?";
  const answerText = "Yes, the retry budget resets per job.";
  const questionBubble = drawerBubbleByBody(drawer, "out", questionText);
  await expect(questionBubble).toHaveCount(1);
  await expect(questionBubble).toBeVisible();
  await expect(questionBubble).toContainText(`${receiverTitle} has not answered yet`);

  // The receiver matched `Message ID "am-retry-question".` in its provider header and answered with
  // `in_reply_to: "am-retry-question"`, then finished its turn to settle the reply watch.
  const answerBubble = drawerBubbleByBody(drawer, "in", answerText);
  await expect(answerBubble).toHaveCount(1, { timeout: 30_000 });
  await expect(answerBubble).toBeVisible();
  const quote = answerBubble.getByTestId("agent-message-question");
  await expect(quote).toBeVisible();
  await expect(quote).toContainText(questionText);
  await expect(questionBubble).toHaveCount(1);
  await expect(questionBubble).not.toContainText(`${receiverTitle} has not answered yet`, {
    timeout: 30_000,
  });

  // Reloading preserves the recorded question link and settled wait state.
  await appPage.reload();
  await sender.window.getByTestId("agent-message-count").first().click();
  await expect(drawer).toBeVisible();
  const reloadedAnswer = drawerBubbleByBody(drawer, "in", answerText);
  const reloadedQuestion = drawerBubbleByBody(drawer, "out", questionText);
  await expect(reloadedAnswer).toHaveCount(1);
  await expect(reloadedAnswer.getByTestId("agent-message-question")).toContainText(questionText);
  await expect(reloadedQuestion).toHaveCount(1);
  await expect(reloadedQuestion).not.toContainText(`${receiverTitle} has not answered yet`);
});

async function seedLongFindScene(
  scene: Awaited<ReturnType<typeof prepareSessionMessageScene>>
): Promise<string> {
  const receiverId = await createNamedSession(scene, receiverAgent, receiverTitle);
  fixture.writeReplacements({ [TARGET_PLACEHOLDER]: receiverId });

  // Match the #101/#114 scene: 12 four-line notes from A C A D E F G H I A A A behind Mark 1,
  // a separating operator turn, a 37-line message with `quasarbudget` on its last line behind
  // Mark 2, an operator filler turn repeating `quasarbudget`, and one trailing note behind Mark 3.
  const senderNames = ["A", "C", "D", "E", "F", "G", "H", "I"] as const;
  const senderByKey = new Map<string, string>();
  for (const label of senderNames) {
    senderByKey.set(label, await createNamedSession(scene, senderAgent, `Peer ${label}`));
  }

  await promptSession(scene, receiverId, "hello reviewer");
  const preambleOrder = ["A", "C", "A", "D", "E", "F", "G", "H", "I", "A", "A", "A"] as const;
  for (let index = 0; index < preambleOrder.length; index += 1) {
    const senderId = senderByKey.get(preambleOrder[index])!;
    await promptSession(scene, senderId, `send find note ${index + 1}`);
    await waitForSessionEventText(scene, receiverId, `Background note ${index + 1}.`);
  }

  await promptSession(scene, receiverId, "filler turn 1");
  await promptSession(scene, senderByKey.get("A")!, "send hidden keyword");
  await waitForSessionEventText(scene, receiverId, "Threshold check queued.");
  await promptSession(scene, receiverId, "filler turn 2 quasarbudget");
  await promptSession(scene, senderByKey.get("C")!, "send find trailing");
  await waitForSessionEventText(scene, receiverId, "Background note 13.");
  return receiverId;
}

async function assertHiddenFindMatchStaysInView(
  scene: Awaited<ReturnType<typeof prepareSessionMessageScene>>,
  receiverId: string,
  viewport: { width: number; height: number }
): Promise<void> {
  const hiddenWord = "quasarbudget";
  const narrow = viewport.width < 960;
  await scene.page.setViewportSize(viewport);
  const receiver = await openNamedSession(scene, receiverAgent, receiverId);
  const ui = sessionWindowSelectors(receiver.window, scene.page);
  await expect(receiver.window.getByText("filler turn 2 quasarbudget")).toBeVisible();
  await expect(receiver.window.getByTestId("agent-message-mark").first()).toBeVisible();
  const drawerScope = narrow ? scene.page : receiver.window;
  await expect(messagesDrawer(drawerScope)).toHaveCount(0);

  await ui.chatView.click();
  await scene.page.keyboard.press("ControlOrMeta+f");
  const findBar = receiver.window.getByTestId("session-find-bar");
  const findInput = findBar.getByTestId("session-find-input");
  await expect(findInput).toBeVisible();
  await findInput.fill(hiddenWord);
  await expect(findBar.getByTestId("session-find-match")).toHaveCount(2);
  await findInput.press("Enter");

  const drawer = messagesDrawer(drawerScope);
  await expect(drawer).toBeVisible();
  if (narrow) {
    await expect(messagesDrawerDialog(scene.page)).toHaveAttribute("data-mode", "overlay");
  }
  const matchedBubble = drawerBubbleByBody(drawer, "in", hiddenWord);
  await expect(matchedBubble).toHaveCount(1);
  await expect(matchedBubble).toBeVisible();
  await expect(
    receiver.window.locator('[data-testid="agent-message-count"][aria-expanded="true"]')
  ).toHaveCount(1);
  await expect
    .poll(() =>
      scene.page.evaluate(() => [
        ...Array.from(CSS.highlights.get("session-find-active") ?? [], range => range.toString()),
        ...Array.from(CSS.highlights.get("session-find-match") ?? [], range => range.toString()),
        ...Array.from(
          document.querySelectorAll('[data-testid="session-messages-drawer"] mark'),
          mark => mark.textContent ?? ""
        ),
      ])
    )
    .toContain(hiddenWord);

  // Measure after layout settles (60 frames) so a post-measure scroll jump below the viewport or
  // sheet bottom cannot pass on an earlier transient frame.
  const settledGeometry = await scene.page.evaluate(async () => {
    for (let frame = 0; frame < 60; frame += 1) {
      await new Promise(resolve => requestAnimationFrame(resolve));
    }
    const range = [
      ...(CSS.highlights.get("session-find-active") ?? []),
      ...(CSS.highlights.get("session-find-match") ?? []),
    ].find(
      entry =>
        entry.startContainer.parentElement?.closest('[data-testid="agent-message-list"]') != null
    ) as Range | undefined;
    const list = document.querySelector('[data-testid="agent-message-list"]');
    if (!range || !list) {
      return { status: `missing:${range ? "list" : "range"}` };
    }
    const match = range.getBoundingClientRect();
    const bounds = list.getBoundingClientRect();
    const visibleTop = Math.max(bounds.top, 0);
    const visibleBottom = Math.min(bounds.bottom, window.innerHeight);
    const inView = match.height > 0 && match.top >= visibleTop && match.bottom <= visibleBottom;
    return {
      status: inView
        ? "in-view"
        : `out-of-view:match=${match.top.toFixed(1)}..${match.bottom.toFixed(1)},bounds=${visibleTop.toFixed(1)}..${visibleBottom.toFixed(1)}`,
    };
  });
  expect(settledGeometry.status).toBe("in-view");
}

test("AM-E2E-006: finding a word in a hidden long message opens the drawer with the match in view", async ({
  appPage,
  runtime,
}) => {
  const scene = await prepareSessionMessageScene(appPage, runtime);
  const receiverId = await seedLongFindScene(scene);
  await assertHiddenFindMatchStaysInView(scene, receiverId, { width: 1396, height: 900 });
});

test("AM-E2E-006 (390 px): finding a word in a hidden long message opens the narrow sheet with the match in view", async ({
  appPage,
  runtime,
}) => {
  const scene = await prepareSessionMessageScene(appPage, runtime);
  const receiverId = await seedLongFindScene(scene);
  await assertHiddenFindMatchStaysInView(scene, receiverId, { width: 390, height: 844 });
});

async function assertSeeTheTalkOpensInitiatingMessage(
  receiverWindow: ReturnType<typeof sessionWindow>
): Promise<void> {
  const clarify = sessionClarifySelectors(receiverWindow);
  await expect(clarify.card).toBeVisible();
  await expect(clarify.question).toContainText("Which billing tier migrates first?");
  await expect(receiverWindow.getByTestId("agent-message-mark")).toHaveCount(1);

  const dockSeeTheTalk = clarify.card.getByTestId("clarification-see-the-talk");
  await expect(dockSeeTheTalk).toBeVisible();
  await dockSeeTheTalk.click();

  const drawer = messagesDrawer(receiverWindow);
  await expect(drawer).toBeVisible();
  await expect(
    drawerBubbleByBody(drawer, "in", "Which billing tier should we migrate first?")
  ).toBeVisible();

  await messagesDrawerDialog(receiverWindow).getByRole("button", { name: "Close drawer" }).click();
  await expect(drawer).toHaveCount(0);

  await clarify.card.getByTestId("clarification-dock-open-panel").click();
  await expect(receiverWindow.getByTestId("session-questions-panel")).toBeVisible();
  const panelSeeTheTalk = receiverWindow.getByTestId("clarification-see-the-talk");
  await expect(panelSeeTheTalk).toBeVisible();
  await panelSeeTheTalk.click();

  await expect(drawer).toBeVisible();
  await expect(
    drawerBubbleByBody(drawer, "in", "Which billing tier should we migrate first?")
  ).toBeVisible();
  await messagesDrawerDialog(receiverWindow).getByRole("button", { name: "Close drawer" }).click();
  await expect(drawer).toHaveCount(0);
}

test("AM-E2E-007: See the talk opens the initiating agent message both live and after a cold load", async ({
  appPage,
  runtime,
}) => {
  await appPage.setViewportSize({ width: 1396, height: 900 });
  const scene = await prepareSessionMessageScene(appPage, runtime);
  const receiverId = await createNamedSession(scene, receiverAgent, receiverTitle);
  const senderId = await createNamedSession(scene, senderAgent, senderAlphaTitle);
  fixture.writeReplacements({
    [TARGET_PLACEHOLDER]: receiverId,
    [SENDER_PLACEHOLDER]: senderId,
  });

  const receiver = await openNamedSession(scene, receiverAgent, receiverId);
  await sendFromComposer(scene, receiver, "hello reviewer");
  await expect(receiver.window.getByText("Ready to review.")).toBeVisible();

  await promptSession(scene, senderId, "ask with clarify");
  await assertSeeTheTalkOpensInitiatingMessage(receiver.window);

  // Cold-load the recipient permalink while the clarify question is still pending.
  await appPage.goto("about:blank");
  const reloaded = await openNamedSession(scene, receiverAgent, receiverId);
  await assertSeeTheTalkOpensInitiatingMessage(reloaded.window);
});
