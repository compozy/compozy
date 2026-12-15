import path from "node:path";
import { fileURLToPath } from "node:url";

import type { Client } from "@modelcontextprotocol/sdk/client/index.js";
import type { Page } from "@playwright/test";

import {
  connectHostedMcpClient,
  readHostedMcpDescriptor,
  teardownHostedMcp,
  type HostedMcpConnection,
} from "../fixtures/hosted-mcp";
import type { BrowserRuntime, RuntimePaths } from "../fixtures/runtime";
import { sessionWindow, switchWorkspace } from "../fixtures/os-navigation";
import { sessionClarifySelectors, sessionWindowSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";
import { completeOnboardingIfPrompted } from "../fixtures/workspace";

// Reuse the proven holding-turn fixture: `hold native approval` reports readiness then blocks until
// cancelled, keeping the session live while a hosted-MCP tool call surfaces its interaction. Clarify
// is read-only (`RiskRead`, no interaction gate), so `approve-reads` does not open a permission prompt.
const MOCK_AGENT = "mock-session-clarify";
const FIXTURE_AGENT = "tool-approval-grants";
const CLARIFY_TOOL = "compozy__clarify";
const CLARIFY_CHOICES = ["Staging", "Production"];
const CHOSEN_INDEX = 1;
// Multi-line on purpose: the daemon keeps the agent's line breaks and the dock and receipt render them.
const CLARIFY_QUESTION =
  "Which environment should deploy first?\n- Staging: canary for 1h\n- Production: all regions";
const CLARIFY_LINES = CLARIFY_QUESTION.split("\n");

function repoFixture(name: string): string {
  return path.resolve(
    path.dirname(fileURLToPath(import.meta.url)),
    "../../..",
    "internal/testutil/acpmock/testdata",
    name
  );
}

function assertLaunchRuntime(
  runtime: BrowserRuntime
): asserts runtime is BrowserRuntime & { paths: RuntimePaths } {
  if (runtime.mode !== "launch" || !runtime.paths) {
    throw new Error("session clarify E2E requires a launch-mode runtime with paths");
  }
}

interface SessionEnvelope {
  session: { id: string; agent_name: string; workspace_id: string };
}

interface ClarifyStructuredResult {
  choice: number | null;
  text: string;
  fallback: boolean;
  answers?: { choice?: number | null; text?: string }[];
  canceled?: boolean;
  pending?: boolean;
  pending_request_id?: string;
}

interface ClarificationsList {
  clarifications: unknown[];
}

function clarificationsPath(workspaceId: string, sessionId: string): string {
  return `/api/workspaces/${encodeURIComponent(workspaceId)}/sessions/${encodeURIComponent(
    sessionId
  )}/clarifications`;
}

/**
 * Extract the frozen `{choice, text, fallback}` answer from the MCP tool result. Prefers the typed
 * `structuredContent` (the tool declares an output schema) and falls back to the serialized text block.
 */
function readClarifyResult(
  result: Awaited<ReturnType<Client["callTool"]>>
): ClarifyStructuredResult {
  const structured = result.structuredContent as ClarifyStructuredResult | undefined;
  if (structured && typeof structured === "object") {
    return structured;
  }
  const content = Array.isArray(result.content) ? result.content : [];
  for (const block of content) {
    if (block.type === "text" && typeof block.text === "string") {
      return JSON.parse(block.text) as ClarifyStructuredResult;
    }
  }
  throw new Error("clarify callTool result carried no structured answer");
}

test.use({
  runtimeOptions: {
    seed: {
      mockAgents: [
        {
          fixturePath: repoFixture("tool_approval_grants_fixture.json"),
          fixtureAgent: FIXTURE_AGENT,
          agentName: MOCK_AGENT,
        },
      ],
    },
  },
});

type SessionUI = ReturnType<typeof sessionWindowSelectors>;

interface HeldSession {
  sessionId: string;
  workspaceId: string;
  sessionUI: SessionUI;
  connection: HostedMcpConnection;
}

/**
 * Opens a live session held by the holding turn and connects the hosted MCP client of that session.
 * The caller owns `teardownHostedMcp` for the returned connection.
 */
async function openHeldSession(
  appPage: Page,
  runtime: BrowserRuntime & { paths: RuntimePaths }
): Promise<HeldSession> {
  await completeOnboardingIfPrompted(appPage);
  const workspace = await runtime.resolveWorkspace(runtime.paths.workspaceDir);
  await switchWorkspace(appPage, workspace.id, workspace.name);

  const created = await runtime.requestJSON<SessionEnvelope>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({ agent_name: MOCK_AGENT, workspace: workspace.id }),
  });
  const sessionId = created.session.id;
  const diagnosticsPath = path.join(
    runtime.paths.homeDir,
    "logs",
    "acpmock",
    `${MOCK_AGENT}.jsonl`
  );

  await appPage.goto(runtime.url(`/agents/${MOCK_AGENT}/sessions/${sessionId}`), {
    waitUntil: "domcontentloaded",
  });
  const sessionWin = sessionWindow(appPage, sessionId);
  const sessionUI = sessionWindowSelectors(sessionWin, appPage);
  // Keep the session live: the holding turn reports readiness then blocks until cancelled.
  await expect(sessionWin).toBeVisible({ timeout: 20_000 });
  await sessionUI.composerTextarea.fill("hold native approval");
  await sessionUI.composerTextarea.press("Enter");
  await expect(appPage.getByText("native approval ready")).toBeVisible({ timeout: 20_000 });
  await expect(sessionUI.composerStopButton).toBeVisible({ timeout: 20_000 });

  // The first prompt binds the accepted logical session and starts ACP. Connect promptly after
  // that bind so the hosted MCP server exists and its single-use nonce is still valid.
  const descriptor = await readHostedMcpDescriptor(diagnosticsPath);
  const connection = await connectHostedMcpClient(descriptor);
  return { sessionId, workspaceId: workspace.id, sessionUI, connection };
}

function waitForAnswer(appPage: Page, sessionId: string) {
  return appPage.waitForResponse(
    response =>
      response.request().method() === "POST" &&
      response.url().includes(`/sessions/${encodeURIComponent(sessionId)}/clarifications/`) &&
      response.url().endsWith("/answer")
  );
}

/** Daemon truth: the live pending projection is empty, then the holding turn stops. */
async function settleHeldSession(
  appPage: Page,
  runtime: BrowserRuntime,
  held: HeldSession
): Promise<void> {
  const pending = await runtime.requestJSON<ClarificationsList>(
    clarificationsPath(held.workspaceId, held.sessionId)
  );
  expect(pending.clarifications).toEqual([]);

  // Cancel the blocked holding turn via the public stop control, then wait for an operable state.
  const sessionBase = `/api/workspaces/${encodeURIComponent(
    held.workspaceId
  )}/sessions/${encodeURIComponent(held.sessionId)}`;
  const stopResponse = appPage.waitForResponse(
    response =>
      response.request().method() === "POST" &&
      (new URL(response.url()).pathname === `${sessionBase}/prompt/cancel` ||
        new URL(response.url()).pathname === `${sessionBase}/stop`)
  );
  await expect(held.sessionUI.stopButton).toBeVisible();
  await held.sessionUI.stopButton.click();
  expect((await stopResponse).ok()).toBe(true);
  await held.sessionUI.sessionRowActions(held.sessionId).click();
  await expect(held.sessionUI.sessionRowMenuItem("clear", held.sessionId)).not.toHaveAttribute(
    "aria-disabled",
    "true",
    { timeout: 60_000 }
  );
}

test("operator answers a running clarification and unblocks the hosted-MCP call", async ({
  appPage,
  runtime,
}) => {
  assertLaunchRuntime(runtime);
  const clarifyUI = sessionClarifySelectors(appPage);
  let held: HeldSession | null = null;
  let toolCall: ReturnType<Client["callTool"]> | undefined;
  try {
    held = await openHeldSession(appPage, runtime);
    const { sessionId, sessionUI } = held;

    // Ask one bounded question through the hosted MCP client. Read-only: no permission prompt opens;
    // the call blocks until the operator answers in the browser.
    const pendingCall = held.connection.client.callTool({
      name: CLARIFY_TOOL,
      arguments: { question: CLARIFY_QUESTION, choices: CLARIFY_CHOICES },
      _meta: { toolCallId: "e2e-clarify-1" },
    });
    toolCall = pendingCall;

    // The clarify SSE event wakes the live pending query and the question card renders.
    await expect(clarifyUI.card).toBeVisible({ timeout: 30_000 });
    // innerText follows the rendered layout, so each line break must survive as its own line.
    await expect
      .poll(async () => (await clarifyUI.question.innerText()).split("\n"))
      .toEqual(CLARIFY_LINES);
    await expect(clarifyUI.choice(CHOSEN_INDEX)).toBeVisible();
    await expect(sessionUI.permissionPrompt).toBeHidden();

    // A choice is a local draft: nothing reaches the daemon before the explicit send.
    await clarifyUI.choice(CHOSEN_INDEX).click();
    await expect(clarifyUI.choice(CHOSEN_INDEX)).toHaveAttribute("aria-pressed", "true");
    const answerPromise = waitForAnswer(appPage, sessionId);
    await clarifyUI.submit.click();
    expect((await answerPromise).ok()).toBe(true);
    await expect(clarifyUI.card).toBeHidden();

    // Terminal SSE evidence: the resolved event renders a durable receipt whose details carry the
    // selected label and the question, proving the timeline reflects broker truth.
    await expect(clarifyUI.receipt).toBeVisible({ timeout: 20_000 });
    expect(await clarifyUI.receipt.getAttribute("data-status")).toBe("resolved");
    await expect(clarifyUI.receipt).toContainText("Answer sent");
    await clarifyUI.receiptToggle.click();
    await expect(clarifyUI.receiptAnswer).toHaveText(CLARIFY_CHOICES[CHOSEN_INDEX]!);
    expect((await clarifyUI.receiptDetails.locator("dt").innerText()).split("\n")).toEqual(
      CLARIFY_LINES
    );

    // The original callTool promise resolves with the exact frozen structured answer.
    const callResult = await pendingCall;
    expect(callResult.isError).toBeFalsy();
    expect(readClarifyResult(callResult)).toMatchObject({
      choice: CHOSEN_INDEX,
      text: "",
      fallback: false,
    });

    await settleHeldSession(appPage, runtime, held);
  } finally {
    await teardownHostedMcp(held?.connection ?? null, toolCall);
  }
});

const QUESTIONNAIRE = [
  {
    question: "Which format should be the default?",
    description: "Choose the file type people get when they select Export.",
    choices: ["Markdown", "PDF"],
    choice_descriptions: ["Easy to paste into a pull request.", "Keeps the layout intact."],
    recommended: 0,
  },
  {
    question: "What should the note say?",
    description: "Anyone who opens the exported file will see this text.",
  },
  {
    question: "Should we remember these choices?",
    choices: ["For this project", "Use once"],
    choices_only: true,
  },
];

test("operator answers a questionnaire across the dock and the Questions panel in one send", async ({
  appPage,
  runtime,
}) => {
  assertLaunchRuntime(runtime);
  const clarifyUI = sessionClarifySelectors(appPage);
  let held: HeldSession | null = null;
  let toolCall: ReturnType<Client["callTool"]> | undefined;
  try {
    held = await openHeldSession(appPage, runtime);
    const { sessionId } = held;

    const pendingCall = held.connection.client.callTool({
      name: CLARIFY_TOOL,
      arguments: { questions: QUESTIONNAIRE },
      _meta: { toolCallId: "e2e-clarify-batch" },
    });
    toolCall = pendingCall;

    await expect(clarifyUI.card).toBeVisible({ timeout: 30_000 });
    await expect(clarifyUI.progress).toHaveText("1 of 3");
    await expect(clarifyUI.card).toContainText("Waiting for you");
    await expect(appPage.getByTestId("session-working-row")).toBeHidden();
    await expect(appPage.getByLabel("Session totals")).toContainText("1 needs you");
    await expect(appPage.getByLabel("Session running", { exact: true })).toHaveCount(0);
    await expect(clarifyUI.card).toContainText("Recommended");
    await expect(clarifyUI.card).toContainText("Easy to paste into a pull request.");
    await clarifyUI.choice(1).click();
    await clarifyUI.submit.click();
    await expect(clarifyUI.progress).toHaveText("2 of 3");

    // One click opens every question in the right panel with the same drafts.
    await clarifyUI.openPanel.click();
    await expect(clarifyUI.panelSlot).toBeVisible();
    await expect(clarifyUI.card).toBeHidden();
    await expect(clarifyUI.panelProgress).toHaveText("1 of 3 answered");
    await clarifyUI.panelSlot
      .getByRole("textbox", { name: "What should the note say?" })
      .fill("Check the decisions before sharing.");
    await clarifyUI.panelRows.nth(2).getByRole("button").first().click();
    await clarifyUI.choice(0).click();
    await expect(clarifyUI.panelProgress).toHaveText("3 of 3 answered");

    // Nothing was sent yet: the explicit send delivers every answer at once.
    const pending = await runtime.requestJSON<ClarificationsList>(
      clarificationsPath(held.workspaceId, sessionId)
    );
    expect(pending.clarifications).toHaveLength(1);
    const answerPromise = waitForAnswer(appPage, sessionId);
    await clarifyUI.panelSlot.getByRole("button", { name: /Send answers/ }).click();
    expect((await answerPromise).ok()).toBe(true);
    await expect(clarifyUI.panelSlot).toBeHidden();

    await expect(clarifyUI.receipt).toBeVisible({ timeout: 20_000 });
    await expect(clarifyUI.receipt).toContainText("3 answers sent");
    await clarifyUI.receiptToggle.click();
    await expect(clarifyUI.receiptAnswer).toHaveText([
      "PDF",
      "Check the decisions before sharing.",
      "For this project",
    ]);

    const result = readClarifyResult(await pendingCall);
    expect(result.answers?.map(answer => answer.choice ?? null)).toEqual([1, null, 0]);
    expect(result.answers?.[1]?.text).toBe("Check the decisions before sharing.");

    await settleHeldSession(appPage, runtime, held);
  } finally {
    await teardownHostedMcp(held?.connection ?? null, toolCall);
  }
});

test("operator cancels a questionnaire with drafts after confirming and nothing is sent", async ({
  appPage,
  runtime,
}) => {
  assertLaunchRuntime(runtime);
  const clarifyUI = sessionClarifySelectors(appPage);
  let held: HeldSession | null = null;
  let toolCall: ReturnType<Client["callTool"]> | undefined;
  try {
    held = await openHeldSession(appPage, runtime);

    const pendingCall = held.connection.client.callTool({
      name: CLARIFY_TOOL,
      arguments: { questions: QUESTIONNAIRE },
      _meta: { toolCallId: "e2e-clarify-cancel" },
    });
    toolCall = pendingCall;

    await expect(clarifyUI.card).toBeVisible({ timeout: 30_000 });
    await clarifyUI.choice(0).click();
    await clarifyUI.cancel.click();
    const dialog = appPage.getByRole("dialog");
    await expect(dialog).toContainText("Your draft answer will be discarded.");
    await dialog.getByRole("button", { name: "Keep answering" }).click();
    await expect(clarifyUI.choice(0)).toHaveAttribute("aria-pressed", "true");

    await clarifyUI.cancel.click();
    const answerPromise = waitForAnswer(appPage, held.sessionId);
    await dialog.getByRole("button", { name: "Cancel questions" }).click();
    const response = await answerPromise;
    expect(response.ok()).toBe(true);
    expect(response.request().postDataJSON()).toEqual({ cancel: true });
    await expect(clarifyUI.card).toBeHidden();

    await expect(clarifyUI.receipt).toBeVisible({ timeout: 20_000 });
    expect(await clarifyUI.receipt.getAttribute("data-status")).toBe("canceled");
    await expect(clarifyUI.receipt).toContainText("Questions canceled");
    await expect(clarifyUI.receipt).toContainText("Nothing sent");

    const result = readClarifyResult(await pendingCall);
    expect(result.canceled).toBe(true);
    expect(result.answers ?? []).toEqual([]);

    await settleHeldSession(appPage, runtime, held);
  } finally {
    await teardownHostedMcp(held?.connection ?? null, toolCall);
  }
});

test("an optional question leaves working visible and can be dismissed without an answer", async ({
  appPage,
  runtime,
}) => {
  assertLaunchRuntime(runtime);
  const clarifyUI = sessionClarifySelectors(appPage);
  let held: HeldSession | null = null;
  let toolCall: ReturnType<Client["callTool"]> | undefined;
  try {
    held = await openHeldSession(appPage, runtime);
    toolCall = held.connection.client.callTool({
      name: CLARIFY_TOOL,
      arguments: { mode: "nonblocking", questions: QUESTIONNAIRE },
      _meta: { toolCallId: "e2e-clarify-optional" },
    });
    const result = readClarifyResult(await toolCall);
    expect(result.pending).toBe(true);
    expect(result.pending_request_id).toBeTruthy();
    await expect(clarifyUI.card).toContainText("Optional");
    await expect(appPage.getByTestId("session-working-row")).toBeVisible();
    const answer = waitForAnswer(appPage, held.sessionId);
    await clarifyUI.cancel.click();
    expect((await answer).request().postDataJSON()).toEqual({ cancel: true });
    await expect(clarifyUI.card).toBeHidden();
    await expect(clarifyUI.receipt).toHaveAttribute("data-status", "canceled");
    await expect(appPage.getByTestId("session-working-row")).toBeVisible();
    await settleHeldSession(appPage, runtime, held);
  } finally {
    await teardownHostedMcp(held?.connection ?? null, toolCall);
  }
});
