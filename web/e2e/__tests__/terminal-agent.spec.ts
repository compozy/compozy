// Suite: integrated terminal agent collaboration journeys.
// Invariant: agent terminal actions remain approval-gated, profile-bound, and
// observable through the same shared browser surface a human can use concurrently.
// Owning layer: hosted native tools + browser Terminal app. Canonical suite: this file.
import { chmod, writeFile } from "node:fs/promises";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

import type { Client } from "@modelcontextprotocol/sdk/client/index.js";
import type { Locator, Page } from "@playwright/test";

import {
  connectHostedMcpClient,
  readHostedMcpDescriptor,
  teardownHostedMcp,
  type HostedMcpConnection,
} from "../fixtures/hosted-mcp";
import {
  closeAppWindow,
  ensureAppWindow,
  focusWindowThroughPalette,
  sessionWindow,
  windowPane,
} from "../fixtures/os-navigation";
import { restartRuntime } from "../fixtures/os-shell-wm";
import type { BrowserRuntime, RuntimePaths } from "../fixtures/runtime";
import { profilesOperatorSelectors, sessionWindowSelectors } from "../fixtures/selectors";
import { openTerminalJournal } from "../fixtures/terminal-window";
import { expect, test } from "../fixtures/test";
import { completeOnboardingIfPrompted, ensureProjectWorkspace } from "../fixtures/workspace";

const MOCK_AGENT = "mock-integrated-terminal";
const FIXTURE_AGENT = "integrated-terminal";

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
    throw new Error("Terminal agent E2E requires a launch-mode runtime with paths.");
  }
}

interface SessionEnvelope {
  session: { id: string; agent_name: string; workspace_id: string };
}

interface TerminalToolResult {
  terminal_id: string;
  still_running?: boolean;
  exit_code?: number | null;
  outcome?: "answered" | "rejected" | "superseded" | "expired";
  redacted?: boolean;
  length?: number;
}

interface AgentHarness {
  client: Client;
  connection: HostedMcpConnection;
  sessionId: string;
  sessionUrl: string;
  sessionUI: ReturnType<typeof sessionWindowSelectors>;
  sessionWin: Locator;
  workspace: { id: string; name: string };
}

function readToolResult<T>(result: Awaited<ReturnType<Client["callTool"]>>): T {
  const structured = result.structuredContent;
  if (structured && typeof structured === "object") return structured as T;
  for (const block of Array.isArray(result.content) ? result.content : []) {
    if (block.type === "text" && typeof block.text === "string") {
      try {
        return JSON.parse(block.text) as T;
      } catch (error) {
        throw new Error(`Terminal tool call returned non-JSON text: ${block.text}`, {
          cause: error,
        });
      }
    }
  }
  throw new Error("Terminal tool call returned no structured content.");
}

async function startAgentHarness(appPage: Page, runtime: BrowserRuntime): Promise<AgentHarness> {
  assertLaunchRuntime(runtime);
  await completeOnboardingIfPrompted(appPage);
  await ensureProjectWorkspace(appPage, runtime);
  const workspace = await runtime.resolveWorkspace(runtime.paths.workspaceDir);
  const created = await runtime.requestJSON<SessionEnvelope>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({ agent_name: MOCK_AGENT, workspace: workspace.id }),
  });
  const sessionId = created.session.id;
  const sessionUrl = runtime.url(`/agents/${MOCK_AGENT}/sessions/${sessionId}`);
  await appPage.goto(sessionUrl, {
    waitUntil: "domcontentloaded",
  });
  const sessionWin = sessionWindow(appPage, sessionId);
  const sessionUI = sessionWindowSelectors(sessionWin, appPage);
  await expect(sessionWin).toBeVisible({ timeout: 20_000 });
  await sessionUI.composerTextarea.fill("hold native approval");
  await sessionUI.composerTextarea.press("Enter");
  await expect(appPage.getByText("native approval ready")).toBeVisible({ timeout: 20_000 });
  await sessionUI.expectStopAvailable(true, { timeout: 20_000 });
  const descriptor = await readHostedMcpDescriptor(
    path.join(runtime.paths.homeDir, "logs", "acpmock", `${MOCK_AGENT}.jsonl`)
  );
  const connection = await connectHostedMcpClient(descriptor);
  return {
    client: connection.client,
    connection,
    sessionId,
    sessionUrl,
    sessionUI,
    sessionWin,
    workspace,
  };
}

async function approveOnce(harness: AgentHarness, appPage: Page): Promise<void> {
  if (!(await harness.sessionWin.isVisible())) {
    await appPage.goto(harness.sessionUrl, { waitUntil: "domcontentloaded" });
  }
  await focusWindowThroughPalette(appPage, harness.sessionWin);
  await expect(harness.sessionUI.permissionPrompt).toBeVisible({ timeout: 30_000 });
  await harness.sessionUI.permissionAllowOnce.click();
  await expect(harness.sessionUI.permissionPrompt).toBeHidden();
}

/** The operator lets this agent type into every terminal of the workspace, for example from Settings. */
async function allowTerminalInput(harness: AgentHarness, runtime: BrowserRuntime): Promise<void> {
  if (!runtime.requestOperatorJSON) {
    throw new Error("this runtime does not accept operator requests");
  }
  await runtime.requestOperatorJSON(
    `/api/tool-approval-grants?workspace_id=${encodeURIComponent(harness.workspace.id)}`,
    {
      method: "PUT",
      body: JSON.stringify({
        tool_id: "compozy__terminal_write",
        decision: "allow",
        scope: "agent",
        agent_name: MOCK_AGENT,
      }),
    }
  );
}

async function stopHoldingTurn(harness: AgentHarness, appPage: Page): Promise<void> {
  const sessionBase = `/api/workspaces/${encodeURIComponent(
    harness.workspace.id
  )}/sessions/${encodeURIComponent(harness.sessionId)}`;
  const stopped = appPage.waitForResponse(
    response =>
      response.request().method() === "POST" &&
      (new URL(response.url()).pathname === `${sessionBase}/prompt/cancel` ||
        new URL(response.url()).pathname === `${sessionBase}/stop`)
  );
  await harness.sessionUI.stopSession();
  // The background process scan may already count the agent's terminal shell, which turns
  // Stop into a confirm dialog. Keep the shell: the test still reads that terminal afterwards.
  const keepProcesses = appPage.getByTestId("stop-session-keep-processes");
  const settled = await Promise.race([
    stopped.then(() => "stopped" as const),
    keepProcesses.waitFor({ state: "visible" }).then(
      () => "dialog" as const,
      () => "no-dialog" as const
    ),
  ]);
  if (settled === "dialog") {
    await keepProcesses.click();
  }
  expect((await stopped).ok()).toBe(true);
  await harness.sessionUI.sessionRowActions(harness.sessionId).click();
  await expect(
    harness.sessionUI.sessionRowMenuItem("clear", harness.sessionId)
  ).not.toHaveAttribute("aria-disabled", "true", { timeout: 60_000 });
  await appPage.keyboard.press("Escape");
}

async function selectTerminalOutput(page: Page, window: Locator): Promise<void> {
  const firstRow = window
    .locator(".xterm-accessibility-tree > div", { hasText: "quote-alpha" })
    .first();
  const secondRow = window
    .locator(".xterm-accessibility-tree > div", { hasText: "quote-beta" })
    .first();
  await expect(firstRow).toBeVisible();
  await expect(secondRow).toBeVisible();
  const firstBox = await firstRow.boundingBox();
  const secondBox = await secondRow.boundingBox();
  if (!firstBox || !secondBox) throw new Error("Terminal quote rows have no layout boxes.");
  await page.mouse.move(firstBox.x + 1, firstBox.y + firstBox.height / 2);
  await page.mouse.down();
  await page.mouse.move(secondBox.x + secondBox.width - 1, secondBox.y + secondBox.height / 2, {
    steps: 8,
  });
  await page.mouse.up();
}

async function interactiveTerminalLog(window: Locator): Promise<Locator> {
  const log = window.locator('[role="log"]:visible').last();
  await expect(log).toHaveAttribute("data-readonly", "false", { timeout: 20_000 });
  return log;
}

async function ensureTerminalWindow(page: Page): Promise<Locator> {
  const terminalWindow = await ensureAppWindow(page, "Terminal", "terminal");
  await focusWindowThroughPalette(page, terminalWindow);
  return terminalWindow;
}

/**
 * The window hosting one terminal, keyed by the authority's `instance_key`.
 * Once explicitly opened, terminals have distinct windows; an app-wide
 * locator is ambiguous when more than one is open.
 */
function terminalWindowFor(page: Page, terminalId: string): Locator {
  return page.locator(
    `[data-slot="os-window-surface"][data-app="terminal"][data-instance-key="${terminalId}"]`
  );
}

async function openAgentTerminal(
  harness: AgentHarness,
  title: string,
  extra: Record<string, unknown> = {}
): Promise<string> {
  const pending = harness.client.callTool({
    name: "compozy__terminal_open",
    arguments: { title, ...extra },
    _meta: { toolCallId: `e2e-open-${title}` },
  });
  await approveOnce(harness, harness.sessionWin.page());
  const result = await pending;
  expect(result.isError).toBeFalsy();
  return readToolResult<TerminalToolResult>(result).terminal_id;
}

async function terminalScreen(
  runtime: BrowserRuntime,
  workspaceId: string,
  terminalId: string,
  profile = "default"
) {
  return await runtime.requestJSON<{ content: string }>(
    `/api/workspaces/${encodeURIComponent(workspaceId)}/terminals/${encodeURIComponent(
      terminalId
    )}/read?view=screen&profile=${encodeURIComponent(profile)}`
  );
}

test.use({
  runtimeOptions: {
    seed: {
      mockAgents: [
        {
          fixturePath: repoFixture("integrated_terminal_fixture.json"),
          fixtureAgent: FIXTURE_AGENT,
          agentName: MOCK_AGENT,
        },
      ],
    },
  },
});

test("E2E-003: deliberate agent exec stays discoverable from approval through journal", async ({
  appPage,
  runtime,
}) => {
  const harness = await startAgentHarness(appPage, runtime);
  let activeCall: ReturnType<Client["callTool"]> | undefined;
  try {
    const command = "printf 'agent-live-1\\n'; IFS= read -r line; printf 'agent-live-2\\n'";
    const pending = harness.client.callTool({
      name: "compozy__terminal_exec",
      arguments: {
        command: "/bin/sh",
        args: ["-c", command],
        visible: true,
        yield_ms: 250,
      },
      _meta: { toolCallId: "e2e-terminal-deliberate-exec" },
    });
    activeCall = pending;
    await expect(harness.sessionUI.permissionPrompt).toBeVisible({ timeout: 30_000 });
    const exactApproval = String.raw`/bin/sh -c 'printf '\''agent-live-1\n'\''; IFS= read -r line; printf '\''agent-live-2\n'\'''`;
    await expect(harness.sessionWin.getByTestId("terminal-approval-command")).toHaveText(
      `$ ${exactApproval}`
    );

    await closeAppWindow(appPage, harness.sessionWin);
    const terminalLauncher = appPage.locator('[data-slot="os-dock-item"][data-app="terminal"]');
    await expect(terminalLauncher.locator('[data-slot="os-dock-badge"]')).toHaveText("1", {
      timeout: 20_000,
    });
    // approveOnce restores the exact session URL once its tab is gone.
    await approveOnce(harness, appPage);

    const callResult = await pending;
    activeCall = undefined;
    expect(callResult.isError).toBeFalsy();
    const execution = readToolResult<TerminalToolResult & { command_id: string }>(callResult);
    expect(execution).toMatchObject({ still_running: true });
    const terminalId = execution.terminal_id;

    // Agent execution stays outside the desktop until the operator opens it.
    // Observe live output first so the absence check runs after the terminal
    // produced work, not merely before it started.
    await expect
      .poll(async () => (await terminalScreen(runtime, harness.workspace.id, terminalId)).content)
      .toContain("agent-live-1");
    const materialized = appPage.locator('[data-slot="os-window-surface"][data-app="terminal"]');
    await expect(materialized).toHaveCount(0);
    await expect(windowPane(harness.sessionWin)).toHaveAttribute("data-focused", "");

    await ensureProjectWorkspace(appPage, runtime);
    // Explicit opening must restore this exact catalog entry.
    await appPage.goto(runtime.url(`/terminal/${encodeURIComponent(terminalId)}`), {
      waitUntil: "domcontentloaded",
    });
    const terminalWindow = terminalWindowFor(appPage, terminalId);
    await expect(terminalWindow.getByTestId(`terminal-pane-${terminalId}`)).toBeVisible({
      timeout: 20_000,
    });
    // Explicit opening materializes exactly one window for this terminal identity.
    await expect(terminalWindow).toHaveCount(1);
    // Keep the process live until its exact window and output have been observed.
    await allowTerminalInput(harness, runtime);
    const released = await harness.client.callTool({
      name: "compozy__terminal_write",
      arguments: { terminal_id: terminalId, data: "continue\n" },
      _meta: { toolCallId: "e2e-terminal-deliberate-release" },
    });
    expect(released.isError).toBeFalsy();
    const completed = await harness.client.callTool({
      name: "compozy__terminal_wait",
      arguments: { terminal_id: terminalId, until: "exit", timeout_ms: 20_000 },
    });
    expect(completed.isError).toBeFalsy();
    const completion = readToolResult<{ reason: string; exit_code: number; screen: string }>(
      completed
    );
    expect(completion).toMatchObject({ reason: "exit", exit_code: 0 });
    expect(completion.screen).toContain("agent-live-1");
    expect(completion.screen).toContain("agent-live-2");
    // Agent exit retires its desktop window; retained output and journal stay readable.
    await expect(terminalWindowFor(appPage, terminalId)).toHaveCount(0, { timeout: 20_000 });

    const journalEntry = async () => {
      const journal = await runtime.requestJSON<{
        entries: Array<{ approval: string; command_id: string; terminal_id: string | null }>;
      }>(
        `/api/workspaces/${encodeURIComponent(
          harness.workspace.id
        )}/terminals/journal?profile=default`
      );
      return journal.entries.find(entry => entry.command_id === execution.command_id);
    };
    await expect.poll(journalEntry).toMatchObject({
      approval: "approved_once",
      terminal_id: terminalId,
    });
    const row = await journalEntry();
    if (!row) throw new Error("Approved terminal exec was absent from the journal.");
    const journalWindow = await ensureAppWindow(appPage, "Terminal", "terminal");
    await openTerminalJournal(journalWindow);
    await expect(journalWindow.getByTestId(`terminal-journal-row-${row.command_id}`)).toBeVisible();
  } finally {
    await teardownHostedMcp(harness.connection, activeCall);
  }
});

test("E2E-004: two browser contexts write to one agent terminal concurrently", async ({
  appPage,
  browser,
  runtime,
}) => {
  test.setTimeout(90_000);
  const harness = await startAgentHarness(appPage, runtime);
  const secondContext = await browser.newContext();
  try {
    const terminalId = await openAgentTerminal(harness, "agent-watch-control");
    await ensureProjectWorkspace(appPage, runtime);
    await appPage.goto(runtime.url(`/terminal/${encodeURIComponent(terminalId)}`), {
      waitUntil: "domcontentloaded",
    });
    const firstWindow = appPage.locator(
      '[data-slot="os-window-surface"][data-app="terminal"][data-shown]'
    );
    const firstGrid = firstWindow.getByRole("log", { name: "agent-watch-control" });
    await expect(firstGrid).toHaveAttribute("data-readonly", "false");
    await firstGrid.click();
    await appPage.keyboard.type("printf 'first-shared-writer\\n'");
    await appPage.keyboard.press("Enter");

    const secondPage = await secondContext.newPage();
    await secondPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
    await ensureProjectWorkspace(secondPage, runtime);
    await secondPage.goto(runtime.url(`/terminal/${encodeURIComponent(terminalId)}`), {
      waitUntil: "domcontentloaded",
    });
    const secondWindow = secondPage.locator(
      '[data-slot="os-window-surface"][data-app="terminal"][data-shown]'
    );
    await expect(firstWindow.getByTestId("terminal-viewers")).toContainText("2");
    const secondGrid = secondWindow.getByRole("log", { name: "agent-watch-control" });
    await expect(secondGrid).toHaveAttribute("data-readonly", "false");
    await secondGrid.click();
    await secondPage.keyboard.type("printf 'second-shared-writer\\n'");
    await secondPage.keyboard.press("Enter");
    await expect
      .poll(async () => (await terminalScreen(runtime, harness.workspace.id, terminalId)).content)
      .toContain("first-shared-writer");
    await expect
      .poll(async () => (await terminalScreen(runtime, harness.workspace.id, terminalId)).content)
      .toContain("second-shared-writer");
  } finally {
    await secondContext.close();
    await teardownHostedMcp(harness.connection, undefined);
  }
});

test("E2E-005: hidden input is delivered by length and can be rejected cleanly", async ({
  appPage,
  runtime,
}) => {
  const harness = await startAgentHarness(appPage, runtime);
  assertLaunchRuntime(runtime);
  let activeCall: ReturnType<Client["callTool"]> | undefined;
  try {
    const promptShell = path.join(runtime.paths.workspaceDir, ".terminal-e2e-hidden-input.sh");
    await writeFile(
      promptShell,
      [
        "#!/bin/sh",
        "stty -echo",
        "printf 'Password:'",
        "IFS= read -r secret",
        "stty echo",
        "printf '\\n<redacted:%s>\\nagent-continued\\n' \"${#secret}\"",
        "exec /bin/sh",
        "",
      ].join("\n"),
      { mode: 0o700 }
    );
    await chmod(promptShell, 0o700);
    const terminalId = await openAgentTerminal(harness, "hidden-input", { shell: promptShell });
    await ensureProjectWorkspace(appPage, runtime);
    await appPage.goto(runtime.url(`/terminal/${encodeURIComponent(terminalId)}`), {
      waitUntil: "domcontentloaded",
    });
    let terminalWindow = appPage.locator(
      '[data-slot="os-window-surface"][data-app="terminal"][data-shown]'
    );
    await expect(terminalWindow.getByTestId(`terminal-pane-${terminalId}`)).toBeVisible({
      timeout: 20_000,
    });

    const pending = harness.client.callTool({
      name: "compozy__terminal_request_input",
      arguments: {
        terminal_id: terminalId,
        reason: "sudo password",
        prompt_excerpt: "Password:",
        redact: true,
      },
      _meta: { toolCallId: "e2e-terminal-hidden-input" },
    });
    activeCall = pending;
    await approveOnce(harness, appPage);
    terminalWindow = await ensureTerminalWindow(appPage);
    const card = terminalWindow.locator('[data-testid^="terminal-input-request-"]').first();
    await expect(card).toBeVisible({ timeout: 20_000 });
    await expect(card).toContainText("Password:");
    const field = card.locator('input[type="password"]');
    await expect(field).toBeVisible();
    const secret = "s3cret-value";
    await field.fill(secret);
    expect(await field.evaluate(node => node.outerHTML)).not.toContain(secret);
    await expect(appPage.getByText(secret, { exact: true })).toHaveCount(0);
    await card.getByRole("button", { name: "Send" }).click();
    const answered = readToolResult<TerminalToolResult>(await pending);
    activeCall = undefined;
    expect(answered).toMatchObject({ outcome: "answered", redacted: true, length: secret.length });
    await expect
      .poll(async () => (await terminalScreen(runtime, harness.workspace.id, terminalId)).content)
      .toContain(`<redacted:${secret.length}>`);
    expect((await terminalScreen(runtime, harness.workspace.id, terminalId)).content).not.toContain(
      secret
    );

    const rejectedCall = harness.client.callTool({
      name: "compozy__terminal_request_input",
      arguments: {
        terminal_id: terminalId,
        reason: "confirmation",
        prompt_excerpt: "Continue?",
        redact: false,
      },
      _meta: { toolCallId: "e2e-terminal-reject-input" },
    });
    activeCall = rejectedCall;
    await approveOnce(harness, appPage);
    terminalWindow = await ensureTerminalWindow(appPage);
    const rejectCard = terminalWindow.locator('[data-testid^="terminal-input-request-"]').first();
    await expect(rejectCard).toContainText("Continue?");
    await rejectCard.getByRole("button", { name: "Decline" }).click();
    expect(readToolResult<TerminalToolResult>(await rejectedCall)).toMatchObject({
      outcome: "rejected",
    });
    activeCall = undefined;
  } finally {
    await teardownHostedMcp(harness.connection, activeCall);
  }
});

test("E2E-021: a password prompt is answered in the conversation and its terminal opens beside it", async ({
  appPage,
  runtime,
}) => {
  const harness = await startAgentHarness(appPage, runtime);
  let activeCall: ReturnType<Client["callTool"]> | undefined;
  try {
    const script = [
      "stty -echo",
      "printf 'Password:'",
      "IFS= read -r secret",
      "stty echo",
      "printf '\\n<redacted:%s>\\n' \"${#secret}\"",
      "IFS= read -r line",
    ].join("; ");
    const pending = harness.client.callTool({
      name: "compozy__terminal_exec",
      arguments: { command: "/bin/sh", args: ["-c", script], visible: true, yield_ms: 250 },
      _meta: { toolCallId: "e2e-terminal-detected-password" },
    });
    activeCall = pending;
    await approveOnce(harness, appPage);
    const execution = readToolResult<TerminalToolResult>(await pending);
    activeCall = undefined;
    expect(execution).toMatchObject({ still_running: true });
    const terminalId = execution.terminal_id;
    const terminalWindow = terminalWindowFor(appPage, terminalId);

    // The agent asked nothing. The daemon saw a program that reads with the echo off.
    const field = harness.sessionWin.locator('[data-terminal-input-card] input[type="password"]');
    await expect(field).toBeVisible({ timeout: 20_000 });
    await expect(terminalWindow).toHaveCount(0);
    const card = harness.sessionWin.locator("[data-terminal-input-card]");
    await expect(card).toContainText("Password:");
    const secret = "s3cret-value";
    await field.fill(secret);
    await card.getByRole("button", { name: "Send" }).click();
    await expect
      .poll(async () => (await terminalScreen(runtime, harness.workspace.id, terminalId)).content)
      .toContain(`<redacted:${secret.length}>`);
    expect((await terminalScreen(runtime, harness.workspace.id, terminalId)).content).not.toContain(
      secret
    );
    await expect(card).toHaveCount(0);

    // The header button shows the terminal beside the chat, then hides only the view.
    const toggle = harness.sessionWin.getByRole("button", { name: /^Terminal, 1 open/ });
    await toggle.click();
    await expect(terminalWindow.getByTestId(`terminal-pane-${terminalId}`)).toBeVisible({
      timeout: 20_000,
    });
    await expect(harness.sessionWin).toBeVisible();
    await terminalWindow.getByRole("button", { name: "Hide terminal" }).click();
    await expect(terminalWindow).toHaveCount(0);
    await expect(harness.sessionWin).toBeVisible();
    await expect(appPage.getByTestId("terminal-close-dialog")).toBeHidden();
    await toggle.click();
    await expect(terminalWindow.getByTestId(`terminal-pane-${terminalId}`)).toBeVisible();
    await expect(harness.sessionWin).toBeVisible();
    await toggle.click();
    await expect(terminalWindow).toHaveCount(0);
    await expect(toggle).toBeVisible();
  } finally {
    await teardownHostedMcp(harness.connection, activeCall);
  }
});

// Invariant: the operator decides what starts after a restart. A command that an agent marked ends
// when the operator turned the mark off, and it runs again only after a click.
test("E2E-005: a marked command that the operator turned off waits for Run again after a restart", async ({
  appPage,
  runtime,
  browserArtifacts,
}) => {
  test.skip(process.platform === "win32", "This scenario needs a POSIX shell.");
  test.setTimeout(120_000);
  const harness = await startAgentHarness(appPage, runtime);
  let activeCall: ReturnType<Client["callTool"]> | undefined;
  try {
    // Each run prints its own number, so the output of one run cannot pass for the other.
    const script =
      "n=$(($(cat .server-count 2>/dev/null || echo 0) + 1)); echo $n > .server-count; " +
      'echo "server-run-$n"; exec cat';
    activeCall = harness.client.callTool({
      name: "compozy__terminal_exec",
      arguments: {
        command: "/bin/sh",
        args: ["-c", script],
        visible: true,
        restartable: true,
        yield_ms: 250,
      },
      _meta: { toolCallId: "e2e-terminal-marked-server" },
    });
    await approveOnce(harness, appPage);
    const execution = readToolResult<TerminalToolResult>(await activeCall);
    activeCall = undefined;
    expect(execution).toMatchObject({ still_running: true });
    const terminalId = execution.terminal_id;
    const screen = async () =>
      (await terminalScreen(runtime, harness.workspace.id, terminalId)).content;
    await expect.poll(screen).toContain("server-run-1");
    await stopHoldingTurn(harness, appPage);

    const toggle = harness.sessionWin.getByRole("button", { name: /^Terminal, 1 open/ });
    await toggle.click();
    const terminalWindow = terminalWindowFor(appPage, terminalId);
    await expect(terminalWindow.getByTestId(`terminal-pane-${terminalId}`)).toBeVisible({
      timeout: 20_000,
    });
    await expect(terminalWindow.getByTestId("terminal-starts-again")).toHaveCount(1);

    // One terminal: a click shows or hides it, so the list opens from the other button.
    await toggle.click({ button: "right" });
    const list = appPage.getByRole("dialog", { name: "Session terminals" });
    await expect(list).toContainText("Starts again after a restart");
    await list.getByRole("button", { name: /^Options for/ }).click();
    const option = appPage.getByRole("menuitemcheckbox", { name: "Start again after a restart" });
    await expect(option).toBeChecked();
    await option.click();
    await expect(option).not.toBeChecked();
    await expect(list).toContainText("Ends at the next restart");
    await expect(terminalWindow.getByTestId("terminal-starts-again")).toHaveCount(0);
    await browserArtifacts.captureScreenshot("terminal-start-again-off", appPage);

    await restartRuntime(appPage, runtime);

    const ended = terminalWindowFor(appPage, terminalId).getByTestId(
      `terminal-ended-${terminalId}`
    );
    await expect(ended.getByRole("log")).toContainText("server-run-1");
    await expect(ended.getByTestId("terminal-ended-bar")).toContainText("Ended by a restart");
    await browserArtifacts.captureScreenshot("terminal-did-not-start-alone", appPage);
    await ended.getByRole("button", { name: "Run again", exact: true }).click();
    // The ended view goes away when the new run exists. A read before that gets a 404.
    await expect(ended).toHaveCount(0);
    // The second run is the one of this click, so nothing started the command before it.
    await expect.poll(screen).toContain("server-run-2");
  } finally {
    await teardownHostedMcp(harness.connection, activeCall);
  }
});

test("E2E-006: terminal input asks once and an agent grant covers later terminals", async ({
  appPage,
  runtime,
}) => {
  const harness = await startAgentHarness(appPage, runtime);
  let activeCall: ReturnType<Client["callTool"]> | undefined;
  try {
    const firstTerminal = await openAgentTerminal(harness, "shared-input-a");
    // The agent limited to reads may not type a command before the operator allows it.
    activeCall = harness.client.callTool({
      name: "compozy__terminal_write",
      arguments: { terminal_id: firstTerminal, data: "printf 'shared-first\\n'\\n" },
      _meta: { toolCallId: "e2e-terminal-first-write" },
    });
    await approveOnce(harness, appPage);
    const firstWrite = await activeCall;
    activeCall = undefined;
    expect(firstWrite.isError).toBeFalsy();

    await allowTerminalInput(harness, runtime);
    const followUp = await harness.client.callTool({
      name: "compozy__terminal_write",
      arguments: { terminal_id: firstTerminal, data: "printf 'shared-follow-up\\n'\\n" },
      _meta: { toolCallId: "e2e-terminal-follow-up-write" },
    });
    expect(followUp.isError).toBeFalsy();
    await expect(harness.sessionUI.permissionPrompt).toBeHidden();

    const secondTerminal = await openAgentTerminal(harness, "shared-input-b");
    const secondWrite = await harness.client.callTool({
      name: "compozy__terminal_write",
      arguments: { terminal_id: secondTerminal, data: "printf 'shared-second-terminal\\n'\\n" },
      _meta: { toolCallId: "e2e-terminal-second-write" },
    });
    expect(secondWrite.isError).toBeFalsy();
    await expect(harness.sessionUI.permissionPrompt).toBeHidden();
  } finally {
    await teardownHostedMcp(harness.connection, activeCall);
  }
});

test("E2E-008: a two-line terminal selection becomes a sourced conversation quote", async ({
  appPage,
  runtime,
}) => {
  const harness = await startAgentHarness(appPage, runtime);
  assertLaunchRuntime(runtime);
  try {
    const quoteShell = path.join(runtime.paths.workspaceDir, ".terminal-e2e-quote.sh");
    await writeFile(
      quoteShell,
      ["#!/bin/sh", "printf 'quote-alpha\\nquote-beta\\n'", "exec /bin/sh", ""].join("\n"),
      { mode: 0o700 }
    );
    await chmod(quoteShell, 0o700);
    const terminalId = await openAgentTerminal(harness, "quote-source", { shell: quoteShell });
    await stopHoldingTurn(harness, appPage);
    await ensureProjectWorkspace(appPage, runtime);
    // The deep link is the deterministic way to this exact terminal. Id-less
    // adoption is owned by `terminal-window-app.test.tsx`; E2E-020 walks it
    // through the dock, while E2E-003 keeps agent output catalog-only until
    // it is explicitly opened.
    await appPage.goto(runtime.url(`/terminal/${encodeURIComponent(terminalId)}`), {
      waitUntil: "domcontentloaded",
    });
    // The deep link focuses the reconciled window itself; ensure would dock-
    // click a focused window and minimize it.
    const terminalWindow = appPage.locator(
      '[data-slot="os-window-surface"][data-app="terminal"][data-shown]'
    );
    await expect(terminalWindow).toBeVisible({ timeout: 20_000 });
    await expect(terminalWindow.getByTestId(`terminal-pane-${terminalId}`)).toBeVisible({
      timeout: 20_000,
    });
    await expect
      .poll(async () => (await terminalScreen(runtime, harness.workspace.id, terminalId)).content)
      .toContain("quote-beta");

    await selectTerminalOutput(appPage, terminalWindow);
    const actions = terminalWindow.getByTestId("terminal-selection-actions");
    await expect(actions).toBeVisible();
    await actions.getByRole("button", { name: "Send to conversation" }).click();
    await expect(harness.sessionWin).toBeVisible();
    const quoteBlock = harness.sessionWin.getByTestId("terminal-quote-block");
    await expect(quoteBlock).toBeVisible();
    await expect(quoteBlock).toContainText(terminalId);
    await expect(quoteBlock).toContainText(/quote-alpha/u);
    await expect(quoteBlock).toContainText(/quote-beta/u);
    await expect(harness.sessionUI.composerTextarea).toHaveText("");
    await harness.sessionUI.composerSendButton.click();
    await expect(harness.sessionWin).toContainText("I received the sourced terminal excerpt.", {
      timeout: 20_000,
    });

    await closeAppWindow(appPage, harness.sessionWin);
    await expect(harness.sessionWin).toBeHidden();
    await expect(terminalWindow).toBeVisible();
    // Returning from the conversation tab remounts the terminal; select its current output.
    await selectTerminalOutput(appPage, terminalWindow);
    const fallback = terminalWindow.getByTestId("terminal-selection-actions-no-session");
    await expect(fallback.getByRole("button", { name: "Choose a session…" })).toBeVisible();
    await expect(fallback.getByRole("button", { name: "Copy as quoted block" })).toBeVisible();
  } finally {
    await teardownHostedMcp(harness.connection, undefined);
  }
});

test("E2E-020: profile switches isolate terminals and aggregate journal owners", async ({
  appPage,
  runtime,
}) => {
  test.setTimeout(120_000);
  const harness = await startAgentHarness(appPage, runtime);
  let activeCall: ReturnType<Client["callTool"]> | undefined;
  try {
    const executionCall = harness.client.callTool({
      name: "compozy__terminal_exec",
      arguments: {
        command: "/bin/sh",
        args: ["-c", "printf 'profile-default-row\\n'; sleep 1"],
        visible: true,
        yield_ms: 250,
      },
      _meta: { toolCallId: "e2e-profile-default-exec" },
    });
    activeCall = executionCall;
    await approveOnce(harness, appPage);
    const execution = readToolResult<TerminalToolResult>(await executionCall);
    activeCall = undefined;
    expect(execution).toMatchObject({ still_running: true });
    const defaultTerminalId = execution.terminal_id;
    await expect
      .poll(
        async () => (await terminalScreen(runtime, harness.workspace.id, defaultTerminalId)).content
      )
      .toContain("profile-default-row");
    await expect
      .poll(async () => {
        const journal = await runtime.requestJSON<{
          entries: Array<{ terminal_id: string | null }>;
        }>(
          `/api/workspaces/${encodeURIComponent(harness.workspace.id)}/terminals/journal?profile=default`
        );
        return journal.entries.some(entry => entry.terminal_id === defaultTerminalId);
      })
      .toBe(true);

    const inputTerminalId = await openAgentTerminal(harness, "profile-default-input");

    const inputCall = harness.client.callTool({
      name: "compozy__terminal_request_input",
      arguments: {
        terminal_id: inputTerminalId,
        reason: "profile-scoped confirmation",
        prompt_excerpt: "Default profile input:",
        redact: false,
      },
      _meta: { toolCallId: "e2e-profile-default-input" },
    });
    activeCall = inputCall;
    await approveOnce(harness, appPage);

    await ensureProjectWorkspace(appPage, runtime);
    // Agent terminals never materialize windows on their own (#1570). The dock
    // launch lands on the id-less route, which adopts the newest running
    // terminal no window shows: the input terminal opened last. The pending
    // question is pinned right under its grid; the dock badge is the
    // cross-window attention surface.
    const terminalLauncher = appPage.locator('[data-slot="os-dock-item"][data-app="terminal"]');
    await terminalLauncher.click();
    let terminalWindow = terminalWindowFor(appPage, inputTerminalId);
    await expect(terminalWindow.getByTestId(`terminal-pane-${inputTerminalId}`)).toBeVisible({
      timeout: 20_000,
    });
    await expect(terminalWindow.getByTestId("terminal-input-request-stack")).toBeVisible();
    await expect(terminalLauncher.locator('[data-slot="os-dock-badge"]')).toHaveText("1");

    const profiles = profilesOperatorSelectors(appPage);
    await profiles.switcher.click();
    await profiles.switcherCreate.click();
    await profiles.createName.fill("terminal-b");
    const createdProfile = appPage.waitForResponse(
      response => response.request().method() === "POST" && response.url().endsWith("/api/profiles")
    );
    await profiles.createConfirm.click();
    expect((await createdProfile).ok()).toBe(true);
    await expect(profiles.switcher).toHaveAccessibleName("Profile: terminal-b");
    // Profile-b has its own desktop and no terminals: the ensured window
    // resolves straight into a fresh terminal owned by terminal-b — the other
    // profile's terminals are hidden, not closed, and never adopted here.
    terminalWindow = await ensureTerminalWindow(appPage);
    const profileBPane = terminalWindow
      .locator('[data-testid^="terminal-pane-term-"]:visible')
      .first();
    await expect(profileBPane).toBeVisible({ timeout: 20_000 });
    const profileBTerminalId = (await profileBPane.getAttribute("data-testid"))?.replace(
      "terminal-pane-",
      ""
    );
    if (!profileBTerminalId) throw new Error("terminal-b did not expose its terminal id.");
    expect([defaultTerminalId, inputTerminalId]).not.toContain(profileBTerminalId);
    await expect(terminalLauncher.locator('[data-slot="os-dock-badge"]')).toHaveCount(0);
    const profileBLog = await interactiveTerminalLog(terminalWindow);
    await profileBLog.click();
    await appPage.keyboard.type("printf 'profile-terminal-b-row\\n'");
    await appPage.keyboard.press("Enter");
    await expect
      .poll(
        async () =>
          (await terminalScreen(runtime, harness.workspace.id, profileBTerminalId, "terminal-b"))
            .content
      )
      .toContain("profile-terminal-b-row");
    await openTerminalJournal(terminalWindow);
    await expect(terminalWindow.getByTestId("terminal-journal")).toContainText(
      "profile-terminal-b-row"
    );
    await expect(terminalWindow.getByTestId("terminal-journal")).not.toContainText(
      "profile-default-row"
    );

    await profiles.switcher.click();
    await profiles.switcherOption("default").click();
    await expect(profiles.switcher).toHaveAccessibleName("Profile: default");
    // Back on default, its own desktop returns with the original window still
    // showing the input terminal and its pending question.
    terminalWindow = terminalWindowFor(appPage, inputTerminalId);
    await expect(terminalWindow.getByTestId(`terminal-pane-${inputTerminalId}`)).toBeVisible({
      timeout: 20_000,
    });
    await expect(terminalLauncher.locator('[data-slot="os-dock-badge"]')).toHaveText("1");
    expect(
      (await terminalScreen(runtime, harness.workspace.id, defaultTerminalId)).content
    ).toContain("profile-default-row");

    await profiles.switcher.click();
    await profiles.switcherAll.click();
    await expect(profiles.switcher).toHaveAccessibleName("Profile: All profiles");
    // The aggregate lens changes the data, not the desktop: the default
    // profile's windows stay, and any of them journals every owner.
    terminalWindow = terminalWindowFor(appPage, inputTerminalId);
    await openTerminalJournal(terminalWindow);
    const aggregateJournal = terminalWindow.getByTestId("terminal-journal");
    await expect(aggregateJournal).toContainText("profile-default-row");
    await expect(aggregateJournal).toContainText("profile-terminal-b-row");
    const ownerTags = aggregateJournal.getByTestId(/^terminal-journal-owner-/);
    await expect(ownerTags.filter({ hasText: "default" }).first()).toBeVisible();
    await expect(ownerTags.filter({ hasText: "terminal-b" }).first()).toBeVisible();

    await profiles.switcher.click();
    const rememberedDefault = appPage.waitForResponse(
      response =>
        response.request().method() === "PUT" && response.url().endsWith("/api/profiles/selection")
    );
    await profiles.switcherOption("default").click();
    expect((await rememberedDefault).ok()).toBe(true);
    await expect(profiles.switcher).toHaveAccessibleName("Profile: default");
    // The deep link is the way to a specific terminal: it activates the
    // terminal window's tab whatever tab an earlier gesture left active.
    await appPage.goto(runtime.url(`/terminal/${encodeURIComponent(inputTerminalId)}`), {
      waitUntil: "domcontentloaded",
    });
    terminalWindow = terminalWindowFor(appPage, inputTerminalId);
    await expect(terminalWindow.getByTestId(`terminal-pane-${inputTerminalId}`)).toBeVisible({
      timeout: 20_000,
    });
    const inputCard = terminalWindow.locator('[data-testid^="terminal-input-request-"]').first();
    await expect(inputCard).toBeVisible();
    await inputCard.getByRole("button", { name: "Decline" }).click();
    expect(readToolResult<TerminalToolResult>(await inputCall)).toMatchObject({
      outcome: "rejected",
    });
    activeCall = undefined;
  } finally {
    await teardownHostedMcp(harness.connection, activeCall);
  }
});
