import path from "node:path";
import { fileURLToPath } from "node:url";

import { sessionWindow } from "../fixtures/os-navigation";
import { sessionClarifySelectors, sessionWindowSelectors } from "../fixtures/selectors";
import {
  createNamedSession,
  createTempFixtureHandle,
  messagesDrawer,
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
  const incoming = drawer
    .getByTestId("agent-message-bubble")
    .filter({ hasText: "Which billing tier should we migrate first?" });
  const outgoing = drawer
    .getByTestId("agent-message-bubble")
    .filter({ hasText: "Migrating the chosen billing tier first." });
  await expect(incoming).toHaveAttribute("data-direction", "in");
  await expect(outgoing).toHaveAttribute("data-direction", "out");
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
  const marks = receiver.window.getByTestId("agent-message-mark");
  await expect(marks).toHaveCount(2);
  const oldMarkCount = marks.nth(0).getByTestId("agent-message-count");
  const lastMarkCount = marks.nth(1).getByTestId("agent-message-count");
  await expect(lastMarkCount).toContainText("5 messages");

  // Scroll up to Mark 1 so the transcript is detached from the bottom pin.
  await oldMarkCount.scrollIntoViewIfNeeded();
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
  await expect(lastMarkCount).toContainText("6 messages");
  const afterArrivalTop = await ui.chatView.evaluate(view => view.scrollTop);
  expect(Math.abs(afterArrivalTop - readingTop)).toBeLessThanOrEqual(1);

  // Open the drawer at the old mark and confirm it starts well above the bottom.
  await oldMarkCount.click();
  const drawer = messagesDrawer(receiver.window);
  await expect(drawer).toBeVisible();
  await expect(oldMarkCount).toHaveAttribute("aria-expanded", "true");
  await expect(lastMarkCount).toHaveAttribute("aria-expanded", "false");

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
        gap: scroller.scrollHeight - scroller.clientHeight - scroller.scrollTop,
      };
    });
  await expect.poll(async () => (await listMetrics()).gap).toBeGreaterThan(80);
  const drawerBefore = await listMetrics();

  // Another new message arrives at the end; reading an old mark does not move the drawer.
  await promptSession(scene, senderId, "send live scroll note 2");
  await expect(lastMarkCount).toContainText("7 messages");
  const drawerAfter = await listMetrics();
  expect(Math.abs(drawerAfter.top - drawerBefore.top)).toBeLessThanOrEqual(2);
  await expect(oldMarkCount).toHaveAttribute("aria-expanded", "true");

  // Pressing Next mark moves the drawer to the last mark and lights it in the transcript.
  const nextButton = drawer.getByRole("button", { name: "Next mark" });
  await expect(nextButton).toBeEnabled();
  await nextButton.click();
  await expect(lastMarkCount).toHaveAttribute("aria-expanded", "true");
  await expect(oldMarkCount).toHaveAttribute("aria-expanded", "false");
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
  await expect(drawer).toBeVisible();
  const overlay = appPage.locator('[data-slot="resizable-drawer"][data-mode="overlay"]');
  await expect(overlay).toBeVisible();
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
  const questionBubble = drawer
    .getByTestId("agent-message-bubble")
    .filter({ hasText: "Does the retry budget reset per job?" });
  await expect(questionBubble).toBeVisible();
  await expect(questionBubble).toHaveAttribute("data-direction", "out");
  await expect(questionBubble).toContainText(`${receiverTitle} has not answered yet`);

  // The receiver matched `Message ID "am-retry-question".` in its provider header and answered with
  // `in_reply_to: "am-retry-question"`, then finished its turn to settle the reply watch.
  const answerBubble = drawer
    .getByTestId("agent-message-bubble")
    .filter({ hasText: "Yes, the retry budget resets per job." });
  await expect(answerBubble).toBeVisible({ timeout: 30_000 });
  await expect(answerBubble).toHaveAttribute("data-direction", "in");
  const quote = answerBubble.getByTestId("agent-message-question");
  await expect(quote).toBeVisible();
  await expect(quote).toContainText("Does the retry budget reset per job?");
  await expect(questionBubble).not.toContainText(`${receiverTitle} has not answered yet`, {
    timeout: 30_000,
  });

  // Reloading preserves the recorded question link and settled wait state.
  await appPage.reload();
  await sender.window.getByTestId("agent-message-count").first().click();
  await expect(drawer).toBeVisible();
  const reloadedAnswer = drawer
    .getByTestId("agent-message-bubble")
    .filter({ hasText: "Yes, the retry budget resets per job." });
  const reloadedQuestion = drawer
    .getByTestId("agent-message-bubble")
    .filter({ hasText: "Does the retry budget reset per job?" });
  await expect(reloadedAnswer.getByTestId("agent-message-question")).toContainText(
    "Does the retry budget reset per job?"
  );
  await expect(reloadedQuestion).not.toContainText(`${receiverTitle} has not answered yet`);
});

test("AM-E2E-006: finding a word only in a hidden agent message opens the drawer with the match highlighted", async ({
  appPage,
  runtime,
}) => {
  const hiddenWord = "quasarbudget";
  const scene = await prepareSessionMessageScene(appPage, runtime);
  const receiverId = await createNamedSession(scene, receiverAgent, receiverTitle);
  fixture.writeReplacements({ [TARGET_PLACEHOLDER]: receiverId });
  const senderId = await createNamedSession(scene, senderAgent, senderAlphaTitle);

  await promptSession(scene, receiverId, "hello reviewer");
  await promptSession(scene, senderId, "send hidden keyword");
  await waitForSessionEventText(scene, receiverId, "Threshold check queued.");

  const receiver = await openNamedSession(scene, receiverAgent, receiverId);
  const ui = sessionWindowSelectors(receiver.window, appPage);
  await expect(receiver.window.getByText("Threshold check queued.")).toBeVisible();
  await expect(receiver.window.getByTestId("agent-message-mark")).toHaveCount(1);
  await expect(messagesDrawer(receiver.window)).toHaveCount(0);
  await expect(receiver.window.getByText(hiddenWord)).toHaveCount(0);

  await ui.chatView.click();
  await appPage.keyboard.press("ControlOrMeta+f");
  const findBar = receiver.window.getByTestId("session-find-bar");
  const findInput = findBar.getByTestId("session-find-input");
  await expect(findInput).toBeVisible();
  await findInput.fill(hiddenWord);
  await expect(findBar.getByTestId("session-find-match")).toHaveCount(1);
  await findInput.press("Enter");

  const drawer = messagesDrawer(receiver.window);
  await expect(drawer).toBeVisible();
  const matchedBubble = drawer.getByTestId("agent-message-bubble").filter({ hasText: hiddenWord });
  await expect(matchedBubble).toBeVisible();
  await expect(receiver.window.getByTestId("agent-message-count")).toHaveAttribute(
    "aria-expanded",
    "true"
  );
  await expect
    .poll(() =>
      appPage.evaluate(() => [
        ...Array.from(CSS.highlights.get("session-find-active") ?? [], range => range.toString()),
        ...Array.from(CSS.highlights.get("session-find-match") ?? [], range => range.toString()),
        ...Array.from(
          document.querySelectorAll('[data-testid="session-messages-drawer"] mark'),
          mark => mark.textContent ?? ""
        ),
      ])
    )
    .toContain(hiddenWord);
});
