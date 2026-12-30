import { mkdir, writeFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";

import type { Locator, Page } from "@playwright/test";

import { sessionWindow } from "../fixtures/os-navigation";
import type { BrowserRuntime } from "../fixtures/runtime";
import { sessionWindowSelectors } from "../fixtures/selectors";
import {
  createNamedSession,
  createTempFixtureHandle,
  drawerBubbleByBody,
  messagesDrawer,
  openNamedSession,
  prepareSessionMessageScene,
  promptSession,
  sendFromComposer,
  sessionAPIPath,
  type SessionMessageScene as Scene,
} from "../fixtures/session-messages";
import { expect, test } from "../fixtures/test";

// Agent collaboration (`.compozy/tasks/agent-collaboration/_tests.md` E2E-001…E2E-003, updated for
// `.compozy/tasks/agent-messages/_tests.md` marks and drawer).
// The sender agent calls `compozy__session_prompt` for real through its hosted MCP server
// (acpmock `native_tool_call`), so the daemon stamps the sender, queues or dispatches the
// message, arms the reply watch and wakes the sender exactly as for a provider. A native call
// needs the receiver's session id, which exists only at run time: each worker copies the
// fixture to a temp file the seeded agent reads, and every test rewrites that copy with its
// receiver's id before it creates the sender (the driver reads its fixture when the sender's
// session starts).
const sourceFixturePath = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../../internal/testutil/acpmock/testdata/browser_session_messages_fixture.json"
);
const TARGET_PLACEHOLDER = "__TARGET_SESSION_ID__";
const fixture = createTempFixtureHandle(sourceFixturePath, "compozy-session-messages-fixture-");

const senderAgent = "session-message-sender";
const receiverAgent = "session-message-receiver";
// The receiver that waits on a monitor needs hosted native tools, so it stays a separate agent.
const reporterAgent = "session-message-reporter";
const senderTitle = "Refactor billing";
const receiverTitle = "Billing reviewer";

test.use({
  runtimeOptions: {
    seed: {
      mockAgents: [
        { fixturePath: fixture.path, fixtureAgent: senderAgent },
        { fixturePath: fixture.path, fixtureAgent: receiverAgent },
        { fixturePath: fixture.path, fixtureAgent: reporterAgent },
      ],
    },
  },
});

/** Points the sender's native `session_prompt` calls at this test's receiver, then creates it. */
async function createSender(scene: Scene, receiverId: string): Promise<string> {
  fixture.writeReplacements({ [TARGET_PLACEHOLDER]: receiverId });
  return createNamedSession(scene, senderAgent, senderTitle);
}

test("E2E-001: a session message renders behind a mark and opens in the drawer, not as an operator bubble", async ({
  appPage,
  runtime,
}) => {
  const scene = await prepareSessionMessageScene(appPage, runtime);
  const receiverId = await createNamedSession(scene, receiverAgent, receiverTitle);
  const receiver = await openNamedSession(scene, receiverAgent, receiverId);
  await sendFromComposer(scene, receiver, "hello reviewer");
  await expect(receiver.window.getByText("Ready to review.")).toBeVisible();

  const senderId = await createSender(scene, receiverId);
  await promptSession(scene, senderId, "send the reviewer a question");

  const mark = receiver.window.getByTestId("agent-message-mark");
  await expect(mark).toHaveCount(1);
  await expect(mark).toBeVisible();
  await expect(receiver.window.getByTestId("session-message-card")).toHaveCount(0);
  await expect(mark.getByTestId("agent-message-face")).toHaveCount(1);
  const count = mark.getByTestId("agent-message-count");
  await expect(count).toContainText("1 message");
  await expect(
    receiver.window.getByText("Per job. The retry budget caps attempts across a job's requests.")
  ).toBeVisible();
  await expect(receiver.window.getByTestId("session-sent-replies")).toHaveCount(0);
  // Only the operator's own prompt is a right-aligned bubble.
  const bubbles = receiver.window.getByTestId("user-message-bubble");
  await expect(bubbles).toHaveCount(1);
  await expect(bubbles).toContainText("hello reviewer");

  await count.click();
  await expect(count).toHaveAttribute("aria-expanded", "true");
  const drawer = messagesDrawer(receiver.window);
  await expect(drawer).toBeVisible();
  const message = drawer.getByTestId("agent-message-bubble");
  await expect(message).toHaveCount(1);
  await expect(message).toHaveAttribute("data-direction", "in");
  await expect(message).toContainText(
    "Is the retry budget in billing.toml per request or per job?"
  );

  await message.getByRole("button", { name: senderTitle }).click();
  await expect(sessionWindow(appPage, senderId)).toBeVisible();
});

test("an inbound mark stays still as a grouped run starts its next tool", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const scene = await prepareSessionMessageScene(appPage, runtime);
  const receiverId = await createNamedSession(scene, receiverAgent, receiverTitle);
  // Fill the scroller before opening it so the end pin actually moves with its content.
  for (let turn = 0; turn < 6; turn += 1) {
    await promptSession(scene, receiverId, "hello reviewer");
  }
  const receiver = await openNamedSession(scene, receiverAgent, receiverId);
  const ui = sessionWindowSelectors(receiver.window, appPage);
  await expect(ui.chatView.getByText("Ready to review.").last()).toBeVisible();
  const senderId = await createSender(scene, receiverId);

  // A small upward gesture hands the viewport to the reader even inside the
  // 40px band. Appending and measuring the incoming mark must not move it.
  const bottomGap = () =>
    ui.chatView.evaluate(view => view.scrollHeight - view.clientHeight - view.scrollTop);
  await expect.poll(bottomGap).toBeLessThanOrEqual(1);
  await ui.chatView.hover();
  await appPage.mouse.wheel(0, -24);
  // Chromium can deliver a wheel gesture over several frames. Take the
  // baseline only after the reader has moved and two samples agree.
  let readingTop = -1;
  await expect
    .poll(async () => {
      const { top, gap } = await ui.chatView.evaluate(view => ({
        top: view.scrollTop,
        gap: view.scrollHeight - view.clientHeight - view.scrollTop,
      }));
      const settled = top === readingTop && gap > 1 && gap < 40;
      readingTop = top;
      return settled;
    })
    .toBe(true);
  await promptSession(scene, senderId, "request checks");

  const mark = ui.chatView.getByTestId("agent-message-mark");
  const group = ui.chatView.getByTestId("work-summary-row");
  const live = ui.chatView.getByTestId("live-tool");
  await expect(group).toHaveAttribute("data-live", "true");
  await expect(mark).toBeAttached();
  await expect(ui.chatView.getByTestId("session-message-card")).toHaveCount(0);
  const afterDelivery = await ui.chatView.evaluate(view => view.scrollTop);
  expect(Math.abs(afterDelivery - readingTop)).toBeLessThanOrEqual(1);

  // Re-arm following for the settled-to-running transition.
  await ui.chatView.hover();
  await appPage.mouse.wheel(0, 2_000);
  await expect.poll(bottomGap).toBeLessThanOrEqual(1);
  await expect(mark).toBeInViewport();
  await expect(live).toHaveCount(0);
  const position = () =>
    mark.evaluate(element => {
      const viewport = element.closest<HTMLElement>('[data-testid="chat-view"]')!;
      return {
        top: element.getBoundingClientRect().top - viewport.getBoundingClientRect().top,
        scroll: viewport.scrollTop,
        gap: viewport.scrollHeight - viewport.clientHeight - viewport.scrollTop,
      };
    });
  const before = await position();
  expect(before.scroll).toBeGreaterThan(0);
  expect(Math.abs(before.gap)).toBeLessThanOrEqual(1);
  await browserArtifacts.captureScreenshot("between-grouped-calls", appPage);

  await expect(live).toBeVisible({ timeout: 15_000 });
  await expect(group).toHaveAttribute("data-live", "true");
  const after = await position();
  expect(Math.abs(after.gap)).toBeLessThanOrEqual(1);
  expect(Math.abs(after.top - before.top)).toBeLessThanOrEqual(1);
  await browserArtifacts.captureScreenshot("next-grouped-call", appPage);
  await ui.stopSession();
  await expect(live).toHaveCount(0);
});

test("E2E-002: a queued message opens its sender, offers only Steer and Remove, and leaves the queue on removal", async ({
  appPage,
  runtime,
}) => {
  const scene = await prepareSessionMessageScene(appPage, runtime);
  const receiverId = await createNamedSession(scene, receiverAgent, receiverTitle);
  const receiver = await openNamedSession(scene, receiverAgent, receiverId);
  await sendFromComposer(scene, receiver, "hold on a long review");
  await expect(receiver.window.getByText("Reviewing the whole module.")).toBeVisible();

  const senderId = await createSender(scene, receiverId);
  await promptSession(scene, senderId, "queue a note for the reviewer");

  const sender = receiver.window.getByTestId("composer-queued-sender");
  await expect(sender).toContainText(`From${senderTitle}`);
  await sender
    .getByRole("button", { name: `Open ${senderTitle}`, exact: true })
    .click({ modifiers: ["ControlOrMeta"] });
  await expect(sessionWindow(appPage, senderId)).toBeVisible();
  await expect(receiver.window).toBeVisible();

  const row = receiver.window
    .getByTestId("composer-queued-prompt-row")
    .filter({ has: appPage.getByTestId("composer-queued-sender") });
  const actions = row.getByRole("group", { name: `Actions for message from ${senderTitle}` });
  // Agent-authored (#760): the operator may Steer or Remove it, never edit its text.
  await expect(actions.getByRole("button")).toHaveCount(2);
  await expect(row.getByRole("button", { name: "Edit queued message" })).toHaveCount(0);
  const steer = actions.getByRole("button", { name: `Steer message from ${senderTitle}` });
  await expect(steer).toBeVisible();
  await expect(steer).toBeEnabled();
  await actions.getByRole("button", { name: `Remove message from ${senderTitle}` }).click();
  await expect(sender).toHaveCount(0);
  await expect
    .poll(async () => {
      const queue = await runtime.requestJSON<{ inputs: unknown[] }>(
        sessionAPIPath(scene.workspaceId, receiverId, "/prompt/queue")
      );
      return queue.inputs.length;
    })
    .toBe(0);
});

test("E2E-003: the sender sees its waiting question and then the reply in the messages drawer", async ({
  appPage,
  runtime,
}) => {
  const scene = await prepareSessionMessageScene(appPage, runtime);
  const receiverId = await createNamedSession(scene, receiverAgent, receiverTitle);
  const senderId = await createSender(scene, receiverId);
  const sender = await openNamedSession(scene, senderAgent, senderId);
  await sendFromComposer(scene, sender, "ask the reviewer and wait");

  const firstMark = sender.window.getByTestId("agent-message-mark").first();
  await expect(firstMark).toBeVisible();
  await expect(sender.window.getByTestId("session-sent-card")).toHaveCount(0);
  await firstMark.getByTestId("agent-message-count").click();

  const drawer = messagesDrawer(sender.window);
  await expect(drawer).toBeVisible();
  const sent = drawerBubbleByBody(
    drawer,
    "out",
    "Is the retry budget per request or per job? Your answer comes back to me."
  );
  await expect(sent).toHaveCount(1);
  await expect(sent).toBeVisible();
  await expect(sent).toContainText(`${receiverTitle} has not answered yet`);

  const reply = drawerBubbleByBody(
    drawer,
    "in",
    "Per job. The retry budget caps attempts across a job's requests."
  );
  await expect(reply).toHaveCount(1, { timeout: 30_000 });
  await expect(reply).toBeVisible();
  await expect(reply).toContainText(receiverTitle);
  await expect(sent).toHaveCount(1);
  await expect(sent).not.toContainText(`${receiverTitle} has not answered yet`);
  await expect(sender.window.getByTestId("session-reply-card")).toHaveCount(0);
  // The reply wake started a turn on the sender with the answer.
  await expect(sender.window.getByText("The reviewer answered: per job.")).toBeVisible();
});

test("a receiver links the interim and final answers to the sender live and after reload", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const scene = await prepareSessionMessageScene(appPage, runtime);
  const receiverId = await createNamedSession(scene, reporterAgent, receiverTitle);
  const receiver = await openNamedSession(scene, reporterAgent, receiverId);
  const senderId = await createSender(scene, receiverId);
  await promptSession(scene, senderId, "ask for the retry results");

  // Rule R4 + US-001.EC-5: another agent started this session, so the opening message stays a card
  // with no mark, and the receiver's own interim and final answers keep their Sent to markers.
  await expect(receiver.window.getByTestId("session-message-card")).toHaveCount(1);
  await expect(receiver.window.getByTestId("agent-message-mark")).toHaveCount(0);
  const answers = receiver.window.getByTestId("assistant-message");
  const interim = answers.filter({ hasText: "The retry tests are still running." });
  const final = answers.filter({ hasText: "All 12 retry tests passed." });
  const marker = (answer: Locator) => answer.getByTestId("session-sent-replies");
  await expect(marker(interim)).toContainText("Interim reply");
  await expect(marker(interim).getByRole("button", { name: senderTitle })).toBeVisible();
  await expect(marker(final)).toContainText("Sent to", { timeout: 30_000 });
  await expect(marker(final)).not.toContainText("Interim reply");
  await appPage.setViewportSize({ width: 1440, height: 900 });
  await browserArtifacts.captureScreenshot("receiver-replies", appPage);
  await appPage.setViewportSize({ width: 320, height: 840 });
  await expect(marker(interim).getByRole("button", { name: senderTitle })).toBeVisible();
  const markerFits = (element: Element) => element.scrollWidth <= element.clientWidth;
  expect(await marker(interim).evaluate(markerFits)).toBe(true);
  await browserArtifacts.captureScreenshot("receiver-replies-narrow", appPage);
  await appPage.evaluate(() => window.localStorage.setItem("compozy.theme", "light"));

  await appPage.reload();
  await expect(receiver.window.getByTestId("session-message-card")).toHaveCount(1);
  await expect(receiver.window.getByTestId("agent-message-mark")).toHaveCount(0);
  await expect(marker(interim)).toContainText("Interim reply");
  await expect(receiver.window.getByTestId("session-sent-replies")).toHaveCount(2);
  expect(await marker(interim).evaluate(markerFits)).toBe(true);
  await browserArtifacts.captureScreenshot("receiver-replies-narrow-light", appPage);
  await appPage.setViewportSize({ width: 1440, height: 900 });
  await expect(marker(final).getByRole("button", { name: senderTitle })).toBeVisible();
  await browserArtifacts.captureScreenshot("receiver-replies-light", appPage);
  await marker(final).getByRole("button", { name: senderTitle }).press("Enter");
  await expect(sessionWindow(appPage, senderId)).toBeVisible();
});

interface HeaderGeometry {
  title: string | null;
  ellipsized: boolean;
  titleRight: number;
  trailingLeft: number;
  trailingRight: number;
  bubbleRight: number;
}

/** Where a bubble's linked title ends relative to the header items after it and the bubble edge. */
async function headerGeometry(bubble: Locator): Promise<HeaderGeometry> {
  return bubble.evaluate(element => {
    const header =
      element.querySelector<HTMLElement>('[data-testid="agent-message-header"]') ?? element;
    const link = header.querySelector<HTMLElement>('[data-testid="session-message-party-link"]');
    const text = link?.querySelector<HTMLElement>("span") ?? link;
    if (!link || !text) throw new Error("bubble has no linked party title");
    const trailing = [
      ...header.querySelectorAll<HTMLElement>(
        '[data-testid="session-message-chip"], [data-testid="session-sent-reply-state"], [data-testid="session-reply-outcome"], [data-testid="session-message-time"]'
      ),
    ].map(item => item.getBoundingClientRect());
    if (trailing.length === 0) throw new Error("bubble has no trailing header items");
    return {
      title: link.getAttribute("title"),
      ellipsized: text.scrollWidth > text.clientWidth,
      titleRight: link.getBoundingClientRect().right,
      trailingLeft: Math.min(...trailing.map(rect => rect.left)),
      trailingRight: Math.max(...trailing.map(rect => rect.right)),
      bubbleRight: element.getBoundingClientRect().right,
    };
  });
}

/** Adds the computer of the sender to each message origin that names this session. */
function withSenderComputer(value: unknown, senderId: string, computer: object): unknown {
  if (Array.isArray(value)) return value.map(item => withSenderComputer(item, senderId, computer));
  if (value === null || typeof value !== "object") return value;
  const next = Object.fromEntries(
    Object.entries(value).map(([key, item]) => [key, withSenderComputer(item, senderId, computer)])
  );
  return next.kind === "session" && next.session_id === senderId ? { ...next, ...computer } : next;
}

// One daemon cannot sign as another computer, so the test delivers a real message and adds the
// public computer fields to the transcript read. The daemon side is IT-owned in `internal`.
test("E2E-005: a message from another computer shows its sender in the messages drawer", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const scene = await prepareSessionMessageScene(appPage, runtime);
  const receiverId = await createNamedSession(scene, receiverAgent, receiverTitle);
  const receiver = await openNamedSession(scene, receiverAgent, receiverId);
  await sendFromComposer(scene, receiver, "hello reviewer");
  await expect(receiver.window.getByText("Ready to review.")).toBeVisible();

  const senderId = await createSender(scene, receiverId);
  await promptSession(scene, senderId, "send the reviewer a question");
  await expect(
    receiver.window.getByText("Per job. The retry budget caps attempts across a job's requests.")
  ).toBeVisible();

  let computer: object = { computer_id: "cmp_e2e_studio", computer_name: "Mac Studio" };
  await appPage.route(
    url => url.pathname.endsWith(`/sessions/${encodeURIComponent(receiverId)}/transcript`),
    async route => {
      const response = await route.fetch();
      const json = withSenderComputer(await response.json(), senderId, computer);
      await route.fulfill({ response, json });
    }
  );

  await appPage.reload();
  await expect(receiver.window.getByTestId("session-message-card")).toHaveCount(0);
  await receiver.window.getByTestId("agent-message-count").click();
  const drawer = messagesDrawer(receiver.window);
  await expect(drawer).toBeVisible();
  const message = drawer.getByTestId("agent-message-bubble").first();
  await expect(message).toBeVisible();
  await expect(message.getByTestId("session-message-party-computer")).toHaveText("Mac Studio");
  // This app has no such computer, so the sender keeps its title and has no link.
  await expect(message.getByRole("button", { name: senderTitle })).toHaveCount(0);
  await expect(message).not.toContainText("You can't reply to it from here.");
  await browserArtifacts.captureScreenshot("session-message-remote-sender", appPage);

  computer = { computer_name: "Office laptop" };
  await appPage.reload();
  await receiver.window.getByTestId("agent-message-count").click();
  await expect(drawer).toBeVisible();
  const device = drawer.getByTestId("agent-message-bubble").first();
  await expect(device).toContainText(
    `${senderTitle} on Office laptop. You can't reply to it from here.`
  );
});

test("E2E-004: a long session title ellipsizes in the messages drawer without covering the time (#1097)", async ({
  appPage,
  runtime,
}) => {
  const longTitle = "Preparar BnUI para migração do AdvOS (tema AdvOS + base-ui 1.8 + ícones)";
  const scene = await prepareSessionMessageScene(appPage, runtime);
  const receiverId = await createNamedSession(scene, receiverAgent, longTitle);
  const senderId = await createSender(scene, receiverId);
  const sender = await openNamedSession(scene, senderAgent, senderId);
  await sendFromComposer(scene, sender, "ask the reviewer and wait");

  await expect(sender.window.getByText("The reviewer answered: per job.")).toBeVisible({
    timeout: 30_000,
  });
  await expect(sender.window.getByTestId("session-sent-card")).toHaveCount(0);
  await expect(sender.window.getByTestId("session-reply-card")).toHaveCount(0);

  await sender.window.getByTestId("agent-message-count").first().click();
  const drawer = messagesDrawer(sender.window);
  await expect(drawer).toBeVisible();
  const sent = drawerBubbleByBody(
    drawer,
    "out",
    "Is the retry budget per request or per job? Your answer comes back to me."
  );
  const reply = drawerBubbleByBody(
    drawer,
    "in",
    "Per job. The retry budget caps attempts across a job's requests."
  );
  await expect(sent).toHaveCount(1);
  await expect(sent).toBeVisible();
  await expect(reply).toHaveCount(1);
  await expect(reply).toBeVisible();

  // Invariant: the title shrinks first and clips with an ellipsis inside its column; the
  // header items after it stay whole, to its right, and inside the bubble.
  for (const bubble of [sent, reply]) {
    await expect(bubble.getByRole("button", { name: longTitle })).toBeVisible();
    const geometry = await headerGeometry(bubble);
    expect(geometry.title).toBe(longTitle);
    expect(geometry.ellipsized).toBe(true);
    expect(geometry.titleRight).toBeLessThanOrEqual(geometry.trailingLeft);
    expect(geometry.trailingRight).toBeLessThanOrEqual(geometry.bubbleRight);
  }
});

// Composer mentions (`.compozy/tasks/composer-mentions/_tests.md` E2E-001…E2E-003, titled
// CM-E2E-001…CM-E2E-003 so they stay distinct from the agent-collaboration journeys above): the
// `@` picker reads the real `searchSessionFiles` route and session catalog, the daemon resolves
// the sent tokens, and the transcript renders only what it verified. The daemon persists
// no absolute path and no references text — the prompt delivery manifest records what each
// turn delivered (`mentions.links`, `mentions.sessions`, `mentions.references_form`).
test.describe("composer mentions", () => {
  const mentionFixturePath = path.resolve(
    path.dirname(fileURLToPath(import.meta.url)),
    "../../../internal/testutil/acpmock/testdata/browser_composer_mentions_fixture.json"
  );
  const mentionAgent = "composer-mentions-agent";
  const promptPath = "internal/acp/client_prompt.go";

  test.use({
    runtimeOptions: {
      seed: { mockAgents: [{ fixturePath: mentionFixturePath, fixtureAgent: mentionAgent }] },
    },
  });

  interface DeliveredMentions {
    links: number;
    sessions: number;
    references_form?: string;
  }

  interface RecordedMention {
    kind: string;
    target: string;
  }

  /** Every value under `key` anywhere in the session's event envelope. */
  function valuesUnder(value: unknown, key: string, found: unknown[] = []): unknown[] {
    if (Array.isArray(value)) {
      for (const item of value) valuesUnder(item, key, found);
    } else if (value !== null && typeof value === "object") {
      for (const [entryKey, entry] of Object.entries(value)) {
        if (entryKey === key) found.push(entry);
        valuesUnder(entry, key, found);
      }
    }
    return found;
  }

  async function sessionEvents(scene: Scene, sessionId: string): Promise<unknown> {
    return scene.runtime.requestJSON<unknown>(
      sessionAPIPath(scene.workspaceId, sessionId, "/events")
    );
  }

  /** The prompt delivery manifests' mention counts for this session. */
  async function deliveredMentions(scene: Scene, sessionId: string): Promise<DeliveredMentions[]> {
    return valuesUnder(await sessionEvents(scene, sessionId), "mentions").filter(
      (value): value is DeliveredMentions =>
        value !== null && typeof value === "object" && !Array.isArray(value) && "links" in value
    );
  }

  /** The daemon-verified mentions recorded on this session's input events. */
  async function recordedMentions(scene: Scene, sessionId: string): Promise<RecordedMention[]> {
    return valuesUnder(await sessionEvents(scene, sessionId), "mentions")
      .filter(Array.isArray)
      .flat()
      .filter(
        (value): value is RecordedMention =>
          value !== null && typeof value === "object" && "kind" in value && "target" in value
      );
  }

  async function prepareMentions(appPage: Page, runtime: BrowserRuntime): Promise<Scene> {
    if (!runtime.paths) throw new Error("composer mention E2E requires an isolated runtime");
    const workspaceDir = runtime.paths.workspaceDir;
    await mkdir(path.join(workspaceDir, "internal", "acp"), { recursive: true });
    await writeFile(path.join(workspaceDir, promptPath), "package acp\n", "utf8");
    await writeFile(path.join(workspaceDir, "README.md"), "# Mentions\n", "utf8");
    return prepareSessionMessageScene(appPage, runtime);
  }

  test("CM-E2E-001: picking a file from the @ picker sends its token and the transcript keeps the chip", async ({
    appPage,
    runtime,
  }) => {
    const scene = await prepareMentions(appPage, runtime);
    const sessionId = await createNamedSession(scene, mentionAgent, "Review the prompt builder");
    const { window } = await openNamedSession(scene, mentionAgent, sessionId);
    const ui = sessionWindowSelectors(window, appPage);

    await ui.composerTextarea.click();
    await ui.composerTextarea.pressSequentially("Review @clie");
    const picker = window.getByRole("listbox", { name: "Mentions" });
    const row = picker.getByRole("option", { name: /client_prompt\.go/ });
    await expect(row).toBeVisible();
    await expect(row).toContainText("internal/acp");
    // Rows from an earlier query stay visible but the keyboard never picks them; Enter commits
    // only once the typed query's own rows have landed and the target is highlighted.
    await expect(picker).not.toHaveAttribute("aria-busy", "true");
    await expect(row).toHaveAttribute("aria-selected", "true");
    await ui.composerTextarea.press("Enter");

    const composerChip = window.getByTestId("composer-input").getByTestId("session-mention-chip");
    await expect(composerChip).toHaveAttribute("data-mention-target", promptPath);
    await expect(composerChip).toContainText("client_prompt.go");
    await expect(picker).toHaveCount(0);
    await ui.composerTextarea.press("Enter");

    const bubble = window.getByTestId("user-message-bubble");
    await expect(bubble).toContainText("Review client_prompt.go");
    await expect(window.getByText("Read the mentioned context.")).toBeVisible();

    await appPage.reload();
    const historyChip = window
      .getByTestId("user-message-bubble")
      .getByTestId("session-mention-chip")
      .filter({ hasText: "client_prompt.go" });
    await expect(historyChip).toHaveAttribute("data-mention-target", promptPath);

    // The input event recorded the verified file, and the turn delivered one resource_link.
    await expect
      .poll(async () => (await recordedMentions(scene, sessionId)).map(m => m.target))
      .toContain(promptPath);
    await expect
      .poll(async () => (await deliveredMentions(scene, sessionId)).map(m => m.links))
      .toContain(1);
  });

  test("CM-E2E-002: a session picked from the @ picker renders as its title, opens that session, and reaches the agent as a reference", async ({
    appPage,
    runtime,
  }) => {
    const scene = await prepareMentions(appPage, runtime);
    const referencedId = await createNamedSession(scene, mentionAgent, "Fix login bug");
    const sessionId = await createNamedSession(scene, mentionAgent, "Pick up the login fix");
    const { window } = await openNamedSession(scene, mentionAgent, sessionId);
    const ui = sessionWindowSelectors(window, appPage);

    await ui.composerTextarea.click();
    await ui.composerTextarea.pressSequentially("Continue from @Fix");
    const sessions = window.getByTestId("composer-mention-group-sessions");
    await expect(sessions.getByRole("option", { name: /Fix login bug/ })).toBeVisible();
    // The session being prompted is never offered.
    await expect(sessions.getByRole("option", { name: /Pick up the login fix/ })).toHaveCount(0);
    await sessions.getByRole("option", { name: /Fix login bug/ }).click();
    await ui.composerTextarea.press("Enter");

    const chip = window
      .getByTestId("user-message-bubble")
      .getByRole("button", { name: `Session Fix login bug (${referencedId})` });
    await expect(chip).toBeVisible();

    // B's turn carried the <compozy_session_references> block for A: the input event
    // recorded the verified session, and the delivery manifest counts one reference in
    // the tool-reading form.
    await expect
      .poll(async () =>
        (await recordedMentions(scene, sessionId))
          .filter(m => m.kind === "session")
          .map(m => m.target)
      )
      .toContain(referencedId);
    await expect
      .poll(async () =>
        (await deliveredMentions(scene, sessionId)).map(
          m => `${m.sessions}:${m.references_form ?? ""}`
        )
      )
      .toContain("1:reference");

    await chip.click();
    await expect(sessionWindow(appPage, referencedId)).toBeVisible();
  });

  test("CM-E2E-003: a typed token without the picker still resolves to a verified chip", async ({
    appPage,
    runtime,
  }) => {
    const scene = await prepareMentions(appPage, runtime);
    const sessionId = await createNamedSession(scene, mentionAgent, "Typed mention");
    const { window } = await openNamedSession(scene, mentionAgent, sessionId);
    const ui = sessionWindowSelectors(window, appPage);

    // The trailing space ends the token, so the picker is closed when Enter sends.
    await ui.composerTextarea.fill("Check @README.md ");
    await ui.composerTextarea.press("Enter");

    const chip = window
      .getByTestId("user-message-bubble")
      .getByTestId("session-mention-chip")
      .filter({ hasText: "README.md" });
    await expect(chip).toHaveAttribute("data-mention-kind", "file");
    await expect(window.getByTestId("composer-input")).not.toContainText("README.md");
  });
});
