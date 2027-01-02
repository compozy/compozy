import { execFile } from "node:child_process";
import { createHash, randomUUID } from "node:crypto";
import { mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { mkdir, mkdtemp, readFile, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

import { maskHashedAssetNames } from "../fixtures/artifacts";
import {
  appWindow,
  openCommandPalette,
  sessionWindow,
  setGlobalScope,
  switchWorkspace,
  windowID,
} from "../fixtures/os-navigation";
import {
  connectHostedMcpClient,
  readHostedMcpDescriptor,
  teardownHostedMcp,
  type HostedMcpConnection,
} from "../fixtures/hosted-mcp";
import {
  startProviderProxyServer,
  type ProviderProxyTestAccount,
} from "../fixtures/provider-proxy-server";
import { requestBrowserRuntimeOperatorJSON } from "../fixtures/scenario-contracts";
import {
  sessionClarifySelectors,
  sessionLifecycleSelectors,
  sessionWindowSelectors,
  settingsOperatorSelectors,
} from "../fixtures/selectors";
import {
  cleanupBrowserSettingsFixtures,
  seedBrowserSettingsFixtures,
  type BrowserRuntime,
  type WorkspacePayload,
} from "../fixtures/runtime";
import { expect, test } from "../fixtures/test";
import { completeOnboardingIfPrompted } from "../fixtures/workspace";

const execFileAsync = promisify(execFile);
const fixtureRoot = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "..",
  "..",
  "..",
  "internal",
  "testutil",
  "acpmock",
  "testdata"
);
const browserHardeningFixture = path.join(fixtureRoot, "browser_session_hardening_fixture.json");
const driverFaultFixture = path.join(fixtureRoot, "driver_fault_fixture.json");
const autoTitleFixture = path.join(fixtureRoot, "auto_title_fixture.json");
const costProvenanceFixture = path.join(fixtureRoot, "cost_provenance_fixture.json");
const toolArtifactFixture = path.join(fixtureRoot, "browser_tool_artifact_fixture.json");
const nativeCompactionFixture = path.join(fixtureRoot, "native_compaction_fixture.json");
const sessionContextFixture = path.join(fixtureRoot, "session_context_fixture.json");
const permissionAgent = "permission-hardening-agent";
const faultAgent = "faulty";
const autoTitleAgent = "auto-title-agent";
const costProvenanceAgent = "cost-provenance-agent";
const toolArtifactAgent = "tool-artifact-agent";
const compactionAgent = "compaction-claude";
const silentContextAgent = "session-context-agent";
const quotaWaitAgent = "quota-wait-claude";
const restartAgent = "restart-claude";
const quotaWaitModel = "claude-sonnet-5";
const compactionHoldPrompt = "hold the turn open";
const costProvenancePrompt = "Summarize the cost provenance run";
const toolArtifactDigest = "c82d7447711d610d6c0d8fd52b8c8ee99f051a81e62f51bf052eaad467fca444";
const toolArtifactTail = "E2E-009 tool artifact tail";
// Public native ToolIDs such as compozy__mcp_auth_status are not credential markers.
const sensitivePattern =
  /compozy_claim_|claim_token["':\s]|(?<!compozy__)mcp[_-]?auth|telegram-bot-token|pkce|oauth|webhook_secret|provider[_-]?credentials?["'\s]*[:=]/i;

interface SessionPayload {
  id: string;
  agent_name: string;
  runtime: {
    effective?: {
      model?: string;
      provider: string;
    } | null;
    status: string;
  };
  state: string;
  workspace_id: string;
  name?: string | null;
  available_commands?: Array<{ name: string }>;
}

interface SessionEnvelope {
  session: SessionPayload;
}

interface SessionListEnvelope {
  sessions: SessionPayload[];
}

interface UsageEnvelope {
  usage?: {
    cost_status?: string;
    cost_source?: string;
    total_cost?: number;
    cost_currency?: string;
  };
}

interface SessionEventEnvelope {
  events: unknown[];
}

interface SessionHistoryEnvelope {
  history: unknown[];
}

interface SessionRepairEnvelope {
  repair: {
    session_id: string;
    issues?: unknown[];
    actions?: unknown[];
  };
}

test.use({
  runtimeOptions: {
    seed: {
      mockAgents: [
        {
          fixturePath: browserHardeningFixture,
          fixtureAgent: permissionAgent,
        },
        {
          fixturePath: driverFaultFixture,
          fixtureAgent: faultAgent,
        },
        {
          fixturePath: autoTitleFixture,
          fixtureAgent: autoTitleAgent,
        },
        {
          fixturePath: toolArtifactFixture,
          fixtureAgent: toolArtifactAgent,
        },
      ],
    },
  },
});

test("E2E-009: cold canonical session navigation loads the transcript and oversized tool results retain their tail", async ({
  page,
  runtime,
}) => {
  await test.step("first document navigation to a canonical session route loads the app shell and transcript", async () => {
    if (!runtime.paths?.homeDir) {
      throw new Error("cold session-route E2E requires launch-mode runtime paths.");
    }

    const workspace = await runtime.resolveWorkspace(runtime.paths.workspaceDir);
    await runtime.requestJSON("/api/onboarding/complete", { method: "POST" });
    const session = await createSession(runtime, permissionAgent, workspace.id);
    const sessionRequestPath = sessionAPIPath(workspace.id, session.id);
    const observedSessionRequests = new Set<string>();

    page.on("request", request => {
      const pathname = new URL(request.url()).pathname;
      if (request.method() === "GET" && pathname === sessionRequestPath) {
        observedSessionRequests.add(pathname);
      }
    });
    await page.addInitScript(
      ({ workspaceId }) => {
        localStorage.setItem(
          "compozy:active-workspace:v4",
          JSON.stringify({
            context: {
              scope: "workspace",
              selectedWorkspaceId: workspaceId,
              worktreeByScope: {},
            },
            version: 0,
          })
        );
      },
      { workspaceId: workspace.id }
    );

    await page.goto(runtime.url(sessionPath(permissionAgent, session.id)), {
      waitUntil: "domcontentloaded",
    });

    const sessionWin = sessionWindow(page, session.id);
    const ui = sessionWindowSelectors(sessionWin, page);
    await expect
      .poll(async () => ({
        osDesktopVisible: await page.getByTestId("os-desktop").isVisible(),
        chatViewVisible: await ui.chatView.isVisible(),
        sessionRequestObserved: observedSessionRequests.has(sessionRequestPath),
      }))
      .toEqual({
        osDesktopVisible: true,
        chatViewVisible: true,
        sessionRequestObserved: true,
      });
  });

  await test.step("E2E-009: operator pages an oversized tool result to its retained tail", async () => {
    const appPage = page;
    const workspace = await prepareSessionRuntime(runtime, appPage);
    await seedToolArtifact(runtime, workspace.root_dir);
    const session = await createSession(runtime, toolArtifactAgent, workspace.id);
    const artifactOffsets: string[] = [];
    appPage.on("response", response => {
      const url = new URL(response.url());
      if (url.pathname.includes("/tool-artifacts/")) {
        artifactOffsets.push(url.searchParams.get("offset") ?? "0");
      }
    });

    await appPage.goto(runtime.url(sessionPath(toolArtifactAgent, session.id)), {
      waitUntil: "domcontentloaded",
    });
    const sessionWin = sessionWindow(appPage, session.id);
    const ui = sessionWindowSelectors(sessionWin, appPage);
    await expect(sessionWin).toBeVisible();
    await ui.composerTextarea.fill("exercise tool artifact recovery");
    await ui.composerTextarea.press("Enter");

    await expect(ui.chatView).toContainText("Retained result is ready for page-back.");
    await sessionWin.getByTestId("turn-fold-row").click();
    await sessionWin.getByRole("button", { name: "Toggle tool call (success)" }).click();
    await expect(ui.chatView).toContainText("E2E-009 bounded retained-result preview");
    await sessionWin.getByRole("button", { name: "Open full result" }).click();
    const loadMore = sessionWin.getByRole("button", { name: "Load more" });
    await expect(loadMore).toBeVisible();
    await loadMore.click();
    await expect(loadMore).toBeEnabled();
    await loadMore.click();

    await expect(loadMore).toBeHidden();
    await expect(sessionWin.getByTestId("full-tool-result")).toContainText(toolArtifactTail);
    await expect(sessionWin.getByText("140,084 of 140,084 bytes")).toBeVisible();
    expect(artifactOffsets).toEqual(["0", "65536", "131072"]);
  });
});

test("operator rejects a permission request, records tool output, and keeps session artifacts private", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const workspace = await prepareSessionRuntime(runtime, appPage);
  const session = await createSession(runtime, permissionAgent, workspace.id);
  const deepLinkLoadingPhases = new Set<string>();
  let sampleDeepLinkLoading = true;
  const deepLinkLoadingSampler = (async () => {
    while (sampleDeepLinkLoading) {
      if (
        await appPage
          .getByTestId("session-route-loading")
          .isVisible()
          .catch(() => false)
      ) {
        deepLinkLoadingPhases.add("route");
      }
      if (
        await appPage
          .getByTestId("thread-transcript-skeleton")
          .isVisible()
          .catch(() => false)
      ) {
        deepLinkLoadingPhases.add("transcript");
      }
      await appPage.waitForTimeout(25).catch(() => {
        sampleDeepLinkLoading = false;
      });
    }
  })();

  await appPage.goto(runtime.url(`/session/${session.id}`), {
    waitUntil: "domcontentloaded",
  });

  const sessionWin = sessionWindow(appPage, session.id);
  const ui = sessionWindowSelectors(sessionWin, appPage);
  await expect(sessionWin).toBeVisible();
  sampleDeepLinkLoading = false;
  await deepLinkLoadingSampler;
  await expect
    .poll(() => new URL(appPage.url()).pathname)
    .toBe(sessionPath(permissionAgent, session.id));
  expect(deepLinkLoadingPhases.size).toBeLessThanOrEqual(1);
  await expect(ui.composerTextarea).toBeEnabled();

  await ui.composerTextarea.fill("exercise permission hardening");
  await ui.composerTextarea.press("Enter");

  await expect(ui.chatView).toContainText("Permission hardening started.");
  await expect(ui.permissionPrompt).toBeVisible();
  await expect(sessionWin.getByTestId("permission-dock-subject")).toHaveText("hardening.txt");

  const approvalResponsePromise = appPage.waitForResponse(
    response =>
      response.request().method() === "POST" &&
      response.url().endsWith(sessionAPIPath(workspace.id, session.id, "/approve"))
  );
  await sessionWin.getByTestId("permission-reject-menu-trigger").click();
  await appPage.getByTestId("permission-reject-always").click();
  expect((await approvalResponsePromise).ok()).toBe(true);

  await expect(ui.permissionPrompt).toBeHidden();
  await expect(ui.viewToggle).toBeVisible();

  const snapshot = await captureSessionSnapshot(runtime, workspace.id, session.id);
  expect(JSON.stringify(snapshot.events)).toContain("tool-hardening-read-1");
  expect(JSON.stringify(snapshot.events)).toContain("hardening read complete");
  expect(JSON.stringify(snapshot.events)).toContain("reject-always");
  expect(JSON.stringify(snapshot.history)).toContain("exercise permission hardening");
  await runtime.artifactCollector.captureJSON("browser_api_snapshots", snapshot);
  await browserArtifacts.captureScreenshot("session-permission-rejected", appPage);
  const manifest = await browserArtifacts.persist(appPage);
  expect(manifest.artifacts).toEqual(
    expect.arrayContaining([
      expect.objectContaining({ kind: "browser_api_snapshots" }),
      expect.objectContaining({ kind: "browser_route_state" }),
      expect.objectContaining({ kind: "browser_screenshots" }),
      expect.objectContaining({ kind: "browser_trace" }),
    ])
  );

  const routeState = JSON.parse(
    await readFile(runtime.artifactCollector.artifactPath("browser_route_state"), "utf8")
  ) as Record<string, unknown>;
  expect(routeState).toMatchObject({
    chat_view_visible: true,
    session_view_toggle_visible: true,
    message_count: expect.any(Number),
    permission_prompt_visible: false,
  });
  await assertNoSensitiveLeak(appPage, runtime, snapshot);
});

test("operator cancels a running prompt, clears the transcript, and deletes the session across surfaces", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const workspace = await prepareSessionRuntime(runtime, appPage);
  const session = await createSession(runtime, faultAgent, workspace.id);
  const otherSession = await createSession(runtime, faultAgent, workspace.id);

  await appPage.goto(runtime.url(sessionPath(faultAgent, session.id)), {
    waitUntil: "domcontentloaded",
  });

  const sessionWin = sessionWindow(appPage, session.id);
  const ui = sessionWindowSelectors(sessionWin, appPage);
  await expect(sessionWin).toBeVisible();
  await ui.composerTextarea.fill("block until canceled");
  await ui.composerTextarea.press("Enter");
  await expect(ui.chatView).toContainText("block until canceled");
  await expect
    .poll(async () => {
      const transcript = await runtime.requestJSON<unknown>(
        sessionAPIPath(workspace.id, session.id, "/transcript")
      );
      return JSON.stringify(transcript);
    })
    .toContain("block until canceled");

  const stopActionPaths = [
    sessionAPIPath(workspace.id, session.id, "/prompt/cancel"),
    sessionAPIPath(workspace.id, session.id, "/stop"),
  ];
  const stopActionResponsePromise = appPage.waitForResponse(
    response =>
      response.request().method() === "POST" &&
      stopActionPaths.some(pathname => new URL(response.url()).pathname === pathname)
  );
  await ui.expectStopAvailable(true);
  await ui.stopSession();
  expect((await stopActionResponsePromise).ok()).toBe(true);

  await expect(ui.sessionRowActions(session.id)).toBeEnabled({ timeout: 60_000 });
  const beforeClear = await captureSessionSnapshot(runtime, workspace.id, session.id);
  expect(JSON.stringify(beforeClear.transcript)).toContain("block until canceled");

  // Invariant: a settled canceled turn can be edited and sent again in the same session.
  // Owner: session lifecycle browser integration; canonical suite: this file.
  const edit = sessionWin.getByRole("button", { name: "Edit message", exact: true });
  await expect(edit).toBeEnabled();
  await runtime.requestJSON(sessionAPIPath(workspace.id, session.id, "/stop"), {
    method: "POST",
    body: JSON.stringify({ wait: true }),
  });
  const beforeEdit = await captureSessionSnapshot(runtime, workspace.id, session.id);
  await ui.composerTextarea.fill("Replace this unsent draft");
  await edit.click();
  await browserArtifacts.captureScreenshot("session-edit-selected", appPage);
  await expect(appPage.getByRole("dialog", { name: "Edit this message?" })).toHaveCount(0);
  await expect(ui.composerTextarea).toHaveText("block until canceled");
  await expect(ui.composerTextarea).toBeFocused();
  const selected = await captureSessionSnapshot(runtime, workspace.id, session.id);
  expect(selected.transcript).toEqual(beforeEdit.transcript);
  await ui.composerTextarea.press("Escape");
  await expect(ui.composerTextarea).toBeEmpty();
  const canceledEdit = await captureSessionSnapshot(runtime, workspace.id, session.id);
  expect(canceledEdit.transcript).toEqual(beforeEdit.transcript);
  await edit.click();
  await expect(ui.composerTextarea).toHaveText("block until canceled");
  await expect(ui.composerTextarea).toBeFocused();
  await ui.composerTextarea.fill("continue after disconnect");
  let releaseRewind!: () => void;
  const heldRewind = new Promise<void>(resolve => {
    releaseRewind = resolve;
  });
  let rewindAccepted!: () => void;
  const acceptedRewind = new Promise<void>(resolve => {
    rewindAccepted = resolve;
  });
  const rewindRoute = `**${sessionAPIPath(workspace.id, session.id, "/rewind")}*`;
  await appPage.route(rewindRoute, async route => {
    const response = await route.fetch();
    expect(response.ok()).toBe(true);
    rewindAccepted();
    await heldRewind;
    await route.fulfill({ response });
  });
  // Invariant (#1017): a detached edit with a lost acknowledgment belongs only to
  // Retry; replaying its identity must not create another turn. Owner: this browser suite.
  const promptRoute = `**${sessionAPIPath(workspace.id, session.id, "/prompt")}*`;
  let detachedBody: Record<string, unknown> = {};
  await appPage.route(promptRoute, async route => {
    const request = route.request();
    detachedBody = request.postDataJSON();
    // Read acceptance headers, not the indefinitely open SSE body that route.fetch buffers.
    const response = await fetch(request.url(), {
      method: "POST",
      headers: request.headers(),
      body: request.postData(),
    });
    expect(response.ok).toBe(true);
    await response.body?.cancel();
    await route.abort("failed");
  });
  await ui.composerTextarea.press("Enter");
  await acceptedRewind;
  await sessionWin
    .locator(`[data-slot="session-row-target"][data-testid$="-session-${otherSession.id}"]`)
    .click();
  const otherWin = sessionWindow(appPage, otherSession.id);
  await expect(otherWin).toBeVisible();
  releaseRewind();
  await expect
    .poll(async () =>
      JSON.stringify((await captureSessionSnapshot(runtime, workspace.id, session.id)).transcript)
    )
    .toContain("recovered after disconnect");
  await appPage.unroute(rewindRoute);
  await otherWin
    .locator(`[data-slot="session-row-target"][data-testid$="-session-${session.id}"]`)
    .click();
  await expect(ui.chatView).toContainText("recovered after disconnect");
  await expect(sessionWin.getByTestId("composer-queued-retry")).toBeVisible();
  await expect(ui.composerTextarea).toBeEmpty();
  await browserArtifacts.captureScreenshot("session-edit-safe-retry", appPage);
  await appPage.unroute(promptRoute);
  const retryResponse = appPage.waitForResponse(
    response =>
      response.request().method() === "POST" &&
      new URL(response.url()).pathname === sessionAPIPath(workspace.id, session.id, "/prompt")
  );
  await sessionWin.getByTestId("composer-queued-retry").click();
  const replay = await retryResponse;
  expect(replay.ok()).toBe(true);
  // ExtractPromptInput accepts the optional top-level text alias; Retry uses
  // the same canonical messages without the goal transport's redundant alias.
  const { message: detachedText, ...detachedRequest } = detachedBody;
  expect(detachedText).toBe("continue after disconnect");
  expect(replay.request().postDataJSON()).toEqual(detachedRequest);
  expect(await replay.json()).toMatchObject({ prompt: { replayed: true } });
  await expect(sessionWin.getByTestId("composer-queued-retry")).toHaveCount(0);
  await expect(ui.composerTextarea).toBeEmpty();
  const afterEdit = await captureSessionSnapshot(runtime, workspace.id, session.id);
  expect(JSON.stringify(afterEdit.transcript)).not.toContain("block until canceled");
  expect(JSON.stringify(afterEdit.transcript)).toContain("continue after disconnect");
  await browserArtifacts.captureScreenshot("session-stop-edit-resend", appPage);

  await ui.sessionRowActions(session.id).click();
  await ui.sessionRowMenuItem("clear", session.id).click();
  await expect(appPage.getByTestId("composer-clear-dialog")).toBeVisible();
  const clearResponsePromise = appPage.waitForResponse(
    response =>
      response.request().method() === "POST" &&
      response.url().endsWith(sessionAPIPath(workspace.id, session.id, "/clear"))
  );
  await appPage.getByTestId("composer-clear-confirm").click();
  const clearResponse = await clearResponsePromise;
  if (!clearResponse.ok()) {
    const daemonLog = runtime.paths?.daemonLog
      ? await readFile(runtime.paths.daemonLog, "utf8")
      : "daemon log unavailable";
    throw new Error(`clear session returned ${clearResponse.status()}\n${daemonLog}`);
  }
  await expect(ui.chatView).not.toContainText("block until canceled");
  await expect(ui.chatView).not.toContainText("continue after disconnect");
  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(sessionWin).toBeVisible();
  await expect(ui.chatView).not.toContainText("block until canceled");
  await expect(ui.chatView).not.toContainText("continue after disconnect");

  const afterClear = await captureSessionSnapshot(runtime, workspace.id, session.id);
  expect(JSON.stringify(afterClear.transcript)).not.toContain("block until canceled");
  expect(JSON.stringify(afterClear.transcript)).not.toContain("continue after disconnect");

  const deletableSession = session;
  const stopResponse = await appPage.request.post(
    runtime.url(sessionAPIPath(workspace.id, session.id, "/stop")),
    { data: { wait: true } }
  );
  expect(stopResponse.status(), await stopResponse.text()).toBe(200);
  expect(await stopResponse.json()).toMatchObject({ session_id: session.id, verified: true });
  const queue = await runtime.requestJSON<{ inputs: unknown[] }>(
    sessionAPIPath(workspace.id, session.id, "/prompt/queue")
  );
  expect(queue.inputs).toEqual([]);
  await appPage.goto(runtime.url(sessionPath(faultAgent, deletableSession.id)), {
    waitUntil: "domcontentloaded",
  });
  const deletableWin = sessionWindow(appPage, deletableSession.id);
  const deletableUi = sessionWindowSelectors(deletableWin, appPage);
  await expect(deletableWin).toBeVisible();
  const sessionsView = appPage.getByTestId(`os-window-${await windowID(deletableWin)}`);
  await expect(deletableUi.sessionRowActions(deletableSession.id)).toBeEnabled();
  await browserArtifacts.captureScreenshot("session-stopped-before-delete", appPage);
  await deletableUi.sessionRowActions(deletableSession.id).click();
  await deletableUi.sessionRowMenuItem("delete", deletableSession.id).click();
  await expect(appPage.getByTestId("delete-dialog")).toBeVisible();
  const deleteResponsePromise = appPage.waitForResponse(
    response =>
      response.request().method() === "DELETE" &&
      new URL(response.url()).pathname === sessionAPIPath(workspace.id, deletableSession.id) &&
      new URL(response.url()).searchParams.get("profile") === "default"
  );
  await appPage.getByTestId("delete-dialog-confirm").click();
  const deleteResponse = await deleteResponsePromise;
  if (!deleteResponse.ok()) {
    throw new Error(
      `delete session returned ${deleteResponse.status()}: ${await deleteResponse.text()}`
    );
  }
  expect(deleteResponse.status()).toBe(204);
  await expect(deletableWin).toHaveCount(0);
  await expect.poll(() => new URL(appPage.url()).pathname).toBe("/sessions");
  await expect(sessionsView.getByTestId("session-window-empty")).toBeVisible();
  await expect(
    sessionsView.getByTestId(`session-sidebar-session-${deletableSession.id}`)
  ).toHaveCount(0);
  await expect(
    sessionsView.getByTestId(`session-sidebar-session-${otherSession.id}`)
  ).toBeVisible();

  await expect(
    runtime.requestJSON<SessionEnvelope>(sessionAPIPath(workspace.id, deletableSession.id))
  ).rejects.toThrow("404");
  if (!runtime.requestOperatorJSON) {
    throw new Error("session delete parity check requires launch-mode UDS access.");
  }
  await expect(
    runtime.requestOperatorJSON<SessionEnvelope>(sessionAPIPath(workspace.id, deletableSession.id))
  ).rejects.toThrow("404");
  const cliSessions = await listSessionsViaCLI(runtime);
  expect(cliSessions.some(record => record.id === deletableSession.id)).toBe(false);

  await runtime.artifactCollector.captureJSON("browser_api_snapshots", {
    after_clear: afterClear,
    before_clear: beforeClear,
    cli_sessions_after_delete: cliSessions,
    deleted_session_id: deletableSession.id,
  });
  await browserArtifacts.captureScreenshot("session-cancel-clear-delete", appPage);
  await browserArtifacts.persist(appPage);
  await assertNoSensitiveLeak(appPage, runtime, {
    afterClear,
    beforeClear,
    cli_sessions_after_delete: cliSessions,
    deleted_session_id: deletableSession.id,
  });
});

test("operator repairs an interrupted session through HTTP, UDS, and CLI without losing transcript evidence", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const workspace = await prepareSessionRuntime(runtime, appPage);
  const session = await createSession(runtime, faultAgent, workspace.id);

  await appPage.goto(runtime.url(sessionPath(faultAgent, session.id)), {
    waitUntil: "domcontentloaded",
  });

  const sessionWin = sessionWindow(appPage, session.id);
  const ui = sessionWindowSelectors(sessionWin, appPage);
  await expect(sessionWin).toBeVisible();
  await ui.composerTextarea.fill("trigger crash mid-stream");
  await ui.composerTextarea.press("Enter");
  await expect(ui.chatView).toContainText("partial before crash", { timeout: 15_000 });
  await ui.expectStopAvailable(false, { timeout: 20_000 });
  await expect
    .poll(async () => {
      const payload = await runtime.requestJSON<SessionEnvelope>(
        sessionAPIPath(workspace.id, session.id)
      );
      return payload.session.state;
    })
    .toBe("stopped");

  const beforeRepair = await captureSessionSnapshot(runtime, workspace.id, session.id);
  expect(JSON.stringify(beforeRepair.history)).toContain("trigger crash mid-stream");
  expect(JSON.stringify(beforeRepair.history)).toContain("partial before crash");

  const httpRepair = await runtime.requestJSON<SessionRepairEnvelope>(
    sessionAPIPath(workspace.id, session.id, "/repair?dry_run=true&force=true"),
    { method: "POST" }
  );
  expect(httpRepair.repair.session_id).toBe(session.id);

  if (!runtime.requestOperatorJSON) {
    throw new Error("session repair E2E requires launch-mode UDS access.");
  }
  const udsRepair = await runtime.requestOperatorJSON<SessionRepairEnvelope>(
    sessionAPIPath(workspace.id, session.id, "/repair?dry_run=true&force=true"),
    { method: "POST" }
  );
  expect(udsRepair.repair.session_id).toBe(session.id);

  const cliRepair = await repairSessionViaCLI(runtime, session.id);
  expect(JSON.stringify(cliRepair)).toContain(session.id);

  const afterRepair = await captureSessionSnapshot(runtime, workspace.id, session.id);
  expect(JSON.stringify(afterRepair.history)).toContain("trigger crash mid-stream");
  expect(JSON.stringify(afterRepair.history)).toContain("partial before crash");
  expect(afterRepair.session.session.state).toBe("stopped");

  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(ui.chatView).toContainText("partial before crash");
  await ui.expectStopAvailable(false);

  await runtime.artifactCollector.captureJSON("browser_api_snapshots", {
    after_repair: afterRepair,
    before_repair: beforeRepair,
    cli_repair: cliRepair,
    http_repair: httpRepair,
    uds_repair: udsRepair,
  });
  await browserArtifacts.captureScreenshot("session-repair-parity", appPage);
  await browserArtifacts.persist(appPage);
  await assertNoSensitiveLeak(appPage, runtime, { afterRepair, beforeRepair, cliRepair });
});

test("operator sees the daemon-generated session title and the file-mutation verifier marker", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const workspace = await prepareSessionRuntime(runtime, appPage);
  const session = await createSession(runtime, autoTitleAgent, workspace.id);
  expect(session.name ?? "").toBe("");

  await appPage.goto(runtime.url(sessionPath(autoTitleAgent, session.id)), {
    waitUntil: "domcontentloaded",
  });

  const sessionWin = sessionWindow(appPage, session.id);
  const ui = sessionWindowSelectors(sessionWin, appPage);
  await expect(sessionWin).toBeVisible();
  await ui.composerTextarea.fill("Implement checkout retry fencing");
  await ui.composerTextarea.press("Enter");

  await expect(ui.chatView).toContainText("Implemented checkout retry fencing.");

  const markerNotice = sessionWin.getByTestId("transcript-marker-notice");
  await expect(markerNotice).toBeVisible();
  await expect(markerNotice).toHaveAttribute("data-tone", "warning");
  await expect(markerNotice).toHaveAttribute(
    "data-marker-kind",
    "transcript_marker.file_mutation_unverified"
  );
  await expect(sessionWin.getByTestId("transcript-marker-summary")).toContainText(
    "file mutation failed and was not recovered"
  );
  await browserArtifacts.captureScreenshot("session-auto-title-verifier-marker", appPage);

  await expect
    .poll(
      async () => {
        const detail = await runtime.requestJSON<SessionEnvelope>(
          sessionAPIPath(workspace.id, session.id)
        );
        return detail.session.name ?? "";
      },
      { timeout: 30_000 }
    )
    .toBe("Checkout Retry Fencing");

  await appPage.goto(runtime.url(`/agents/${autoTitleAgent}`), {
    waitUntil: "domcontentloaded",
  });
  const sessionLink = appPage.getByTestId(`agent-session-link-${session.id}`);
  await expect(sessionLink).toContainText("Checkout Retry Fencing");
  await expect(sessionLink).not.toContainText("New session");
  await browserArtifacts.captureScreenshot("session-auto-title-list", appPage);

  const snapshot = await captureSessionSnapshot(runtime, workspace.id, session.id);
  await runtime.artifactCollector.captureJSON("browser_api_snapshots", snapshot);
  await browserArtifacts.persist(appPage);
  await assertNoSensitiveLeak(appPage, runtime, snapshot);
});

test.describe("E2E-010 truthful session cost provenance by auth mode", () => {
  test.use({
    runtimeOptions: {
      env: { PATH: ["/usr/bin", "/bin"].join(path.delimiter) },
      modelsDevEnabled: false,
      seed: {
        mockAgents: [{ fixturePath: costProvenanceFixture, fixtureAgent: costProvenanceAgent }],
      },
    },
  });

  test("operator sees an estimated cue for a metered provider and included for a subscription provider", async ({
    appPage,
    runtime,
  }) => {
    if (!runtime.paths?.homeDir) {
      throw new Error("cost provenance E2E requires launch-mode runtime paths.");
    }
    const ui = sessionLifecycleSelectors(appPage);
    const workspaceRoot = await mkdtemp(
      path.join(os.tmpdir(), "compozy-cost-provenance-workspace-")
    );
    const driverCommand = await readSeededAgentCommand(runtime.paths.homeDir, costProvenanceAgent);

    // The model catalog is daemon-global: workspace config never reconciles it, so cost
    // provenance is seeded through the public Settings PUT, which applies active config and
    // reconciles the catalog. auth_mode="none" defaults to none_security="local_transport", and
    // the metered curated rates land in the global catalog before any turn runs.
    const seeded = await seedBrowserSettingsFixtures(runtime, {
      providers: [
        {
          name: "cost-metered",
          settings: {
            command: driverCommand,
            display_name: "Cost Metered",
            harness: "acp",
            auth_mode: "none",
            models: {
              default: "cost-metered-model",
              curated: [
                {
                  id: "cost-metered-model",
                  display_name: "Cost Metered Model",
                  cost_input_per_million: 3,
                  cost_output_per_million: 15,
                },
              ],
            },
          },
        },
        {
          name: "cost-included",
          settings: {
            command: driverCommand,
            display_name: "Cost Included",
            harness: "acp",
            auth_mode: "native_cli",
            models: {
              default: "cost-included-model",
              curated: [{ id: "cost-included-model", display_name: "Cost Included Model" }],
            },
          },
        },
      ],
    });

    try {
      const workspace = await runtime.resolveWorkspace(workspaceRoot);

      await appPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
      await completeOnboardingIfPrompted(ui);
      await expect(ui.osDesktop).toBeVisible();
      await switchWorkspace(appPage, workspace.id, workspace.name);
      await appPage.setViewportSize({ width: 1440, height: 900 });

      const estimated = await openUsageCostForProvider(appPage, runtime, workspace.id, {
        provider: "cost-metered",
        model: "cost-metered-model",
        status: "estimated",
      });
      await expect(estimated).toContainText("≈");
      await expect(estimated).toContainText("Estimated");
      await expect(estimated).toContainText("Catalog rate");
      await expect(estimated).toContainText("$");

      const included = await openUsageCostForProvider(appPage, runtime, workspace.id, {
        provider: "cost-included",
        model: "cost-included-model",
        status: "included",
      });
      await expect(included).toContainText("Included");
      await expect(included).not.toContainText("$");
      await expect(included).not.toContainText("≈");
    } finally {
      await cleanupBrowserSettingsFixtures(runtime, seeded);
    }
  });
});

async function openUsageCostForProvider(
  page: import("@playwright/test").Page,
  runtime: BrowserRuntime,
  workspaceID: string,
  opts: { provider: string; model: string; status: string }
): Promise<import("@playwright/test").Locator> {
  const session = await createProviderSession(
    runtime,
    workspaceID,
    opts.provider,
    opts.model,
    costProvenancePrompt
  );

  await page.goto(runtime.url(sessionPath(costProvenanceAgent, session.id)), {
    waitUntil: "domcontentloaded",
  });
  const sessionWin = sessionWindow(page, session.id);
  const sessionUi = sessionWindowSelectors(sessionWin, page);
  await expect(sessionWin).toBeVisible();
  await expect(sessionUi.chatView).toContainText("Cost provenance run recorded.");

  await expect
    .poll(
      async () => {
        const usage = await runtime.requestJSON<UsageEnvelope>(
          sessionAPIPath(workspaceID, session.id, "/usage")
        );
        return usage.usage?.cost_status ?? "";
      },
      { timeout: 30_000 }
    )
    .toBe(opts.status);

  await expect(sessionWin).toBeVisible();
  await sessionWin.getByTestId("composer-context-button").click();
  return sessionWin.getByTestId("session-inspector-usage-cost");
}

async function createProviderSession(
  runtime: BrowserRuntime,
  workspaceID: string,
  provider: string,
  model: string,
  prompt: string
): Promise<SessionPayload> {
  const payload = await runtime.requestJSON<SessionEnvelope>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({
      agent_name: costProvenanceAgent,
      workspace: workspaceID,
    }),
  });
  expect(payload.session.id).not.toBe("");
  expect(payload.session.runtime.status).toBe("unbound");

  const promptResponse = await fetch(
    runtime.url(sessionAPIPath(workspaceID, payload.session.id, "/prompt")),
    {
      headers: { "content-type": "application/json" },
      method: "POST",
      body: JSON.stringify({
        idempotency_key: randomUUID(),
        message: prompt,
        message_id: randomUUID(),
        runtime: { model, provider },
      }),
    }
  );
  expect(promptResponse.ok).toBe(true);
  expect(promptResponse.headers.get("content-type")).toContain("text/event-stream");
  await promptResponse.text();

  await expect
    .poll(async () => {
      const detail = await runtime.requestJSON<SessionEnvelope>(
        sessionAPIPath(workspaceID, payload.session.id)
      );
      return detail.session.runtime.effective?.provider ?? "";
    })
    .toBe(provider);

  const detail = await runtime.requestJSON<SessionEnvelope>(
    sessionAPIPath(workspaceID, payload.session.id)
  );
  return detail.session;
}

async function readSeededAgentCommand(homeDir: string, agentName: string): Promise<string> {
  const agentDefPath = path.join(homeDir, "agents", agentName, "AGENT.md");
  const agentDef = await readFile(agentDefPath, "utf8");
  const match = agentDef.match(/^command:\s+(.+)$/m);
  if (!match) {
    throw new Error(`agent definition ${agentDefPath} is missing a command line`);
  }
  return match[1].trim();
}

interface PromptEnvelope {
  prompt: {
    disposition?: string;
    entry_id?: string;
    queue_position?: number;
    steer_delivery?: string;
    turn_id?: string;
  };
}

interface SettingsGeneralEnvelope {
  config: { busy_input?: { default_mode: string } | null };
}

interface PromptQueueEnvelope {
  inputs: Array<{ id: string; mode: string; status: string; text: string }>;
}

/** Starts the fixture turn that stays live until canceled and waits for the busy composer. */
async function startBlockingTurn(
  ui: ReturnType<typeof sessionWindowSelectors>,
  runtime: BrowserRuntime,
  workspaceID: string,
  sessionID: string,
  prompt = "block until canceled"
): Promise<void> {
  const acceptedResponse = promptResponse(ui.composerTextarea.page(), workspaceID, sessionID);
  await ui.composerTextarea.fill(prompt);
  await ui.composerTextarea.press("Enter");
  expect((await acceptedResponse).status()).toBe(200);
  await expect(ui.chatView).toContainText(prompt);
  await expect(ui.composerStopButton).toBeVisible();
  await expect
    .poll(async () => {
      const envelope = await runtime.requestJSON<SessionEnvelope>(
        sessionAPIPath(workspaceID, sessionID)
      );
      return (envelope.session as { activity?: { turn_id?: string } }).activity?.turn_id ?? "";
    })
    .not.toBe("");
}

function promptResponse(
  page: import("@playwright/test").Page,
  workspaceID: string,
  sessionID: string
) {
  return page.waitForResponse(
    response =>
      response.request().method() === "POST" &&
      response.url().endsWith(sessionAPIPath(workspaceID, sessionID, "/prompt"))
  );
}

test("E2E-012 / E2E-025: composer honors default steering, explicit queue actions, and persisted follow-up settings", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  await test.step("E2E-012: Enter during a turn steers by default, the modifier queues once, explicit verbs win, and an empty Enter is a no-op", async () => {
    const workspace = await prepareSessionRuntime(runtime, appPage);
    const session = await createSession(runtime, faultAgent, workspace.id);
    await appPage.goto(runtime.url(sessionPath(faultAgent, session.id)), {
      waitUntil: "domcontentloaded",
    });
    const sessionWin = sessionWindow(appPage, session.id);
    const ui = sessionWindowSelectors(sessionWin, appPage);
    await expect(sessionWin).toBeVisible();
    await expect(ui.composerEnterHint).toHaveAttribute("data-enter", "send");

    await startBlockingTurn(ui, runtime, workspace.id, session.id);
    // The hint mirrors the daemon default (steer) with the one-shot opposite,
    // for assistive tech only: the busy row shows no shortcut badges (#826).
    await expect(ui.composerEnterHint).toHaveAttribute("data-enter", "steer");
    await expect(ui.composerEnterHint).toHaveAttribute("data-modifier", "queue");
    await expect(ui.composerEnterHint).toHaveClass(/(^|\s)sr-only(\s|$)/);

    // Empty draft + Enter: nothing sent, no feedback noise (US-003.EC-3).
    const promptRequests: string[] = [];
    appPage.on("request", request => {
      if (
        request.method() === "POST" &&
        request.url().endsWith(sessionAPIPath(workspace.id, session.id, "/prompt"))
      ) {
        promptRequests.push(request.postData() ?? "");
      }
    });
    await ui.composerTextarea.press("Enter");
    await ui.composerTextarea.press("ControlOrMeta+Enter");
    await expect(ui.composerFeedbackNote).toHaveCount(0);
    expect(promptRequests).toHaveLength(0);

    // Modifier+Enter performs the opposite of the default for exactly one send.
    await ui.composerTextarea.fill("park this follow-up");
    const queuedResponse = promptResponse(appPage, workspace.id, session.id);
    await ui.composerTextarea.press("ControlOrMeta+Enter");
    const queued = (await (await queuedResponse).json()) as PromptEnvelope;
    expect(queued.prompt.disposition).toBe("queued");
    expect(queued.prompt.queue_position).toBe(1);
    await expect(ui.composerFeedbackNote).toHaveAttribute("data-code", "queued");
    await expect(ui.composerFeedbackNote).toContainText("Queued #1 — runs after the current turn");
    // The entry id rides on data-detail, off screen (internal ids stay off session screens).
    await expect(ui.composerFeedbackNote).toHaveAttribute(
      "data-detail",
      queued.prompt.entry_id ?? ""
    );
    await expect(ui.composerTextarea).toHaveText("");
    await expect(ui.composerEnterHint).toHaveAttribute("data-enter", "steer");

    // The modifier is the explicit verb and wins again for the next send (US-003.EC-2).
    await ui.composerTextarea.fill("second follow-up");
    const explicitResponse = promptResponse(appPage, workspace.id, session.id);
    await ui.composerTextarea.press("ControlOrMeta+Enter");
    const explicit = (await (await explicitResponse).json()) as PromptEnvelope;
    expect(explicit.prompt.disposition).toBe("queued");
    expect(explicit.prompt.queue_position).toBe(2);
    await expect(ui.composerFeedbackNote).toContainText("Queued #2");
    const queue = await runtime.requestJSON<PromptQueueEnvelope>(
      sessionAPIPath(workspace.id, session.id, "/prompt/queue")
    );
    expect(queue.inputs.map(input => input.text)).toEqual([
      "park this follow-up",
      "second follow-up",
    ]);

    // Plain Enter steers: the daemon answers with the delivery it actually used.
    await ui.composerTextarea.fill("only touch the lifecycle tests");
    const steerResponse = promptResponse(appPage, workspace.id, session.id);
    await ui.composerTextarea.press("Enter");
    const steerRequestBody = JSON.parse((await steerResponse).request().postData() ?? "{}") as {
      mode?: string;
    };
    expect(steerRequestBody.mode).toBe("steer");
    const steered = (await (await steerResponse).json()) as PromptEnvelope;
    expect(steered.prompt.disposition).toBe("steering");
    // This runtime has emitted no tool events, so steering preserves its active turn.
    expect(steered.prompt.steer_delivery).toBe("after_turn");
    await expect(ui.composerFeedbackNote).toContainText(
      "Queued — the agent sees it after the current turn"
    );
    await expect(ui.composerStopButton).toBeVisible();
    await expect(ui.composerFeedbackNote).toHaveAttribute("data-kind", "disposition");
    await expect(ui.composerFeedbackNote).toHaveAttribute("data-code", "steering");
    await expect(ui.composerFeedbackNote).toHaveAttribute(
      "data-detail",
      steered.prompt.steer_delivery ?? ""
    );
    await expect(ui.composerTextarea).toHaveText("");
    await browserArtifacts.captureScreenshot("e2e-012-composer-enter-default-steer", appPage);

    // End this session before changing the daemon-wide follow-up setting.
    const stopResponse = await appPage.request.post(
      runtime.url(sessionAPIPath(workspace.id, session.id, "/stop")),
      { data: { wait: true } }
    );
    expect(stopResponse.status(), await stopResponse.text()).toBe(200);
    expect(await stopResponse.json()).toMatchObject({ session_id: session.id, verified: true });
  });

  await test.step("E2E-025: flipping Follow-up behavior in Settings changes what Enter does, and the daemon holds the value", async () => {
    const workspace = await prepareSessionRuntime(runtime, appPage);
    const before = await runtime.requestJSON<SettingsGeneralEnvelope>("/api/settings/general");
    expect(before.config.busy_input?.default_mode).toBe("steer");

    await appPage.goto(runtime.url("/settings/general"), { waitUntil: "domcontentloaded" });
    const settingsWin = appWindow(appPage, "settings");
    await expect(settingsWin).toBeVisible({ timeout: 20_000 });
    const settingsUI = settingsOperatorSelectors(settingsWin);
    await expect(settingsUI.general.page).toBeVisible();
    await expect(settingsUI.general.followUpOption("steer")).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    await settingsUI.general.followUpOption("queue").click();
    await expect(settingsUI.general.saveButton).toBeEnabled();
    const saveResponse = appPage.waitForResponse(
      response =>
        response.request().method() === "PATCH" &&
        new URL(response.url()).pathname === "/api/settings/general"
    );
    await settingsUI.general.saveButton.click();
    expect((await saveResponse).ok()).toBe(true);
    await expect
      .poll(async () => {
        const envelope =
          await runtime.requestJSON<SettingsGeneralEnvelope>("/api/settings/general");
        return envelope.config.busy_input?.default_mode ?? "";
      })
      .toBe("queue");
    await browserArtifacts.captureScreenshot("e2e-025-settings-follow-up-queue", appPage);

    const session = await createSession(runtime, faultAgent, workspace.id);
    await appPage.goto(runtime.url(sessionPath(faultAgent, session.id)), {
      waitUntil: "domcontentloaded",
    });
    const sessionWin = sessionWindow(appPage, session.id);
    const ui = sessionWindowSelectors(sessionWin, appPage);
    await expect(sessionWin).toBeVisible();
    await startBlockingTurn(ui, runtime, workspace.id, session.id);
    // The session resource reports the daemon value; the hint mirrors it.
    const detail = await runtime.requestJSON<SessionEnvelope>(
      sessionAPIPath(workspace.id, session.id)
    );
    expect(
      (detail.session as { busy_input?: { default_mode?: string } }).busy_input?.default_mode
    ).toBe("queue");
    await expect(ui.composerEnterHint).toHaveAttribute("data-enter", "queue");
    await expect(ui.composerEnterHint).toHaveAttribute("data-modifier", "steer");

    await ui.composerTextarea.fill("park this one");
    const queuedResponse = promptResponse(appPage, workspace.id, session.id);
    await ui.composerTextarea.press("Enter");
    const queued = (await (await queuedResponse).json()) as PromptEnvelope;
    expect(queued.prompt.disposition).toBe("queued");
    await expect(ui.composerFeedbackNote).toContainText("Queued #1");

    await ui.composerTextarea.fill("redirect this one");
    const steerResponse = promptResponse(appPage, workspace.id, session.id);
    await ui.composerTextarea.press("ControlOrMeta+Enter");
    const steered = (await (await steerResponse).json()) as PromptEnvelope;
    expect(steered.prompt.disposition).toBe("steering");
    await expect(ui.composerFeedbackNote).toHaveAttribute("data-code", "steering");
    await browserArtifacts.captureScreenshot("e2e-025-composer-enter-queue-default", appPage);
  });
});

test("E2E-013: a stale-fence refusal states the reason inline and gives the draft back", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const workspace = await prepareSessionRuntime(runtime, appPage);
  const session = await createSession(runtime, faultAgent, workspace.id);
  await appPage.goto(runtime.url(sessionPath(faultAgent, session.id)), {
    waitUntil: "domcontentloaded",
  });
  const sessionWin = sessionWindow(appPage, session.id);
  const ui = sessionWindowSelectors(sessionWin, appPage);
  await expect(sessionWin).toBeVisible();
  await startBlockingTurn(ui, runtime, workspace.id, session.id);

  // Stale-fence simulation: the browser's strict fence names a turn that is no
  // longer the live one, so the daemon refuses with active_turn_mismatch.
  await appPage.route(`**${sessionAPIPath(workspace.id, session.id, "/prompt")}`, async route => {
    const body = JSON.parse(route.request().postData() ?? "{}") as Record<string, unknown>;
    await route.continue({
      postData: JSON.stringify({ ...body, expected_turn_id: "turn-stale-e2e-013" }),
    });
  });
  const draft = "Only touch the lifecycle tests, skip the store package";
  await ui.composerTextarea.fill(draft);
  const refusedResponse = promptResponse(appPage, workspace.id, session.id);
  await ui.composerTextarea.press("Enter");
  const refused = await refusedResponse;
  expect(refused.status()).toBe(409);
  const refusal = (await refused.json()) as { code?: string; current_turn_id?: string };
  expect(refusal.code).toBe("active_turn_mismatch");
  expect(refusal.current_turn_id ?? "").not.toBe("");

  await expect(ui.composerFeedbackNote).toHaveAttribute("data-kind", "refusal");
  await expect(ui.composerFeedbackNote).toHaveAttribute("data-code", "active_turn_mismatch");
  await expect(ui.composerFeedbackNote).toContainText(
    "Not sent — the turn changed before this went out. Your draft is back."
  );
  await expect(ui.composerFeedbackNote).toHaveAttribute("data-detail", "active_turn_mismatch");
  await expect(ui.composerTextarea).toHaveText(draft);
  // The turn is still live: nothing was interrupted by the refused send.
  await expect(ui.composerStopButton).toBeVisible();
  await expect(ui.composerEnterHint).toHaveAttribute("data-enter", "steer");
  await browserArtifacts.captureScreenshot("e2e-013-composer-refusal-draft-restored", appPage);
  await appPage.unroute(`**${sessionAPIPath(workspace.id, session.id, "/prompt")}`);
});

test("E2E-015: Stop reads Stopping… until the daemon confirms, guards a double-click, and keeps the draft and the interrupted turn", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const workspace = await prepareSessionRuntime(runtime, appPage);
  const session = await createSession(runtime, faultAgent, workspace.id);
  await appPage.goto(runtime.url(sessionPath(faultAgent, session.id)), {
    waitUntil: "domcontentloaded",
  });
  const sessionWin = sessionWindow(appPage, session.id);
  const ui = sessionWindowSelectors(sessionWin, appPage);
  await expect(sessionWin).toBeVisible();

  // The turn ignores the cooperative cancel, so "Stopping…" is observable for the
  // whole cooperative grace before the ladder escalates and the turn settles.
  const stubbornPrompt = "hold ignoring cancel";
  await startBlockingTurn(ui, runtime, workspace.id, session.id, stubbornPrompt);
  await expect(ui.composerStopButton).toHaveAttribute("data-state", "stop");
  // A draft typed during the turn belongs to the operator (US-009.EC-4).
  const draft = "after this, only touch the lifecycle tests";
  await ui.composerTextarea.fill(draft);
  const cancelPath = sessionAPIPath(workspace.id, session.id, "/prompt/cancel");
  const cancelRequests: string[] = [];
  appPage.on("request", request => {
    if (request.method() === "POST" && request.url().endsWith(cancelPath)) {
      cancelRequests.push(request.url());
    }
  });
  const cancelResponse = appPage.waitForResponse(
    response => response.request().method() === "POST" && response.url().endsWith(cancelPath)
  );

  // One double-click, one stop: the second activation lands on the guarded pill (US-009.EC-1).
  await ui.composerStopButton.dblclick();
  await expect(ui.composerStopButton).toHaveAttribute("data-state", "stopping");
  await expect(ui.composerStopButton).toHaveAttribute("aria-disabled", "true");
  await expect(ui.composerStopButton).toHaveText("Stopping…");
  // The turn is ending: guidance can't be honored, queued work survives (ADR-003).
  await expect(ui.composerEnterHint).toHaveAttribute("data-enter", "queue");
  await browserArtifacts.captureScreenshot("e2e-015-composer-stopping", appPage);
  expect((await cancelResponse).ok()).toBe(true);
  await ui.composerStopButton.click({ force: true });
  expect(cancelRequests).toHaveLength(1);

  // Stopped reads from the daemon, never from the acknowledgement: the control
  // returns to Send only once the session stops reporting the turn.
  await expect(ui.composerSendButton).toBeVisible({ timeout: 60_000 });
  await expect
    .poll(async () => {
      const envelope = await runtime.requestJSON<SessionEnvelope>(
        sessionAPIPath(workspace.id, session.id)
      );
      return (envelope.session as { activity?: { turn_id?: string } }).activity?.turn_id ?? "";
    })
    .toBe("");
  expect(cancelRequests).toHaveLength(1);
  await expect(ui.composerTextarea).toHaveText(draft);
  await expect(ui.composerEnterHint).toHaveAttribute("data-enter", "send");
  // The interrupted turn stays on screen where it was stopped (US-009.AC-4).
  await expect(ui.chatView).toContainText(stubbornPrompt);
  await browserArtifacts.captureScreenshot("e2e-015-composer-stopped-draft-kept", appPage);
});

async function prepareSessionRuntime(
  runtime: BrowserRuntime,
  page: import("@playwright/test").Page
): Promise<WorkspacePayload> {
  if (!runtime.paths?.homeDir) {
    throw new Error("session hardening E2E requires launch-mode runtime paths.");
  }
  const workspace = await runtime.resolveWorkspace(runtime.paths.workspaceDir);
  const ui = sessionLifecycleSelectors(page);
  await page.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(ui);
  await switchWorkspace(page, workspace.id, workspace.name);
  return workspace;
}

async function seedToolArtifact(runtime: BrowserRuntime, workspaceRoot: string): Promise<void> {
  if (!runtime.paths?.homeDir) {
    throw new Error("tool artifact E2E requires launch-mode runtime paths.");
  }
  const content = Buffer.from(
    JSON.stringify({
      content: [{ type: "text", text: `${"x".repeat(140_000)} ${toolArtifactTail}` }],
      truncated: false,
    }),
    "utf8"
  );
  const digest = createHash("sha256").update(content).digest("hex");
  expect(digest).toBe(toolArtifactDigest);
  const identity = await readFile(path.join(workspaceRoot, ".compozy", "workspace.toml"), "utf8");
  const workspaceID = /^workspace_id\s*=\s*"([^"]+)"$/m.exec(identity)?.[1];
  if (!workspaceID) {
    throw new Error(`workspace identity is missing from ${workspaceRoot}`);
  }
  const workspaceDigest = createHash("sha256").update(workspaceID).digest("hex");
  const workspaceDir = path.join(runtime.paths.homeDir, "tool-artifacts", workspaceDigest);
  await mkdir(workspaceDir, { recursive: true, mode: 0o700 });
  await writeFile(path.join(workspaceDir, `art_${digest}.json`), content, { mode: 0o600 });
}

async function createSession(
  runtime: BrowserRuntime,
  agentName: string,
  workspaceID: string
): Promise<SessionPayload> {
  const payload = await runtime.requestJSON<SessionEnvelope>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({
      agent_name: agentName,
      workspace: workspaceID,
    }),
  });
  expect(payload.session.id).not.toBe("");
  expect(payload.session.agent_name).toBe(agentName);
  expect(payload.session.workspace_id).toBe(workspaceID);
  return payload.session;
}

async function captureSessionSnapshot(
  runtime: BrowserRuntime,
  workspaceID: string,
  sessionID: string
): Promise<{
  events: SessionEventEnvelope;
  history: SessionHistoryEnvelope;
  session: SessionEnvelope;
  transcript: unknown;
  udsSession?: SessionEnvelope;
}> {
  const sessionPathname = sessionAPIPath(workspaceID, sessionID);
  const snapshot = {
    events: await runtime.requestJSON<SessionEventEnvelope>(`${sessionPathname}/events`),
    history: await runtime.requestJSON<SessionHistoryEnvelope>(`${sessionPathname}/history`),
    session: await runtime.requestJSON<SessionEnvelope>(sessionPathname),
    transcript: await runtime.requestJSON<unknown>(`${sessionPathname}/transcript`),
    udsSession: runtime.requestOperatorJSON
      ? await runtime.requestOperatorJSON<SessionEnvelope>(sessionPathname)
      : undefined,
  };
  if (snapshot.udsSession) {
    expect(snapshot.udsSession.session.id).toBe(snapshot.session.session.id);
    expect(snapshot.udsSession.session.state).toBe(snapshot.session.session.state);
  }
  return snapshot;
}

async function listSessionsViaCLI(runtime: BrowserRuntime): Promise<SessionPayload[]> {
  if (!runtime.paths) {
    throw new Error("session hardening CLI checks require launch-mode runtime paths.");
  }
  const { stdout } = await execFileAsync(
    runtime.paths.cliShim,
    ["session", "list", "--all", "-o", "json"],
    { env: cliEnv(runtime.paths) }
  );
  return (JSON.parse(stdout) as SessionListEnvelope).sessions;
}

async function repairSessionViaCLI(runtime: BrowserRuntime, sessionID: string): Promise<unknown> {
  if (!runtime.paths) {
    throw new Error("session hardening CLI checks require launch-mode runtime paths.");
  }
  const { stdout } = await execFileAsync(
    runtime.paths.cliShim,
    ["session", "repair", sessionID, "--dry-run", "--force", "-o", "json"],
    { env: cliEnv(runtime.paths) }
  );
  return JSON.parse(stdout) as unknown;
}

function cliEnv(paths: {
  cliShim: string;
  homeDir: string;
  operatorHomeDir: string;
}): NodeJS.ProcessEnv {
  return {
    ...process.env,
    COMPOZY_HOME: paths.homeDir,
    HOME: paths.operatorHomeDir,
    PATH: [path.dirname(paths.cliShim), process.env.PATH ?? ""]
      .filter(Boolean)
      .join(path.delimiter),
  };
}

function sessionPath(agentName: string, sessionID: string): string {
  return `/agents/${agentName}/sessions/${sessionID}`;
}

function sessionAPIPath(workspaceID: string, sessionID: string, suffix = ""): string {
  return `/api/workspaces/${encodeURIComponent(workspaceID)}/sessions/${encodeURIComponent(
    sessionID
  )}${suffix}`;
}

async function assertNoSensitiveLeak(
  page: import("@playwright/test").Page,
  runtime: BrowserRuntime,
  snapshot: unknown
): Promise<void> {
  await expect(page.locator("body")).not.toContainText(sensitivePattern);
  const artifactPayloads = [
    JSON.stringify(snapshot),
    await readFile(runtime.artifactCollector.artifactPath("browser_console"), "utf8"),
    await readFile(runtime.artifactCollector.artifactPath("browser_network"), "utf8"),
    await readFile(runtime.artifactCollector.artifactPath("browser_route_state"), "utf8"),
    await readFile(runtime.artifactCollector.artifactPath("browser_api_snapshots"), "utf8"),
  ];
  for (const payload of artifactPayloads) {
    expect(maskHashedAssetNames(payload)).not.toMatch(sensitivePattern);
  }
  if (runtime.paths?.daemonLog) {
    expect(maskHashedAssetNames(await readFile(runtime.paths.daemonLog, "utf8"))).not.toMatch(
      sensitivePattern
    );
  }
}

test.describe("session context E2E-001", () => {
  test.use({
    runtimeOptions: {
      modelsDevEnabled: false,
      seed: {
        mockAgents: [
          {
            fixturePath: sessionContextFixture,
            fixtureAgent: silentContextAgent,
          },
        ],
      },
    },
  });

  test("composer reports context and opens the same tab-less sidebar as the topbar", async ({
    appPage,
    runtime,
  }) => {
    if (!runtime.paths) throw new Error("session context E2E requires launch-mode runtime paths");
    await appPage.setViewportSize({ width: 1440, height: 900 });
    const workspace = await runtime.resolveWorkspace(runtime.paths.workspaceDir);
    const session = await createSession(runtime, silentContextAgent, workspace.id);
    const ref = `vault:sessions/${session.id}/context-fixture`;
    await runtime.requestJSON("/api/vault/secrets", {
      method: "PUT",
      body: JSON.stringify({ ref, kind: "api_key", secret_value: "session-context-fixture-value" }),
    });
    await appPage.goto(runtime.url(sessionPath(session.agent_name, session.id)), {
      waitUntil: "domcontentloaded",
    });
    await completeOnboardingIfPrompted(sessionLifecycleSelectors(appPage));
    const sessionWin = sessionWindow(appPage, session.id);
    const ui = sessionWindowSelectors(sessionWin, appPage);
    await expect(sessionWin).toBeVisible();
    await ui.composerTextarea.fill("reported");
    await ui.composerTextarea.press("Enter");
    const contextButton = sessionWin.getByTestId("composer-context-button");
    await expect(contextButton).toHaveAccessibleName("Context 35% used");
    await contextButton.hover();
    await expect(appPage.getByRole("tooltip")).toContainText("35% · 89.7K / 256K");
    await contextButton.click();
    const sidebar = appPage.getByRole("complementary", { name: "Context" });
    await expect(sidebar).toBeVisible();
    await expect(contextButton).toHaveAttribute("aria-pressed", "true");
    await expect(sidebar.locator('[data-testid^="session-inspector-tab-"]')).toHaveCount(0);
    // The commands section joined the rail in #2241.
    await expect(sidebar.getByTestId("session-inspector").locator(":scope > section")).toHaveCount(
      6
    );
    await expect(sidebar.getByTestId("session-inspector-commands-section")).toBeVisible();
    // The same control closes the rail (#1487).
    await contextButton.click();
    await expect(sidebar).toHaveCount(0);
    await expect(contextButton).toHaveAttribute("aria-pressed", "false");
    // A click-dismissed tooltip needs a pointer leave before it can reopen.
    await ui.composerTextarea.hover();
    await ui.composerTextarea.fill("warning");
    await ui.composerTextarea.press("Enter");
    await expect(contextButton).toHaveAccessibleName("Context 88% used");
    // CompozyOS acts at no threshold: a high reading is the same quiet reported ring.
    await expect(contextButton).toHaveAttribute("data-state", "reported");
    await contextButton.hover();
    await expect(appPage.getByRole("tooltip")).toContainText("88% · 225.3K / 256K");
    await appPage.goto(runtime.url("/vault"), { waitUntil: "domcontentloaded" });
    await expect(appPage.getByTestId(`vault-secrets-delete-${ref}`)).toBeVisible();
  });
});

interface CompactionFixtureStep {
  kind: string;
  driver_control?: { action: string; delay_ms?: number };
}

interface CompactionFixtureTurn {
  name: string;
  match: Record<string, string>;
  steps: CompactionFixtureStep[];
}

interface CompactionFixtureAgent {
  name: string;
  turns: CompactionFixtureTurn[];
}

/**
 * Derives the fixture this suite drives from the Go-owned native compaction fixture: the same
 * `compaction-claude` agent and frames, plus a held turn (Compact now must be observed disabled
 * while a turn streams) and a pause after the in-progress frame (the "Compacting context…" row
 * must be observable before the terminal frame replaces it).
 */
function writeCompactionFixture(): string {
  const source = JSON.parse(readFileSync(nativeCompactionFixture, "utf8")) as {
    version: number;
    agents: CompactionFixtureAgent[];
  };
  const agent = source.agents.find(candidate => candidate.name === compactionAgent);
  const compactNow = agent?.turns.find(turn => turn.name === "compact-now");
  if (!agent || !compactNow) {
    throw new Error(`${nativeCompactionFixture} must define ${compactionAgent} with compact-now`);
  }
  compactNow.steps.splice(1, 0, {
    kind: "driver_control",
    driver_control: { action: "delay", delay_ms: 3_000 },
  });
  agent.turns.push({
    name: "hold-open",
    match: { user_text: compactionHoldPrompt },
    steps: [{ kind: "driver_control", driver_control: { action: "block_until_cancel" } }],
  });
  const target = path.join(
    mkdtempSync(path.join(os.tmpdir(), "compozy-compaction-fixture-")),
    "native_compaction_derived_fixture.json"
  );
  writeFileSync(target, JSON.stringify({ version: source.version, agents: [agent] }), "utf8");
  return target;
}

/** One turn on a `compaction-claude` session: its first prompt makes the agent advertise `compact`. */
async function promptUntilCompactAdvertised(
  ui: ReturnType<typeof sessionWindowSelectors>,
  runtime: BrowserRuntime,
  workspaceID: string,
  sessionID: string
): Promise<void> {
  await ui.composerTextarea.fill("baseline");
  await ui.composerTextarea.press("Enter");
  await expect(ui.chatView).toContainText("baseline ready");
  await expect
    .poll(async () => {
      const detail = await runtime.requestJSON<SessionEnvelope>(
        sessionAPIPath(workspaceID, sessionID)
      );
      return detail.session.available_commands?.map(command => command.name) ?? [];
    })
    .toContain("compact");
}

async function openSessionWindow(
  runtime: BrowserRuntime,
  page: import("@playwright/test").Page,
  agentName: string,
  workspaceID: string
) {
  const session = await createSession(runtime, agentName, workspaceID);
  await page.goto(runtime.url(sessionPath(agentName, session.id)), {
    waitUntil: "domcontentloaded",
  });
  const sessionWin = sessionWindow(page, session.id);
  await expect(sessionWin).toBeVisible();
  return { session, sessionWin, ui: sessionWindowSelectors(sessionWin, page) };
}

async function createNamedSession(
  runtime: BrowserRuntime,
  workspaceID: string,
  name: string
): Promise<string> {
  const payload = await runtime.requestJSON<{ session: { id: string } }>(
    "/api/sessions?profile=default",
    {
      method: "POST",
      body: JSON.stringify({ agent_name: silentContextAgent, workspace: workspaceID, name }),
    }
  );
  return payload.session.id;
}

/** The given sessions in the order that the list draws them; other rows are ignored. */
async function drawnSessionOrder(
  list: import("@playwright/test").Locator,
  sessionIDs: readonly string[]
): Promise<string[]> {
  const drawn = await list
    .locator('[data-slot="session-row-target"]')
    .evaluateAll(rows => rows.map(row => row.getAttribute("data-session-id") ?? ""));
  return drawn.filter(id => sessionIDs.includes(id));
}

test.describe("native compaction E2E-005 / E2E-006", () => {
  test.use({
    runtimeOptions: {
      modelsDevEnabled: false,
      seed: {
        mockAgents: [
          { fixturePath: writeCompactionFixture(), fixtureAgent: compactionAgent },
          { fixturePath: sessionContextFixture, fixtureAgent: silentContextAgent },
        ],
      },
    },
  });

  test("E2E-005: Compact now shows the agent's compaction in the timeline and the context rail", async ({
    appPage,
    browserArtifacts,
    runtime,
  }) => {
    await appPage.setViewportSize({ width: 1440, height: 900 });
    const workspace = await prepareSessionRuntime(runtime, appPage);
    const { session, sessionWin, ui } = await openSessionWindow(
      runtime,
      appPage,
      compactionAgent,
      workspace.id
    );
    await promptUntilCompactAdvertised(ui, runtime, workspace.id, session.id);

    // The context control opens the Context rail; Compact now is offered once the agent advertised it.
    await sessionWin.getByTestId("composer-context-button").click();
    const compactNow = appPage.getByTestId("session-context-compact-now");
    await expect(compactNow).toBeEnabled();
    const compactResponse = appPage.waitForResponse(
      response =>
        response.request().method() === "POST" &&
        new URL(response.url()).pathname === sessionAPIPath(workspace.id, session.id, "/compact")
    );
    await compactNow.click();
    expect((await compactResponse).status()).toBe(202);

    // The fixture pauses after the in-progress frame, so the live row is observable before it settles.
    const compaction = sessionWin.getByTestId("session-compaction-item");
    await expect(compaction).toHaveAttribute("data-status", "in_progress");
    await expect(compaction).toContainText("Compacting context…");
    await expect(compaction).toHaveAttribute("data-status", "completed");
    await expect(compaction).toContainText("Context compacted");

    const summary = sessionWin.getByTestId("session-compaction-summary");
    const summaryToggle = summary.getByRole("button", { name: "Summary" });
    await expect(summaryToggle).toHaveAttribute("aria-expanded", "false");
    await summaryToggle.click();
    await expect(summaryToggle).toHaveAttribute("aria-expanded", "true");
    await expect(summary).toContainText("Retain the agreed project constraints.");
    await expect(ui.chatView).toContainText("Native compaction observed.");

    // A compaction started through Compact now is a requested one; the rail's Turns fold lists it.
    const inspectorToggle = sessionWin.getByTestId("composer-context-button");
    if ((await inspectorToggle.getAttribute("aria-pressed")) !== "true") {
      await inspectorToggle.click();
    }
    const turnsToggle = appPage
      .getByTestId("session-context-turns")
      .getByRole("button", { name: /^Turns/ });
    if ((await turnsToggle.getAttribute("aria-expanded")) !== "true") {
      await turnsToggle.click();
    }
    const marker = appPage.getByTestId("session-context-compaction-marker");
    await expect(marker).toContainText("Requested compaction");
    await expect(marker).toContainText("completed");
    await browserArtifacts.captureScreenshot("e2e-005-native-compaction", appPage);
  });

  test("E2E-006: Compact now falls back to Send /compact anyway without an advertised command and is disabled while a turn streams", async ({
    appPage,
    runtime,
  }) => {
    await appPage.setViewportSize({ width: 1440, height: 900 });
    const workspace = await prepareSessionRuntime(runtime, appPage);
    const compactNow = appPage.getByTestId("session-context-compact-now");

    await test.step("an agent that advertises no command shows the meter with Send /compact anyway", async () => {
      const { session, sessionWin, ui } = await openSessionWindow(
        runtime,
        appPage,
        silentContextAgent,
        workspace.id
      );
      await ui.composerTextarea.fill("reported");
      await ui.composerTextarea.press("Enter");
      const contextButton = sessionWin.getByTestId("composer-context-button");
      await expect(contextButton).toHaveAccessibleName("Context 35% used");
      const detail = await runtime.requestJSON<SessionEnvelope>(
        sessionAPIPath(workspace.id, session.id)
      );
      expect(detail.session.available_commands ?? []).toEqual([]);

      await contextButton.click();
      await expect(appPage.getByTestId("session-context-meter")).toBeVisible();
      // The agent never announced compaction, so the rail offers the unadvertised literal instead.
      await expect(compactNow).toHaveText("Send /compact anyway");
      await expect(compactNow).toBeEnabled();
      // Close this rail so the next session's rail owns the only compaction control.
      await contextButton.click();
      await expect(compactNow).toHaveCount(0);
    });

    await test.step("an agent that advertises compact offers it, disabled while a turn streams", async () => {
      const { session, sessionWin, ui } = await openSessionWindow(
        runtime,
        appPage,
        compactionAgent,
        workspace.id
      );
      await promptUntilCompactAdvertised(ui, runtime, workspace.id, session.id);
      const contextButton = sessionWin.getByTestId("composer-context-button");
      await contextButton.click();
      await expect(compactNow).toHaveText("Compact now");
      await expect(compactNow).toBeEnabled();

      await startBlockingTurn(ui, runtime, workspace.id, session.id, compactionHoldPrompt);
      // The control toggles the rail: reopen it only if the turn left it closed.
      if ((await contextButton.getAttribute("aria-pressed")) !== "true")
        await contextButton.click();
      await expect(compactNow).toBeVisible();
      await expect(compactNow).toBeDisabled();

      // End the held turn's session so the daemon teardown has nothing left to cancel.
      const stopResponse = await appPage.request.post(
        runtime.url(sessionAPIPath(workspace.id, session.id, "/stop")),
        { data: { wait: true } }
      );
      expect(stopResponse.status(), await stopResponse.text()).toBe(200);
      expect(await stopResponse.json()).toMatchObject({ session_id: session.id, verified: true });
    });
  });

  test("E2E-001 & E2E-004: Session List quick create, child/grandchild filter, focus return, toolbar/Archived, All projects sort/group, window switch, missing-bucket paging, rename, and manual folder restore", async ({
    appPage,
    browserArtifacts,
    runtime,
  }) => {
    await appPage.setViewportSize({ width: 1440, height: 900 });
    const workspace = await prepareSessionRuntime(runtime, appPage);

    // Seed a second workspace so All projects genuinely spans multiple projects.
    const secondWorkspaceDir = await mkdtemp(path.join(os.tmpdir(), "compozy-e2e004-ws2-"));
    const secondWorkspace = await runtime.resolveWorkspace(secondWorkspaceDir);

    // Seed Priority (Urgent, High, Normal) and Area (Frontend, Backend API).
    const cat0 = await runtime.requestJSON<{ revision: string }>(
      "/api/session-labels?profile=default"
    );
    const prioGrp = await runtime.requestJSON<{ revision: string; group: { id: string } }>(
      "/api/session-labels/edits?profile=default",
      {
        method: "POST",
        body: JSON.stringify({
          op: "create_group",
          expected_revision: cat0.revision,
          name: "Priority",
          mode: "single",
        }),
      }
    );
    const areaGrp = await runtime.requestJSON<{ revision: string; group: { id: string } }>(
      "/api/session-labels/edits?profile=default",
      {
        method: "POST",
        body: JSON.stringify({
          op: "create_group",
          expected_revision: prioGrp.revision,
          name: "Area",
          mode: "multiple",
        }),
      }
    );
    let rev = areaGrp.revision;
    const labelIds: Record<string, string> = {};
    for (const [name, color, group_id] of [
      ["Urgent", "#EF4444", prioGrp.group.id],
      ["High", "#F97316", prioGrp.group.id],
      ["Normal", "#3B82F6", prioGrp.group.id],
      ["Frontend", "#10B981", areaGrp.group.id],
      ["Backend API", "#8B5CF6", areaGrp.group.id],
    ] as const) {
      const res = await runtime.requestJSON<{ revision: string; label: { id: string } }>(
        "/api/session-labels/edits?profile=default",
        {
          method: "POST",
          body: JSON.stringify({
            op: "create_label",
            expected_revision: rev,
            name,
            color,
            group_id,
          }),
        }
      );
      rev = res.revision;
      labelIds[name] = res.label.id;
    }

    const { session: normalRoot, sessionWin } = await openSessionWindow(
      runtime,
      appPage,
      silentContextAgent,
      workspace.id
    );
    const createSess = async (
      name: string,
      opts?: { parent_session_id?: string; workspaceId?: string }
    ) => {
      const res = await runtime.requestJSON<{ session: { id: string } }>(
        "/api/sessions?profile=default",
        {
          method: "POST",
          body: JSON.stringify({
            agent_name: silentContextAgent,
            workspace: opts?.workspaceId ?? workspace.id,
            name,
            ...(opts?.parent_session_id ? { parent_session_id: opts.parent_session_id } : {}),
          }),
        }
      );
      return res.session.id;
    };
    const childId = await createSess("Inspect auth cookies", { parent_session_id: normalRoot.id });
    const grandchildId = await createSess("Check token expiry", { parent_session_id: childId });
    const crowdedRoot = await createSess(
      "Crowded checkout migration with long title and multiple labels"
    );
    await createSess("Crowded child 1", { parent_session_id: crowdedRoot });
    await createSess("Crowded child 2", { parent_session_id: crowdedRoot });
    await createSess("Crowded child 3", { parent_session_id: crowdedRoot });
    // Dedicated single-label root for testing clear-last-label focus fallback.
    const singleLabelRoot = await createSess("Single label focus root");
    // Unlabeled roots across both workspaces so All projects No Priority bucket has >= 3 roots to page.
    const unlabeledWs1 = await createSess("Unlabeled project 1 backlog");
    const unlabeledWs2a = await createSess("Unlabeled project 2 backlog A", {
      workspaceId: secondWorkspace.id,
    });
    const unlabeledWs2b = await createSess("Unlabeled project 2 backlog B", {
      workspaceId: secondWorkspace.id,
    });

    // Assign Normal + Frontend + Backend API to normalRoot, Urgent + Frontend + Backend API to crowdedRoot,
    // and High to singleLabelRoot.
    for (const [sid, adds] of [
      [normalRoot.id, [labelIds.Normal, labelIds.Frontend, labelIds["Backend API"]]],
      [crowdedRoot, [labelIds.Urgent, labelIds.Frontend, labelIds["Backend API"]]],
      [singleLabelRoot, [labelIds.High]],
    ] as const) {
      const cur = await runtime.requestJSON<{ revision: string }>(
        `/api/workspaces/${workspace.id}/sessions/${sid}/labels?profile=default`
      );
      await runtime.requestJSON(
        `/api/workspaces/${workspace.id}/sessions/${sid}/labels?profile=default`,
        {
          method: "PATCH",
          body: JSON.stringify({
            expected_revision: cur.revision,
            catalog_revision: rev,
            add: adds,
          }),
        }
      );
    }

    // Create a session folder and place crowdedRoot inside it for manual folder order restoration (E2E-004).
    const createdFolder = await runtime.requestJSON<{ folder: { id: string; name: string } }>(
      `/api/workspaces/${workspace.id}/session-folders?profile=default`,
      {
        method: "POST",
        body: JSON.stringify({ name: "Release prep" }),
      }
    );
    const folderId = createdFolder.folder.id;
    await runtime.requestJSON(
      `/api/workspaces/${workspace.id}/sessions/${crowdedRoot}/move?profile=default`,
      {
        method: "POST",
        body: JSON.stringify({ folder_id: folderId }),
      }
    );

    await appPage.reload({ waitUntil: "domcontentloaded" });
    const sidebar = sessionWin.getByTestId("session-sidebar");
    await expect(sidebar.getByTestId(`session-sidebar-session-${normalRoot.id}`)).toBeVisible();
    await expect(sidebar.getByTestId(`session-sidebar-folder-${folderId}`)).toBeVisible();
    await expect(sidebar.getByTestId(`session-sidebar-session-${crowdedRoot}`)).toBeVisible();

    // Set Sort by → Manual in project scope so we have an active manual folder order to restore later.
    await sidebar.getByTestId("session-sidebar-view-options-trigger").click();
    await appPage.getByTestId("session-sidebar-sort-manual").click();
    await appPage.keyboard.press("Escape");

    // E2E-001: unchanged toolbar actions (Archived beside Later and Pinned, no global Labels button) + footer.
    await expect(sidebar.getByTestId("session-sidebar-archived")).toBeVisible();
    await expect(sidebar.getByTestId("session-sidebar-later")).toBeVisible();
    await expect(sidebar.getByTestId("session-sidebar-pinned-shelf")).toBeVisible();
    await expect(sidebar.getByRole("button", { name: /^Labels$/i })).toHaveCount(0);
    await expect(sidebar.getByTestId("session-sidebar-totals")).toBeVisible();

    // Reach Archived beside Later and Pinned with active sessions present, then return to Active.
    await sidebar.getByTestId("session-sidebar-archived").click();
    await expect(sidebar.getByTestId("session-sidebar-archived")).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    await sidebar.getByTestId("session-sidebar-archived").click();
    await expect(sidebar.getByTestId("session-sidebar-archived")).toHaveAttribute(
      "aria-pressed",
      "false"
    );

    // The labels can already fit one pill at the default width. Exercise the narrow rail too.
    const handle = sessionWin.getByRole("separator", { name: "Resize sessions sidebar" });
    const marksBtn = sidebar.locator(`#session-label-marks-${normalRoot.id}`);
    for (let step = 0; step < 8; step += 1) {
      const text = (await marksBtn.textContent()) ?? "";
      const width = (await sidebar.boundingBox())?.width;
      if (width !== undefined && width <= 330 && text.includes("Normal") && text.includes("+2"))
        break;
      const handleBox = await handle.boundingBox();
      if (!handleBox) throw new Error("The sessions sidebar has no resize handle.");
      await appPage.mouse.move(
        handleBox.x + handleBox.width / 2,
        handleBox.y + handleBox.height / 2
      );
      await appPage.mouse.down();
      await appPage.mouse.move(
        handleBox.x + handleBox.width / 2 - 16,
        handleBox.y + handleBox.height / 2,
        { steps: 4 }
      );
      await appPage.mouse.up();
    }
    const resizedBox = await sidebar.boundingBox();
    expect(resizedBox?.width).toBeLessThanOrEqual(330);
    await expect(marksBtn).toContainText("Normal");
    await expect(marksBtn).toContainText("+2");
    await expect(marksBtn).not.toContainText("Frontend");
    await expect(marksBtn).toHaveAttribute("aria-label", /Normal.*Frontend.*Backend API/i);

    const normalRow = sidebar.getByTestId(`session-sidebar-session-${normalRoot.id}`);
    const rowBox = await normalRow.boundingBox();
    expect(rowBox?.height ?? 0).toBeLessThanOrEqual(88);
    await expect(sidebar.getByTestId(`session-sidebar-thread-toggle-${crowdedRoot}`)).toBeVisible();

    // Open root picker from inline marks, quick-create Release, press Escape, confirm focus returns to marks.
    await marksBtn.click();
    const searchInput = appPage.getByPlaceholder("Search labels…");
    await expect(searchInput).toBeVisible();
    await searchInput.fill("Release");
    await appPage.getByRole("button", { name: /Create “Release”/i }).click();
    await appPage.getByRole("button", { name: /Create and apply/i }).click();
    await expect(marksBtn).toHaveAttribute("aria-label", /Release/i);
    await appPage.keyboard.press("Escape");
    await expect(appPage.getByTestId("session-label-picker")).toHaveCount(0);
    await expect(marksBtn).toBeFocused();

    // Clearing the last label on singleLabelRoot unmounts its marks button and returns focus
    // to the row actions fallback after Escape.
    const singleMarks = sidebar.locator(`#session-label-marks-${singleLabelRoot}`);
    await expect(singleMarks).toBeVisible();
    await singleMarks.click();
    const singlePicker = appPage.getByTestId("session-label-picker");
    await expect(singlePicker).toBeVisible();
    await singlePicker.getByRole("button", { name: "Clear Priority" }).click();
    await expect(singleMarks).toHaveCount(0);
    await appPage.keyboard.press("Escape");
    await expect(singlePicker).toHaveCount(0);
    await expect(sidebar.getByTestId(`session-row-actions-${singleLabelRoot}`)).toBeFocused();

    // Open Labels from Filter, check keyboard access to HelpTip, apply Release filter, verify chip clarity.
    await sidebar.getByTestId("session-sidebar-filter-trigger").click();
    await appPage.getByRole("option", { name: "Labels", exact: true }).click();
    const filterPanel = appPage.getByTestId("session-label-filter-panel");
    const filterHelp = filterPanel.getByRole("button", { name: "How label filters work" });
    await filterHelp.focus();
    await expect(filterHelp).toBeFocused();
    await appPage.keyboard.press("Enter");
    await expect(appPage.getByText(/Match any selected label within a group/i)).toBeVisible();
    await appPage.keyboard.press("Escape");

    const releaseFilter = filterPanel.getByRole("checkbox", { name: /^Release\b/ });
    await expect(releaseFilter).toBeVisible();
    await releaseFilter.click();
    await appPage.keyboard.press("Escape");
    await appPage.keyboard.press("Escape");
    await expect(sidebar.getByTestId("session-sidebar-filter-chips")).toContainText("Release");
    await expect(sidebar.getByTestId(`session-sidebar-session-${normalRoot.id}`)).toBeVisible();
    await expect(sidebar.getByTestId(`session-sidebar-session-${crowdedRoot}`)).toHaveCount(0);

    // Expand nested child and grandchild under the active Release filter, open the child, then clear.
    const normalThread = sidebar.getByTestId(`session-sidebar-thread-${normalRoot.id}`);
    const normalChildToggle = normalThread.getByRole("button", { name: /child session/i });
    await expect(normalChildToggle).toBeVisible();
    if ((await normalChildToggle.getAttribute("aria-expanded")) !== "true") {
      await normalChildToggle.click();
    }
    await expect(normalThread.getByTestId(`session-sidebar-session-${childId}`)).toBeVisible();
    await expect(normalThread.getByTestId(`session-sidebar-session-${grandchildId}`)).toBeVisible();
    // Child row carries no independent label marks.
    await expect(sidebar.locator(`#session-label-marks-${childId}`)).toHaveCount(0);
    await normalThread.getByTestId(`session-sidebar-session-${childId}`).click();
    const childWin = sessionWindow(appPage, childId);
    await expect(childWin).toBeVisible({ timeout: 20_000 });
    const childSidebar = childWin.getByTestId("session-sidebar");
    // Clear the Release filter from the active window and confirm crowdedRoot returns.
    await childSidebar.getByTestId("session-sidebar-filter-clear").click();
    await expect(childSidebar.getByTestId(`session-sidebar-session-${crowdedRoot}`)).toBeVisible();

    // Reach Archived when an active filter matches zero active sessions (empty active view).
    await childSidebar.getByTestId("session-sidebar-filter-trigger").click();
    await appPage.getByRole("option", { name: "Labels", exact: true }).click();
    await appPage
      .getByTestId("session-label-filter-panel")
      .getByRole("checkbox", { name: /^High\b/ })
      .click();
    await appPage.keyboard.press("Escape");
    await appPage.keyboard.press("Escape");
    await expect(childSidebar.getByTestId("session-sidebar-filter-empty")).toBeVisible();
    await childSidebar.getByTestId("session-sidebar-archived").click();
    await expect(childSidebar.getByTestId("session-sidebar-archived")).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    await childSidebar.getByTestId("session-sidebar-archived").click();
    await childSidebar.getByTestId("session-sidebar-filter-clear").click();
    await expect(childSidebar.getByTestId(`session-sidebar-session-${crowdedRoot}`)).toBeVisible();

    // E2E-004: Switch to All projects, sort & group by Labels (Priority), page the missing bucket,
    // switch between two independently configured windows, reload after rename, and restore manual folder order.
    const missingBucketRoute = async (route: import("@playwright/test").Route) => {
      const url = new URL(route.request().url());
      if (
        url.pathname === "/api/sessions" &&
        route.request().method() === "GET" &&
        url.searchParams.get("label_bucket") === "none"
      ) {
        url.searchParams.set("limit", "2");
        await route.continue({ url: url.toString() });
        return;
      }
      await route.fallback();
    };
    await appPage.route("**/api/sessions**", missingBucketRoute);

    try {
      await setGlobalScope(appPage, true);

      // All projects owns the `global` desktop partition: open two independent session windows
      // there so we verify All projects sorting/grouping, missing-bucket paging, and window switching.
      const wmBase = "/api/workspaces/global/window-manager";
      const openGlobalSessionTab = async (tabWindowId: string, targetSessionId: string) => {
        const snap = await runtime.requestJSON<{ revision: number }>(wmBase);
        await runtime.requestJSON(`${wmBase}/commands`, {
          method: "POST",
          body: JSON.stringify({
            workspace_id: "global",
            command_id: "window.open",
            expected_revision: snap.revision,
            actor: { kind: "e2e", id: "session-hardening" },
            origin: "web-e2e",
            payload: {
              window: {
                id: tabWindowId,
                app: "session",
                instance_key: targetSessionId,
                route: {
                  pathname: sessionPath(silentContextAgent, targetSessionId),
                  search: {},
                },
                desktop_id: "desktop-default",
              },
            },
          }),
        });
      };

      const win1Id = `e2e004-win1-${normalRoot.id}`;
      const win2Id = `e2e004-win2-${crowdedRoot}`;
      await openGlobalSessionTab(win1Id, normalRoot.id);
      await openGlobalSessionTab(win2Id, crowdedRoot);

      const tab1 = appPage
        .getByTestId("os-tab-bar")
        .locator(`[role="tab"][data-lead-window-id="${win1Id}"]`);
      const tab2 = appPage
        .getByTestId("os-tab-bar")
        .locator(`[role="tab"][data-lead-window-id="${win2Id}"]`);
      await expect(tab1).toBeVisible({ timeout: 20_000 });
      await expect(tab2).toBeVisible({ timeout: 20_000 });
      await tab1.click();

      const win1 = sessionWindow(appPage, normalRoot.id);
      await expect(win1).toBeVisible({ timeout: 20_000 });
      const win1Sidebar = win1.getByTestId("session-sidebar");

      const openViewOptions = async (sidebar: ReturnType<typeof appPage.getByTestId>) => {
        const trigger = sidebar.getByTestId("session-sidebar-view-options-trigger");
        if ((await trigger.getAttribute("aria-expanded")) !== "true") {
          await trigger.click();
        }
        await expect(trigger).toHaveAttribute("aria-expanded", "true");
      };
      const closeViewOptions = async (sidebar: ReturnType<typeof appPage.getByTestId>) => {
        const trigger = sidebar.getByTestId("session-sidebar-view-options-trigger");
        for (let attempt = 0; attempt < 3; attempt++) {
          if ((await trigger.getAttribute("aria-expanded")) === "false") break;
          await appPage.keyboard.press("Escape");
        }
        await expect(trigger).toHaveAttribute("aria-expanded", "false");
      };

      await openViewOptions(win1Sidebar);
      await appPage.getByTestId("session-sidebar-group-by-label-area").click();
      await closeViewOptions(win1Sidebar);
      const areaRow = (value: string) =>
        win1Sidebar
          .getByTestId(`session-sidebar-label-section-${labelIds[value]}`)
          .getByTestId(`session-sidebar-session-${crowdedRoot}`);
      for (const value of ["Frontend", "Backend API"]) {
        await expect(areaRow(value)).toBeVisible();
        await expect(
          win1Sidebar.getByTestId(`session-sidebar-label-section-count-${labelIds[value]}`)
        ).toHaveText("2");
      }
      await expect(win1Sidebar.getByTestId("session-sidebar-label-section-count-none")).toHaveText(
        "4"
      );
      const secondMarks = win1Sidebar
        .getByTestId(`session-sidebar-label-section-${labelIds["Backend API"]}`)
        .getByTestId(`session-sidebar-labels-marks-${crowdedRoot}`);
      await secondMarks.click();
      await expect(appPage.getByTestId("session-label-picker")).toBeVisible();
      await appPage.keyboard.press("Escape");
      await expect(secondMarks).toBeFocused();
      await areaRow("Backend API").click({ modifiers: ["ControlOrMeta"] });
      await expect(areaRow("Backend API")).toHaveAttribute("aria-pressed", "true");
      await expect(areaRow("Frontend")).toHaveAttribute("aria-pressed", "false");
      await areaRow("Backend API").click();

      // Sort by → Labels → Priority AND Group by → Priority in All projects.
      await openViewOptions(win1Sidebar);
      const sortLabelsTrigger = appPage.getByTestId("session-sidebar-sort-labels");
      await expect(sortLabelsTrigger).toBeVisible();
      await sortLabelsTrigger.click();
      const sortPriorityItem = appPage.getByTestId("session-sidebar-sort-label-priority");
      if (!(await sortPriorityItem.isVisible().catch(() => false))) {
        await sortLabelsTrigger.hover();
        await appPage.keyboard.press("ArrowRight");
      }
      await expect(sortPriorityItem).toBeVisible();
      const labelSortReq = appPage.waitForResponse(response => {
        const url = new URL(response.url());
        return (
          url.pathname === "/api/sessions" &&
          Boolean(url.searchParams.get("label_sort_group")) &&
          response.ok()
        );
      });
      await sortPriorityItem.click();
      await labelSortReq;
      await closeViewOptions(win1Sidebar);

      await openViewOptions(win1Sidebar);
      const groupByPriorityItem = appPage.getByTestId("session-sidebar-group-by-label-priority");
      await expect(groupByPriorityItem).toBeVisible();
      const bucketHeadReq = appPage.waitForResponse(response => {
        const url = new URL(response.url());
        return (
          url.pathname === "/api/sessions" &&
          url.searchParams.get("label_group_by") === prioGrp.group.id &&
          !url.searchParams.get("label_bucket") &&
          url.searchParams.get("limit") === "1" &&
          response.ok()
        );
      });
      await groupByPriorityItem.click();
      await bucketHeadReq;
      await closeViewOptions(win1Sidebar);

      const urgentSection = win1Sidebar.getByTestId(
        `session-sidebar-label-section-${labelIds.Urgent}`
      );
      const normalSection = win1Sidebar.getByTestId(
        `session-sidebar-label-section-${labelIds.Normal}`
      );
      const noneSection = win1Sidebar.getByTestId("session-sidebar-label-section-none");
      await expect(urgentSection).toBeVisible();
      await expect(normalSection).toBeVisible();
      await expect(noneSection).toBeVisible();
      // Empty High bucket must stay hidden in List mode using exact server label_buckets.
      await expect(
        win1Sidebar.getByTestId(`session-sidebar-label-section-${labelIds.High}`)
      ).toHaveCount(0);

      const chooseFold = async (choice: "collapsed" | "groups" | "expanded") => {
        await win1Sidebar.getByTestId("session-sidebar-fold-trigger").click();
        await appPage.getByTestId(`session-sidebar-fold-${choice}`).click();
      };
      const urgentToggle = urgentSection.getByRole("button", { name: /^Urgent,/ });
      const noneToggle = noneSection.getByRole("button", { name: /^No Priority,/ });
      await chooseFold("collapsed");
      await expect(urgentToggle).toHaveAttribute("aria-expanded", "false");
      await expect(noneToggle).toHaveAttribute("aria-expanded", "false");
      await browserArtifacts.captureScreenshot("session-labels-list-collapsed", appPage);
      await urgentToggle.click();
      await expect(urgentToggle).toHaveAttribute("aria-expanded", "true");
      await expect(noneToggle).toHaveAttribute("aria-expanded", "false");
      await chooseFold("groups");
      await expect(noneToggle).toHaveAttribute("aria-expanded", "true");
      await urgentToggle.click();
      await expect(urgentToggle).toHaveAttribute("aria-expanded", "false");
      await chooseFold("expanded");
      await expect(urgentToggle).toHaveAttribute("aria-expanded", "true");

      // Page the missing bucket (No Priority) across both workspaces with real cursor continuation.
      const missingLoadMore = noneSection.getByRole("button", { name: "Load more" });
      await expect(missingLoadMore).toBeVisible();
      const missingNextPage = appPage.waitForResponse(response => {
        const url = new URL(response.url());
        return (
          url.pathname === "/api/sessions" &&
          url.searchParams.get("label_bucket") === "none" &&
          Boolean(url.searchParams.get("cursor")) &&
          response.ok()
        );
      });
      await missingLoadMore.click();
      await missingNextPage;
      await expect(
        noneSection.getByTestId(`session-sidebar-session-${unlabeledWs1}`)
      ).toBeVisible();
      await expect(
        noneSection.getByTestId(`session-sidebar-session-${unlabeledWs2a}`)
      ).toBeVisible();
      await expect(
        noneSection.getByTestId(`session-sidebar-session-${unlabeledWs2b}`)
      ).toBeVisible();

      // Switch to Window 2 under All projects: independent per-window label view (NOT grouped by Priority).
      await tab2.click();
      const win2 = sessionWindow(appPage, crowdedRoot);
      await expect(win2).toBeVisible();
      const win2Sidebar = win2.getByTestId("session-sidebar");
      await expect(
        win2Sidebar.getByTestId(`session-sidebar-label-section-${labelIds.Urgent}`)
      ).toHaveCount(0);

      // Switch back to Window 1 and confirm its Priority grouping remained intact.
      await tab1.click();
      await expect(win1).toBeVisible();
      await expect(urgentSection).toBeVisible();

      // Rename Urgent -> Critical via API, reload, and verify restored choices follow definition IDs.
      const catBeforeRename = await runtime.requestJSON<{ revision: string }>(
        "/api/session-labels?profile=default"
      );
      await runtime.requestJSON("/api/session-labels/edits?profile=default", {
        method: "POST",
        body: JSON.stringify({
          op: "update_label",
          expected_revision: catBeforeRename.revision,
          label_id: labelIds.Urgent,
          name: "Critical",
        }),
      });
      await appPage.reload({ waitUntil: "domcontentloaded" });
      await expect(
        win1Sidebar.getByTestId(`session-sidebar-label-section-${labelIds.Urgent}`)
      ).toContainText("Critical");
      await browserArtifacts.captureScreenshot("session-labels-list-grouped-desktop-dark", appPage);

      // Return to project scope: override grouping to Priority, then restore manual folder order
      // (Group by → None, Sort by → Manual) and verify the Release prep folder and member return.
      await setGlobalScope(appPage, false);
      const projSidebar = sessionWindow(appPage, childId).getByTestId("session-sidebar");
      await openViewOptions(projSidebar);
      await appPage.getByTestId("session-sidebar-group-by-label-priority").click();
      await closeViewOptions(projSidebar);
      await expect(
        projSidebar.getByTestId(`session-sidebar-label-section-${labelIds.Urgent}`)
      ).toContainText("Critical");

      await openViewOptions(projSidebar);
      await appPage.getByTestId("session-sidebar-group-by-none").click();
      await closeViewOptions(projSidebar);
      await openViewOptions(projSidebar);
      await appPage.getByTestId("session-sidebar-sort-manual").click();
      await closeViewOptions(projSidebar);
      await expect(projSidebar.getByTestId(`session-sidebar-folder-${folderId}`)).toBeVisible();
      await expect(
        projSidebar
          .getByTestId(`session-sidebar-folder-${folderId}`)
          .getByTestId(`session-sidebar-session-${crowdedRoot}`)
      ).toBeVisible();
    } finally {
      if (!appPage.isClosed()) {
        await appPage.unroute("**/api/sessions**", missingBucketRoute);
      }
    }
  });

  test("E2E-007 (S5 live CLI + two windows): runs first-label CLI transcript, child 409 refusal, two-window live SSE sync, rename, and order persistence", async ({
    appPage,
    context,
    browserArtifacts,
    runtime,
  }) => {
    await appPage.setViewportSize({ width: 1440, height: 900 });
    const workspace = await prepareSessionRuntime(runtime, appPage);
    const cli = runtime.paths?.cliShim;
    if (!cli) throw new Error("E2E-007 requires isolated runtime cliShim");

    const strippedEnv: NodeJS.ProcessEnv = {};
    for (const [k, v] of Object.entries(process.env)) {
      if (!k.startsWith("COMPOZY_")) strippedEnv[k] = v;
    }
    const cliEnv: NodeJS.ProcessEnv = {
      ...strippedEnv,
      COMPOZY_HOME: runtime.paths!.homeDir,
      COMPOZY_CONFIG: runtime.paths!.configFile,
      COMPOZY_SOCKET: runtime.paths!.daemonSocket,
      HOME: runtime.paths!.operatorHomeDir,
    };
    const runCLI = async (args: string[]) => {
      const { stdout } = await execFileAsync(cli, args, {
        cwd: runtime.paths!.workspaceDir,
        env: cliEnv,
      });
      return JSON.parse(stdout) as Record<string, unknown>;
    };

    const { session: firstRoot, sessionWin } = await openSessionWindow(
      runtime,
      appPage,
      silentContextAgent,
      workspace.id
    );
    const secondRootRes = await runtime.requestJSON<{ session: { id: string } }>(
      "/api/sessions?profile=default",
      {
        method: "POST",
        body: JSON.stringify({
          agent_name: silentContextAgent,
          workspace: workspace.id,
          name: "Second live root",
        }),
      }
    );
    const secondRoot = secondRootRes.session.id;

    // Open a second browser window on the same project!
    const secondPage = await context.newPage();
    await secondPage.setViewportSize({ width: 1440, height: 900 });
    await secondPage.goto(appPage.url(), { waitUntil: "domcontentloaded" });
    const sidebar1 = sessionWin.getByTestId("session-sidebar");
    const sidebar2 = secondPage.getByTestId("session-sidebar").first();
    await expect(sidebar1.getByTestId(`session-sidebar-session-${firstRoot.id}`)).toBeVisible();
    await expect(sidebar2.getByTestId(`session-sidebar-session-${firstRoot.id}`)).toBeVisible();

    // Step 1: Exact _dx.md first-label CLI transcript against real issued IDs!
    const emptyList = await runCLI(["session", "label", "list", "-o", "json"]);
    expect(emptyList.labels ?? []).toEqual([]);

    const created = (await runCLI(["session", "label", "create", "Release", "-o", "json"])) as {
      label: { id: string; name: string };
    };
    const releaseId = created.label.id;
    expect(created.label.name).toBe("Release");

    const beforeAssign = (await runCLI([
      "session",
      "labels",
      "get",
      firstRoot.id,
      "-o",
      "json",
    ])) as { revision: string; label_ids: string[] };
    expect(beforeAssign.label_ids ?? []).toEqual([]);

    const afterAssign = (await runCLI([
      "session",
      "labels",
      "update",
      firstRoot.id,
      "--add",
      releaseId,
      "-o",
      "json",
    ])) as { revision: string; label_ids: string[] };
    expect(afterAssign.revision).not.toBe(beforeAssign.revision);
    expect(afterAssign.label_ids).toContain(releaseId);

    const listed = (await runCLI([
      "session",
      "list",
      "--label",
      releaseId,
      "--label-view",
      "threads",
      "--limit",
      "1",
      "-o",
      "json",
    ])) as { sessions: Array<{ id: string }>; page: { has_more: boolean } };
    expect(listed.sessions.map(s => s.id)).toContain(firstRoot.id);
    expect(listed.page.has_more).toBe(false);

    // Step 2: Verify BOTH windows observe Release live WITHOUT reloading!
    await expect(sidebar1.locator(`#session-label-marks-${firstRoot.id}`)).toContainText("Release");
    await expect(sidebar2.locator(`#session-label-marks-${firstRoot.id}`)).toContainText("Release");

    // Step 3: Spawn a child and verify CLI update on child exits non-zero with session_label_root_required.
    const childRes = await runtime.requestJSON<{ session: { id: string } }>(
      "/api/sessions?profile=default",
      {
        method: "POST",
        body: JSON.stringify({
          agent_name: silentContextAgent,
          workspace: workspace.id,
          name: "Spawned child verification",
          parent_session_id: firstRoot.id,
        }),
      }
    );
    const childId = childRes.session.id;
    let childErrOut = "";
    try {
      await execFileAsync(
        cli,
        ["session", "labels", "update", childId, "--add", releaseId, "-o", "json"],
        {
          cwd: runtime.paths!.workspaceDir,
          env: cliEnv,
        }
      );
    } catch (err) {
      const e = err as { stderr?: string; stdout?: string; code?: number };
      expect(e.code).toBe(1);
      childErrOut = `${e.stdout ?? ""}\n${e.stderr ?? ""}`;
    }
    expect(childErrOut).toContain("session_label_root_required");

    // Root's revision stayed unchanged after child refusal.
    const revAfterChild = (await runCLI([
      "session",
      "labels",
      "get",
      firstRoot.id,
      "-o",
      "json",
    ])) as { revision: string };
    expect(revAfterChild.revision).toBe(afterAssign.revision);

    // Step 4: Rename Release in Settings on window 2 -> window 1 updates live!
    await secondPage.goto(runtime.url("/settings/labels"), { waitUntil: "domcontentloaded" });
    await expect(secondPage.getByRole("button", { name: "Edit Release" })).toBeVisible();
    await secondPage.getByRole("button", { name: "Edit Release" }).click();
    await secondPage.getByPlaceholder("Label name").fill("Launch");
    await secondPage.getByRole("button", { name: "Save changes" }).click();
    await expect(secondPage.getByRole("button", { name: "Edit Launch" })).toBeVisible();

    await expect(sidebar1.locator(`#session-label-marks-${firstRoot.id}`)).toContainText("Launch");
    await browserArtifacts.captureScreenshot("e2e-007-live-cli-two-windows", appPage);

    expect(secondRoot).toBeTruthy();
    await secondPage.close();
  });

  test("Initial /sessions without a selected session mounts label picker host for inline marks, row menu, Escape focus, and Manage labels", async ({
    appPage,
    browserArtifacts,
    runtime,
  }) => {
    await appPage.setViewportSize({ width: 1440, height: 900 });
    const workspace = await prepareSessionRuntime(runtime, appPage);

    // Seed Priority (Urgent, Normal) and one labeled root without opening any session window.
    const cat0 = await runtime.requestJSON<{ revision: string }>(
      "/api/session-labels?profile=default"
    );
    const prio = await runtime.requestJSON<{ revision: string; group: { id: string } }>(
      "/api/session-labels/edits?profile=default",
      {
        method: "POST",
        body: JSON.stringify({
          op: "create_group",
          expected_revision: cat0.revision,
          name: "Priority",
          mode: "single",
        }),
      }
    );
    const urgent = await runtime.requestJSON<{ revision: string; label: { id: string } }>(
      "/api/session-labels/edits?profile=default",
      {
        method: "POST",
        body: JSON.stringify({
          op: "create_label",
          expected_revision: prio.revision,
          name: "Urgent",
          color: "#EF4444",
          group_id: prio.group.id,
        }),
      }
    );
    const normal = await runtime.requestJSON<{ revision: string; label: { id: string } }>(
      "/api/session-labels/edits?profile=default",
      {
        method: "POST",
        body: JSON.stringify({
          op: "create_label",
          expected_revision: urgent.revision,
          name: "Normal",
          color: "#3B82F6",
          group_id: prio.group.id,
        }),
      }
    );
    const createdRoot = await runtime.requestJSON<{ session: { id: string } }>(
      "/api/sessions?profile=default",
      {
        method: "POST",
        body: JSON.stringify({
          agent_name: silentContextAgent,
          workspace: workspace.id,
          name: "Initial empty window root",
        }),
      }
    );
    const rootId = createdRoot.session.id;
    const rootLabels = await runtime.requestJSON<{ revision: string }>(
      `/api/workspaces/${workspace.id}/sessions/${rootId}/labels?profile=default`
    );
    await runtime.requestJSON(
      `/api/workspaces/${workspace.id}/sessions/${rootId}/labels?profile=default`,
      {
        method: "PATCH",
        body: JSON.stringify({
          expected_revision: rootLabels.revision,
          catalog_revision: normal.revision,
          add: [urgent.label.id],
        }),
      }
    );

    // Navigate directly to /sessions without selecting any row (mounts SessionWindowEmpty).
    await appPage.goto(runtime.url("/sessions"), { waitUntil: "domcontentloaded" });
    await expect(appPage.getByTestId("session-window-empty")).toBeVisible({ timeout: 20_000 });

    const sidebar = appPage.getByTestId("session-sidebar");
    const row = sidebar.getByTestId(`session-sidebar-session-${rootId}`);
    await expect(row).toBeVisible({ timeout: 20_000 });

    // 1. Inline root marks stay editable ("Edit labels, ..."), click opens picker with right owner,
    //    editing works, and Escape closes picker while returning focus to the marks button.
    const marksBtn = sidebar.locator(`#session-label-marks-${rootId}`);
    await expect(marksBtn).toBeVisible();
    await expect(marksBtn).toHaveAttribute("aria-label", /^Edit labels,.*Priority.*Urgent/i);
    await marksBtn.click();

    const picker = appPage.getByTestId("session-label-picker");
    await expect(picker).toBeVisible();
    await expect(picker).toContainText(/default/i);
    await expect(picker).toContainText("Urgent");
    await expect(picker).toContainText("Normal");

    await picker.getByRole("radio", { name: /Normal/i }).click();
    await expect(marksBtn).toHaveAttribute("aria-label", /^Edit labels,.*Priority.*Normal/i);

    await appPage.keyboard.press("Escape");
    await expect(picker).toHaveCount(0);
    await expect(marksBtn).toBeFocused();
    // Still on the empty /sessions window (no session selected).
    await expect(appPage.getByTestId("session-window-empty")).toBeVisible();

    // 2. Row overflow menu includes "Labels…", opens picker, and "Manage labels" opens Settings -> Labels
    //    on the same initiating owner (local / default).
    await row.hover();
    const rowMenuBtn = sidebar.getByTestId(`session-row-actions-${rootId}`);
    await rowMenuBtn.click();
    const labelsMenuItem = appPage.getByRole("menuitem", { name: /^Labels/i });
    await expect(labelsMenuItem).toBeVisible();
    await labelsMenuItem.click();

    await expect(picker).toBeVisible();
    const manageLabelsBtn = picker.getByRole("button", { name: /Manage labels/i });
    await expect(manageLabelsBtn).toBeVisible();
    await manageLabelsBtn.click();

    const settingsWin = appPage.getByRole("region", { name: "Settings window" });
    await expect(settingsWin).toBeVisible({ timeout: 20_000 });
    await expect(settingsWin.getByRole("combobox", { name: "Computer" })).toHaveValue("local");
    await expect(settingsWin.getByRole("combobox", { name: "Profile" })).toHaveValue("default");
    await expect(settingsWin.getByRole("button", { name: "Priority", exact: true })).toBeVisible();
    await expect(settingsWin.getByRole("button", { name: "Edit Urgent" })).toBeVisible();
    await expect(appPage).toHaveURL(/\/settings\/labels/);
    await browserArtifacts.captureScreenshot("e2e-empty-sessions-manage-labels", appPage);
  });

  test("a list drag reorders a session and moves it into a folder, and both survive a reload", async ({
    appPage,
    runtime,
  }) => {
    await appPage.setViewportSize({ width: 1440, height: 900 });
    const workspace = await prepareSessionRuntime(runtime, appPage);
    const first = await createNamedSession(runtime, workspace.id, "Drag first");
    const second = await createNamedSession(runtime, workspace.id, "Drag second");
    const { folder } = await runtime.requestJSON<{ folder: { id: string } }>(
      `/api/workspaces/${workspace.id}/session-folders?profile=default`,
      { method: "POST", body: JSON.stringify({ name: "Drag target" }) }
    );
    const opened = await openSessionWindow(runtime, appPage, silentContextAgent, workspace.id);
    const ids = [first, second, opened.session.id];
    const sidebar = opened.sessionWin.getByTestId("session-sidebar");
    const root = sidebar.getByTestId("session-sidebar-root");
    const row = (id: string) => sidebar.getByTestId(`session-sidebar-session-${id}`);
    const served = async () => {
      const page = await runtime.requestJSON<{
        sessions: Array<{ id: string; folder_id?: string | null }>;
      }>(`/api/workspaces/${workspace.id}/sessions?profile=default&sort=manual`);
      return page.sessions
        .filter(session => ids.includes(session.id))
        .map(session => ({ id: session.id, folder: session.folder_id ?? null }));
    };

    // Rows reorder only under the Manual sort. The reload makes the first drag start from it.
    await sidebar.getByTestId("session-sidebar-view-options-trigger").click();
    await appPage.getByTestId("session-sidebar-sort-manual").click();
    await appPage.keyboard.press("Escape");
    await appPage.reload({ waitUntil: "domcontentloaded" });
    await expect.poll(() => drawnSessionOrder(root, ids)).toHaveLength(3);
    const [top, middle, last] = (await drawnSessionOrder(root, ids)) as [string, string, string];

    // The top edge of a row means "before it". Its middle third would nest the session instead.
    const topRow = sidebar
      .locator('[data-slot="session-list-row"]')
      .filter({ has: appPage.getByTestId(`session-sidebar-session-${top}`) });
    await row(last).dragTo(topRow, { targetPosition: { x: 80, y: 3 } });
    const reordered = [last, top, middle];
    await expect.poll(() => drawnSessionOrder(root, ids)).toEqual(reordered);
    await expect.poll(served).toEqual(reordered.map(id => ({ id, folder: null })));
    await appPage.reload({ waitUntil: "domcontentloaded" });
    await expect.poll(() => drawnSessionOrder(root, ids)).toEqual(reordered);

    const folderZone = sidebar.getByTestId(`session-sidebar-folder-${folder.id}`);
    await row(top).dragTo(sidebar.getByTestId(`session-sidebar-folder-${folder.id}-header`));
    await expect.poll(() => drawnSessionOrder(folderZone, ids)).toEqual([top]);
    await expect
      .poll(async () => (await served()).find(session => session.id === top)?.folder)
      .toBe(folder.id);
    await appPage.reload({ waitUntil: "domcontentloaded" });
    await expect.poll(() => drawnSessionOrder(folderZone, ids)).toEqual([top]);
    await expect.poll(() => drawnSessionOrder(root, ids)).toEqual([last, middle]);
  });

  test("an open row menu stays open and acts on its own session while the list refreshes", async ({
    appPage,
    runtime,
  }) => {
    await appPage.setViewportSize({ width: 1440, height: 900 });
    const workspace = await prepareSessionRuntime(runtime, appPage);
    const target = await createNamedSession(runtime, workspace.id, "Menu target");
    const neighbor = await createNamedSession(runtime, workspace.id, "Menu neighbor");
    const { sessionWin, ui } = await openSessionWindow(
      runtime,
      appPage,
      silentContextAgent,
      workspace.id
    );
    const sidebar = sessionWin.getByTestId("session-sidebar");
    const row = (id: string) => sidebar.getByTestId(`session-sidebar-session-${id}`);
    await expect(row(target)).toBeVisible();
    await expect(row(neighbor)).toBeVisible();

    await row(target).hover();
    await ui.sessionRowActions(target).click();
    const rename = ui.sessionRowMenuItem("rename", target);
    await expect(rename).toBeVisible();

    // The list refreshes under the open menu: one row changes and a new row moves the target down.
    await runtime.requestJSON(`${sessionAPIPath(workspace.id, neighbor)}?profile=default`, {
      method: "PATCH",
      body: JSON.stringify({ name: "Menu neighbor renamed" }),
    });
    const added = await createNamedSession(runtime, workspace.id, "Menu newcomer");
    await expect(row(neighbor)).toContainText("Menu neighbor renamed");
    await expect
      .poll(() => drawnSessionOrder(sidebar, [added, neighbor, target]))
      .toEqual([added, neighbor, target]);

    await expect(rename).toBeVisible();
    await rename.click();
    await expect(appPage.getByTestId("session-rename-name")).toHaveValue("Menu target");
    await appPage.getByTestId("session-rename-name").fill("Menu target renamed");
    await appPage.getByTestId("session-rename-confirm").click();
    await expect(appPage.getByTestId("session-rename-dialog")).toHaveCount(0);
    await expect(row(target)).toContainText("Menu target renamed");
    const names = await Promise.all(
      [target, neighbor, added].map(async id => {
        const { session } = await runtime.requestJSON<{ session: { name?: string } }>(
          `${sessionAPIPath(workspace.id, id)}?profile=default`
        );
        return session.name;
      })
    );
    expect(names).toEqual(["Menu target renamed", "Menu neighbor renamed", "Menu newcomer"]);
  });

  test("the first open of Clean up history counts the archive, and Cancel returns the focus and deletes nothing", async ({
    appPage,
    runtime,
  }) => {
    await appPage.setViewportSize({ width: 1440, height: 900 });
    const workspace = await prepareSessionRuntime(runtime, appPage);
    const archived = await createNamedSession(runtime, workspace.id, "Archived for cleanup");
    await runtime.requestJSON(
      `${sessionAPIPath(workspace.id, archived, "/archive")}?profile=default&stop=true`,
      { method: "POST" }
    );
    const { sessionWin } = await openSessionWindow(
      runtime,
      appPage,
      silentContextAgent,
      workspace.id
    );
    const sidebar = sessionWin.getByTestId("session-sidebar");
    await sidebar.getByTestId("session-sidebar-archived").click();
    await expect(sidebar.getByTestId(`session-sidebar-session-${archived}`)).toBeVisible();

    const open = sidebar.getByTestId("session-sidebar-archived-cleanup-open");
    const dialog = appPage.getByTestId("archived-cleanup-dialog");
    await expect(dialog).toHaveCount(0);
    await open.click();
    await expect(dialog).toBeVisible();
    // The default range keeps a session archived today. "Any time" counts it.
    await expect(dialog.getByTestId("archived-cleanup-preview")).toContainText("Nothing to delete");
    await expect(dialog.getByTestId("archived-cleanup-confirm")).toBeDisabled();
    await dialog.getByTestId("archived-cleanup-range-all").click();
    await expect(dialog.getByTestId("archived-cleanup-confirm")).toBeEnabled();
    await expect(dialog.getByTestId("archived-cleanup-confirm")).toContainText("1");

    await dialog.getByTestId("archived-cleanup-cancel").click();
    await expect(dialog).toHaveCount(0);
    await expect(open).toBeFocused();
    await expect(sidebar.getByTestId(`session-sidebar-session-${archived}`)).toBeVisible();
    const kept = await runtime.requestJSON<{ session: { archived_at: string | null } }>(
      `${sessionAPIPath(workspace.id, archived)}?profile=default`
    );
    expect(kept.session.archived_at).not.toBeNull();
  });
});

const rewindFixture = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "..",
  "fixtures",
  "session-checkpoint-rewind.fixture.json"
);
const rewindCheckpointAgent = "rewind-checkpoint-agent";
const rewindClarifyAgent = "rewind-clarify-agent";

async function sendCompletedTurnViaAPI(
  runtime: BrowserRuntime,
  workspaceID: string,
  sessionID: string,
  message: string
): Promise<void> {
  const response = await fetch(runtime.url(sessionAPIPath(workspaceID, sessionID, "/prompt")), {
    headers: { "content-type": "application/json" },
    method: "POST",
    body: JSON.stringify({ idempotency_key: randomUUID(), message, message_id: randomUUID() }),
  });
  if (!response.ok) {
    throw new Error(`prompt failed (${response.status}): ${await response.text()}`);
  }
  await response.text();
  await expect
    .poll(
      async () => {
        const envelope = await runtime.requestJSON<SessionEnvelope>(
          sessionAPIPath(workspaceID, sessionID)
        );
        return (envelope.session as { activity?: { turn_id?: string } }).activity?.turn_id ?? "";
      },
      { timeout: 30_000 }
    )
    .toBe("");
}

async function sendCompletedTurn(
  ui: ReturnType<typeof sessionWindowSelectors>,
  runtime: BrowserRuntime,
  workspaceID: string,
  sessionID: string,
  prompt: string,
  expectedAssistantText = "Checkpoint turn complete."
): Promise<void> {
  const beforeHistory = await runtime.requestJSON<SessionHistoryEnvelope>(
    sessionAPIPath(workspaceID, sessionID, "/history")
  );
  const accepted = promptResponse(ui.composerTextarea.page(), workspaceID, sessionID);
  await ui.composerTextarea.fill(prompt);
  await ui.composerTextarea.press("Enter");
  expect((await accepted).status()).toBe(200);
  await expect(ui.chatView).toContainText(prompt);
  await expect
    .poll(
      async () => {
        const [sessionRes, historyRes] = await Promise.all([
          runtime.requestJSON<SessionEnvelope>(sessionAPIPath(workspaceID, sessionID)),
          runtime.requestJSON<SessionHistoryEnvelope>(
            sessionAPIPath(workspaceID, sessionID, "/history")
          ),
        ]);
        const activeTurn =
          (sessionRes.session as { activity?: { turn_id?: string } }).activity?.turn_id ?? "";
        return activeTurn === "" && historyRes.history.length > beforeHistory.history.length;
      },
      { timeout: 30_000 }
    )
    .toBe(true);
  await expect(ui.chatView).toContainText(expectedAssistantText);
}

async function gitInDir(cwd: string, ...args: string[]): Promise<void> {
  await execFileAsync(
    "git",
    [
      "-c",
      "user.name=e2e",
      "-c",
      "user.email=e2e@example.com",
      "-c",
      "commit.gpgsign=false",
      ...args,
    ],
    { cwd }
  );
}

test.describe("session checkpoint rewind E2E-001..E2E-006", () => {
  test.use({
    runtimeOptions: {
      seed: {
        mockAgents: [
          {
            fixturePath: rewindFixture,
            fixtureAgent: rewindCheckpointAgent,
          },
          {
            fixturePath: rewindFixture,
            fixtureAgent: rewindClarifyAgent,
          },
        ],
      },
    },
  });

  test("E2E-001 & E2E-002: direct multi-turn rewind, attachment-only row without Copy, Edit coexistence, and repeated rewind after archived gap", async ({
    appPage,
    runtime,
  }) => {
    const workspace = await prepareSessionRuntime(runtime, appPage);
    const session = await createSession(runtime, rewindCheckpointAgent, workspace.id);
    await appPage.goto(runtime.url(sessionPath(rewindCheckpointAgent, session.id)), {
      waitUntil: "domcontentloaded",
    });
    const sessionWin = sessionWindow(appPage, session.id);
    const ui = sessionWindowSelectors(sessionWin, appPage);
    await expect(sessionWin).toBeVisible();

    await sendCompletedTurn(ui, runtime, workspace.id, session.id, "Turn one baseline request");
    await sendCompletedTurn(ui, runtime, workspace.id, session.id, "Turn two mistaken prompt");
    await sendCompletedTurn(ui, runtime, workspace.id, session.id, "Turn three follow-up mistake");

    // Leave an unsent composer draft; direct Rewind to here must leave it untouched (`US-007.AC-3`).
    await ui.composerTextarea.fill("Keep my unsent draft");

    const rewindButtons = sessionWin.getByTestId("user-message-rewind-to-here");
    await expect(rewindButtons).toHaveCount(3);
    await rewindButtons.nth(1).click();

    const dialog = appPage.getByTestId("session-rewind-dialog");
    await expect(dialog).toBeVisible();
    await expect(dialog.getByTestId("rewind-impact-summary")).toContainText("Discard 2 turns");
    await dialog.getByTestId("rewind-mode-conversation").click();
    await dialog.getByTestId("session-rewind-confirm").click();

    await expect(dialog).toHaveCount(0);
    await expect(ui.chatView).toContainText("Turn one baseline request");
    await expect(ui.chatView).not.toContainText("Turn two mistaken prompt");
    await expect(ui.chatView).not.toContainText("Turn three follow-up mistake");
    await expect(ui.composerTextarea).toHaveText("Keep my unsent draft");
    await expect(appPage.getByRole("button", { name: "Copy discarded prompt" })).toBeVisible();

    // Clear composer and send a real attachment-only user message (`CR-011`, `US-007.EC-2`):
    // Rewind to here must appear (without Edit) and rewinding it must omit Copy discarded prompt.
    await ui.composerTextarea.fill("");
    await sessionWin.getByLabel("Choose attachments").setInputFiles({
      name: "rewind-attachment-only.txt",
      mimeType: "text/plain",
      buffer: Buffer.from("Attachment-only rewind fixture payload.\n"),
    });
    const attachmentTile = sessionWin.getByTestId("composer-attachment-tile");
    await expect(attachmentTile).toBeVisible();
    await expect(attachmentTile).toHaveAttribute("data-state", "ready", { timeout: 15_000 });
    const attachmentBeforeHistory = await runtime.requestJSON<SessionHistoryEnvelope>(
      sessionAPIPath(workspace.id, session.id, "/history")
    );
    const attachmentAccepted = promptResponse(appPage, workspace.id, session.id);
    await sessionWin.getByTestId("composer-send-button").click();
    expect((await attachmentAccepted).status()).toBe(200);
    await expect
      .poll(
        async () => {
          const [sessionRes, historyRes] = await Promise.all([
            runtime.requestJSON<SessionEnvelope>(sessionAPIPath(workspace.id, session.id)),
            runtime.requestJSON<SessionHistoryEnvelope>(
              sessionAPIPath(workspace.id, session.id, "/history")
            ),
          ]);
          const activeTurn =
            (sessionRes.session as { activity?: { turn_id?: string } }).activity?.turn_id ?? "";
          return (
            activeTurn === "" && historyRes.history.length > attachmentBeforeHistory.history.length
          );
        },
        { timeout: 30_000 }
      )
      .toBe(true);

    // 2 user messages (text turn 1 + attachment-only turn 2): 2 Rewind buttons, only 1 Edit button.
    await expect(sessionWin.getByTestId("user-message-rewind-to-here")).toHaveCount(2);
    await expect(sessionWin.getByTestId("user-message-rewind")).toHaveCount(1);

    // Dismiss any prior toast before rewinding the attachment-only turn.
    await sessionWin.getByTestId("user-message-rewind-to-here").nth(1).click();
    await expect(dialog).toBeVisible();
    await expect(dialog.getByTestId("rewind-target-quote")).toContainText("[1 attachment]");
    await dialog.getByTestId("rewind-mode-conversation").click();
    await dialog.getByTestId("session-rewind-confirm").click();

    await expect(dialog).toHaveCount(0);
    await expect(sessionWin.getByTestId("user-message-rewind-to-here")).toHaveCount(1);
    const attachmentRewindToast = appPage
      .locator("[data-sonner-toast]", { hasText: "Rewound 1 turn" })
      .last();
    await expect(attachmentRewindToast).toBeVisible();
    await expect(
      attachmentRewindToast.getByRole("button", { name: "Copy discarded prompt" })
    ).toHaveCount(0);

    // E2E-002: repeated rewind after archived gap (`BUG-20260929`).
    await sendCompletedTurn(ui, runtime, workspace.id, session.id, "Turn four after archived gap");
    await sendCompletedTurn(ui, runtime, workspace.id, session.id, "Turn five second mistake");

    await expect(sessionWin.getByTestId("user-message-rewind-to-here")).toHaveCount(3);
    await sessionWin.getByTestId("user-message-rewind-to-here").nth(2).click();
    await expect(dialog).toBeVisible();
    await dialog.getByTestId("rewind-mode-conversation").click();
    await dialog.getByTestId("session-rewind-confirm").click();

    await expect(dialog).toHaveCount(0);
    await expect(ui.chatView).toContainText("Turn four after archived gap");
    await expect(ui.chatView).not.toContainText("Turn five second mistake");

    // Edit message on turn 1 still edits and resends cleanly alongside Rewind to here (`US-007`).
    const editButtons = sessionWin.getByTestId("user-message-rewind");
    await editButtons.first().click();
    await expect(ui.composerTextarea).toHaveText("Turn one baseline request");
    await ui.composerTextarea.fill("Turn one edited cleanly");
    const editedAccepted = promptResponse(appPage, workspace.id, session.id);
    await ui.composerTextarea.press("Enter");
    expect((await editedAccepted).status()).toBe(200);
    await expect(ui.chatView).toContainText("Turn one edited cleanly");
  });

  test("E2E-003: Stop and rewind during blocking turn, open tool approval, and open clarification", async ({
    appPage,
    runtime,
  }) => {
    const workspace = await prepareSessionRuntime(runtime, appPage);

    // (a) Active blocking turn
    await test.step("Stop and rewind during active streaming turn", async () => {
      const session = await createSession(runtime, rewindCheckpointAgent, workspace.id);
      await appPage.goto(runtime.url(sessionPath(rewindCheckpointAgent, session.id)), {
        waitUntil: "domcontentloaded",
      });
      const sessionWin = sessionWindow(appPage, session.id);
      const ui = sessionWindowSelectors(sessionWin, appPage);
      await expect(sessionWin).toBeVisible();

      await sendCompletedTurn(ui, runtime, workspace.id, session.id, "Retained turn one");
      await startBlockingTurn(ui, runtime, workspace.id, session.id, "block until canceled");
      await expect(ui.chatView).toContainText("Blocking turn started.");

      const rewindBtn = sessionWin.getByTestId("user-message-rewind-to-here").nth(1);
      await expect(rewindBtn).toBeEnabled();
      await rewindBtn.click();

      const dialog = appPage.getByTestId("session-rewind-dialog");
      await expect(dialog).toBeVisible();
      await expect(dialog.getByTestId("rewind-stop-notice")).toBeVisible();
      await expect(dialog.getByTestId("session-rewind-confirm")).toHaveText(/Stop and rewind/);
      await dialog.getByTestId("rewind-mode-conversation").click();
      await dialog.getByTestId("session-rewind-confirm").click();

      await expect(dialog).toHaveCount(0);
      await expect(ui.chatView).toContainText("Retained turn one");
      await expect(ui.chatView).not.toContainText("block until canceled");
    });

    // (b) Open tool approval prompt
    await test.step("Stop and rewind during open tool approval", async () => {
      const session = await createSession(runtime, rewindCheckpointAgent, workspace.id);
      await appPage.goto(runtime.url(sessionPath(rewindCheckpointAgent, session.id)), {
        waitUntil: "domcontentloaded",
      });
      const sessionWin = sessionWindow(appPage, session.id);
      const ui = sessionWindowSelectors(sessionWin, appPage);
      await expect(sessionWin).toBeVisible();

      await sendCompletedTurn(ui, runtime, workspace.id, session.id, "Retained before approval");
      const accepted = promptResponse(appPage, workspace.id, session.id);
      await ui.composerTextarea.fill("exercise rewind approval");
      await ui.composerTextarea.press("Enter");
      expect((await accepted).status()).toBe(200);
      await expect(ui.chatView).toContainText("Approval turn started.");
      await expect(ui.permissionPrompt).toBeVisible({ timeout: 30_000 });
      await expect
        .poll(async () => {
          const envelope = await runtime.requestJSON<{
            session: { pending_interactions?: unknown[] };
          }>(sessionAPIPath(workspace.id, session.id));
          return envelope.session.pending_interactions?.length ?? 0;
        })
        .toBeGreaterThan(0);

      const rewindBtn = sessionWin.getByTestId("user-message-rewind-to-here").nth(1);
      await expect(rewindBtn).toBeEnabled();
      await rewindBtn.click();

      const dialog = appPage.getByTestId("session-rewind-dialog");
      await expect(dialog).toBeVisible();
      await expect(dialog.getByTestId("rewind-stop-notice")).toBeVisible();
      await expect(dialog.getByTestId("session-rewind-confirm")).toHaveText(/Stop and rewind/);
      await dialog.getByTestId("rewind-mode-conversation").click();
      await dialog.getByTestId("session-rewind-confirm").click();

      await expect(dialog).toHaveCount(0);
      await expect(ui.permissionPrompt).toHaveCount(0);
      await expect(ui.chatView).toContainText("Retained before approval");
      await expect(ui.chatView).not.toContainText("exercise rewind approval");
    });

    // (c) Open clarification prompt via hosted MCP on dedicated isolated agent (`CR-007`, `CR-008`)
    await test.step("Stop and rewind during open clarification", async () => {
      if (!runtime.paths?.homeDir) {
        throw new Error("clarification E2E requires launch-mode runtime paths.");
      }
      const session = await createSession(runtime, rewindClarifyAgent, workspace.id);
      const diagnosticsPath = path.join(
        runtime.paths.homeDir,
        "logs",
        "acpmock",
        `${rewindClarifyAgent}.jsonl`
      );
      await appPage.goto(runtime.url(sessionPath(rewindClarifyAgent, session.id)), {
        waitUntil: "domcontentloaded",
      });
      const sessionWin = sessionWindow(appPage, session.id);
      const ui = sessionWindowSelectors(sessionWin, appPage);
      const clarifyUI = sessionClarifySelectors(appPage);
      await expect(sessionWin).toBeVisible();

      await sendCompletedTurn(
        ui,
        runtime,
        workspace.id,
        session.id,
        "Retained before clarify",
        "Clarify baseline turn complete."
      );
      await startBlockingTurn(ui, runtime, workspace.id, session.id, "hold clarify turn");
      await expect(ui.chatView).toContainText("Clarify turn ready.");

      let connection: HostedMcpConnection | null = null;
      let toolCall: ReturnType<HostedMcpConnection["client"]["callTool"]> | undefined;
      try {
        const descriptor = await readHostedMcpDescriptor(diagnosticsPath);
        connection = await connectHostedMcpClient(descriptor);
        toolCall = connection.client.callTool({
          name: "compozy__clarify",
          arguments: {
            question: "Proceed with rollback target?",
            choices: ["Yes", "No"],
          },
          _meta: { toolCallId: "e2e-rewind-clarify-1" },
        });

        await expect(clarifyUI.card).toBeVisible({ timeout: 30_000 });
        await expect
          .poll(async () => {
            const list = await runtime.requestJSON<{ clarifications: unknown[] }>(
              sessionAPIPath(workspace.id, session.id, "/clarifications")
            );
            return list.clarifications.length;
          })
          .toBeGreaterThan(0);

        const rewindBtn = sessionWin.getByTestId("user-message-rewind-to-here").nth(1);
        await expect(rewindBtn).toBeEnabled();
        await rewindBtn.click();

        const dialog = appPage.getByTestId("session-rewind-dialog");
        await expect(dialog).toBeVisible();
        await expect(dialog.getByTestId("rewind-stop-notice")).toBeVisible();
        await dialog.getByTestId("rewind-mode-conversation").click();
        await dialog.getByTestId("session-rewind-confirm").click();

        await expect(dialog).toHaveCount(0);
        await expect(clarifyUI.card).toHaveCount(0);
        await expect(ui.chatView).toContainText("Retained before clarify");
        await expect(ui.chatView).not.toContainText("hold clarify turn");
      } finally {
        await teardownHostedMcp(connection, toolCall);
      }
    });
  });

  test("E2E-004: 201-file paged restore, changed-digest conflict recovery, isolated Git checkout restore, and CLI checkpoints parity", async ({
    appPage,
    runtime,
  }) => {
    if (!runtime.paths) {
      throw new Error("E2E-004 requires launch-mode runtime paths.");
    }
    const workspace = await prepareSessionRuntime(runtime, appPage);
    const repoRoot = workspace.root_dir;
    await writeFile(path.join(repoRoot, "tracked.txt"), "baseline-v0\n");
    await gitInDir(repoRoot, "init", "-q", "-b", "main");
    await gitInDir(repoRoot, "add", "tracked.txt");
    await gitInDir(repoRoot, "commit", "-q", "-m", "initial commit");

    const session = await createSession(runtime, rewindCheckpointAgent, workspace.id);
    await appPage.goto(runtime.url(sessionPath(rewindCheckpointAgent, session.id)), {
      waitUntil: "domcontentloaded",
    });
    const sessionWin = sessionWindow(appPage, session.id);
    const ui = sessionWindowSelectors(sessionWin, appPage);
    await expect(sessionWin).toBeVisible();

    await sendCompletedTurn(ui, runtime, workspace.id, session.id, "Turn one keeps baseline");
    await writeFile(path.join(repoRoot, "tracked.txt"), "after-turn-1\n");

    await sendCompletedTurn(ui, runtime, workspace.id, session.id, "Turn two mutates 201 files");
    await writeFile(path.join(repoRoot, "tracked.txt"), "after-turn-2-mistake\n");
    const bulkDir = path.join(repoRoot, "bulk-rewind");
    await mkdir(bulkDir, { recursive: true });
    await Promise.all(
      Array.from({ length: 200 }, (_, index) =>
        writeFile(
          path.join(bulkDir, `file-${String(index + 1).padStart(3, "0")}.txt`),
          `generated-in-turn-2-${index + 1}\n`
        )
      )
    );

    await sessionWin.getByTestId("user-message-rewind-to-here").nth(1).click();
    const dialog = appPage.getByTestId("session-rewind-dialog");
    await expect(dialog).toBeVisible();
    await expect(dialog.getByTestId("rewind-mode-files")).toHaveAttribute("aria-pressed", "true");
    // 201 files exceeds page size (200): confirm stays disabled until all remaining files load (`CR-011`).
    await expect(dialog.getByTestId("session-rewind-confirm")).toBeDisabled();
    await expect(dialog.getByTestId("rewind-load-remaining-files")).toBeVisible();

    await dialog.getByTestId("rewind-load-remaining-files").click();
    await expect(dialog).toContainText("All 201 files loaded");
    await expect(dialog.getByTestId("session-rewind-confirm")).toBeEnabled();

    // Mutate workspace on disk before confirming so the daemon refuses with 409 rewind_plan_changed.
    await writeFile(path.join(repoRoot, "tracked.txt"), "mutated-after-preview\n");
    await dialog.getByTestId("session-rewind-confirm").click();
    await expect(dialog.getByTestId("rewind-error-alert")).toContainText(
      "Project files changed since the preview"
    );

    // Reload the refreshed 201-file plan and confirm cleanly.
    await expect(dialog.getByTestId("rewind-load-remaining-files")).toBeVisible();
    await dialog.getByTestId("rewind-load-remaining-files").click();
    await expect(dialog).toContainText("All 201 files loaded");
    await expect(dialog.getByTestId("session-rewind-confirm")).toBeEnabled();
    await dialog.getByTestId("session-rewind-confirm").click();
    await expect(dialog).toHaveCount(0);

    expect(await readFile(path.join(repoRoot, "tracked.txt"), "utf8")).toBe("after-turn-1\n");
    await expect(readFile(path.join(bulkDir, "file-001.txt"), "utf8")).rejects.toThrow();
    await expect(readFile(path.join(bulkDir, "file-200.txt"), "utf8")).rejects.toThrow();

    const { stdout } = await execFileAsync(
      runtime.paths.cliShim,
      ["session", "checkpoints", session.id, "-o", "json"],
      { env: cliEnv(runtime.paths) }
    );
    const cliCheckpoints = JSON.parse(stdout) as { checkpoints: Array<{ prompt_preview: string }> };
    expect(cliCheckpoints.checkpoints.map(c => c.prompt_preview)).toEqual([
      "Turn one keeps baseline",
    ]);
  });

  test("E2E-005: shared workspace disables Conversation and files, names sibling session, and allows Conversation only", async ({
    appPage,
    runtime,
  }) => {
    const workspace = await prepareSessionRuntime(runtime, appPage);
    await writeFile(path.join(workspace.root_dir, "shared.txt"), "initial\n");
    await gitInDir(workspace.root_dir, "init", "-q", "-b", "main");
    await gitInDir(workspace.root_dir, "add", "shared.txt");
    await gitInDir(workspace.root_dir, "commit", "-q", "-m", "initial");

    const sessionA = await createSession(runtime, rewindCheckpointAgent, workspace.id);
    const siblingRes = await runtime.requestJSON<SessionEnvelope>("/api/sessions", {
      method: "POST",
      body: JSON.stringify({
        agent_name: rewindCheckpointAgent,
        workspace: workspace.id,
        name: "Sibling Shared Checkout",
      }),
    });
    expect(siblingRes.session.id).toBeTruthy();

    await appPage.goto(runtime.url(sessionPath(rewindCheckpointAgent, sessionA.id)), {
      waitUntil: "domcontentloaded",
    });
    const sessionWin = sessionWindow(appPage, sessionA.id);
    const ui = sessionWindowSelectors(sessionWin, appPage);
    await expect(sessionWin).toBeVisible();

    await sendCompletedTurn(ui, runtime, workspace.id, sessionA.id, "Shared turn one");
    await sendCompletedTurn(ui, runtime, workspace.id, sessionA.id, "Shared turn two");

    await sessionWin.getByTestId("user-message-rewind-to-here").nth(1).click();
    const dialog = appPage.getByTestId("session-rewind-dialog");
    await expect(dialog).toBeVisible();
    await expect(dialog.getByTestId("rewind-mode-files")).toBeDisabled();
    await expect(dialog.getByTestId("rewind-file-ineligible-alert")).toContainText(
      "Sibling Shared Checkout"
    );
    await expect(dialog.getByTestId("rewind-mode-conversation")).toHaveAttribute(
      "aria-pressed",
      "true"
    );

    await dialog.getByTestId("session-rewind-confirm").click();
    await expect(dialog).toHaveCount(0);
    await expect(ui.chatView).toContainText("Shared turn one");
    await expect(ui.chatView).not.toContainText("Shared turn two");
  });

  test("E2E-006: /rewind slash command and command palette search server-side beyond page one and preview truncation", async ({
    appPage,
    runtime,
  }) => {
    const workspace = await prepareSessionRuntime(runtime, appPage);
    const session = await createSession(runtime, rewindCheckpointAgent, workspace.id);

    // Seed 52 turns so checkpoint #1 sits outside page 1 (50 items) and its unique search token
    // sits past the 120-char prompt_preview truncation (`CR-011`).
    const uniqueToken = "needle-beyond-page-and-preview-9942";
    const turnOnePrompt =
      "First checkpoint baseline " +
      "padding-text-to-push-needle-past-preview-truncation ".repeat(3) +
      uniqueToken;
    await sendCompletedTurnViaAPI(runtime, workspace.id, session.id, "Zero anchor turn keep me");
    await sendCompletedTurnViaAPI(runtime, workspace.id, session.id, turnOnePrompt);
    for (let index = 3; index <= 52; index += 1) {
      await sendCompletedTurnViaAPI(
        runtime,
        workspace.id,
        session.id,
        `Filler checkpoint turn ${index}`
      );
    }

    await appPage.goto(runtime.url(sessionPath(rewindCheckpointAgent, session.id)), {
      waitUntil: "domcontentloaded",
    });
    const sessionWin = sessionWindow(appPage, session.id);
    const ui = sessionWindowSelectors(sessionWin, appPage);
    await expect(sessionWin).toBeVisible();

    // 1. Open via command palette (`This session` -> "Rewind to checkpoint…") and dismiss with Escape.
    await appPage.keyboard.press("ControlOrMeta+K");
    const palette = appPage.getByTestId("os-command-palette");
    await expect(palette).toBeVisible();
    await palette.getByPlaceholder("Search apps, sessions, messages, and actions…").fill("rewind");
    const rewindRow = palette.getByTestId("os-palette-session-rewind");
    await expect(rewindRow).toBeVisible();
    await rewindRow.click();

    const picker = appPage.getByTestId("session-checkpoint-picker-dialog");
    await expect(picker).toBeVisible();
    await appPage.keyboard.press("Escape");
    await expect(picker).toHaveCount(0);

    // 2. Open via `/rewind` in the composer: checkpoint #2 is outside initial 50-item page.
    await ui.composerTextarea.fill("/rewind");
    await ui.composerTextarea.press("Enter");
    await expect(picker).toBeVisible();
    await expect(picker.getByTestId("checkpoint-picker-load-more")).toBeVisible();
    await expect(picker.getByTestId("checkpoint-picker-row-2")).toHaveCount(0);

    // Wait explicitly for the server-side search response (`CR-010`) before pressing Enter.
    const filteredResponse = appPage.waitForResponse(response => {
      const url = new URL(response.url());
      return (
        response.request().method() === "GET" &&
        url.pathname.endsWith(sessionAPIPath(workspace.id, session.id, "/checkpoints")) &&
        url.searchParams.get("q") === uniqueToken
      );
    });
    const searchInput = picker.getByTestId("checkpoint-picker-search");
    await searchInput.fill(uniqueToken);
    expect((await filteredResponse).status()).toBe(200);
    await expect(picker.getByTestId("checkpoint-picker-row-2")).toBeVisible();
    await expect(picker.getByTestId("checkpoint-picker-row-52")).toHaveCount(0);
    await searchInput.press("Enter");

    const dialog = appPage.getByTestId("session-rewind-dialog");
    await expect(dialog).toBeVisible();
    await expect(dialog.getByTestId("rewind-target-quote")).toContainText("#2");
    await expect(dialog.getByTestId("rewind-impact-summary")).toContainText("Discard 51 turns");
    await dialog.getByTestId("rewind-mode-conversation").click();
    await dialog.getByTestId("session-rewind-confirm").click();

    await expect(dialog).toHaveCount(0);
    await expect(ui.chatView).toContainText("Zero anchor turn keep me");
    await expect(ui.chatView).not.toContainText("Filler checkpoint turn 52");
  });
});

test.describe("session search", () => {
  test.use({
    runtimeOptions: {
      seed: {
        mockAgents: [{ fixturePath: rewindFixture, fixtureAgent: rewindCheckpointAgent }],
      },
    },
  });

  test("a phrase in an old message of an archived session opens the session at that message, from the palette and from the list", async ({
    appPage,
    runtime,
  }) => {
    test.setTimeout(240_000);
    await appPage.setViewportSize({ width: 1440, height: 900 });
    const workspace = await prepareSessionRuntime(runtime, appPage);
    const phrase = "cobalt lighthouse";
    const message = `Keep the ${phrase} rule for the release notes`;
    const session = await createSession(runtime, rewindCheckpointAgent, workspace.id);
    await runtime.requestJSON(`${sessionAPIPath(workspace.id, session.id)}?profile=default`, {
      method: "PATCH",
      body: JSON.stringify({ name: "Archived planning" }),
    });
    await sendCompletedTurnViaAPI(runtime, workspace.id, session.id, message);
    // The first page of a conversation has 200 entries, and a turn adds two. These turns push the
    // message out of that page, so only a read of older pages can reach it.
    for (let turn = 1; turn <= 100; turn += 1) {
      await sendCompletedTurnViaAPI(runtime, workspace.id, session.id, `Other work ${turn}`);
    }
    await runtime.requestJSON(
      `${sessionAPIPath(workspace.id, session.id, "/archive")}?profile=default&stop=true`,
      { method: "POST" }
    );
    // The index reads stored messages behind the write.
    const search = new URLSearchParams({
      q: phrase,
      workspace_id: workspace.id,
      profile: "default",
    });
    const findMessages = async () => {
      const answer = await runtime.requestJSON<{
        messages: { session: { id: string }; match: { sequence: number } }[];
      }>(`/api/sessions/search?${search}`);
      return answer.messages;
    };
    await expect
      .poll(async () => (await findMessages()).map(result => result.session.id), {
        timeout: 30_000,
      })
      .toEqual([session.id]);
    const sequence = (await findMessages())[0]!.match.sequence;
    const transcriptPath = sessionAPIPath(workspace.id, session.id, "/transcript");
    const firstPage = await runtime.requestJSON<{ entries: unknown[]; has_older: boolean }>(
      `${transcriptPath}?profile=default`
    );
    expect(firstPage.entries.length).toBeGreaterThan(0);
    expect(firstPage.has_older).toBe(true);
    expect(JSON.stringify(firstPage.entries)).not.toContain(message);

    const palette = await openCommandPalette(appPage);
    await palette.getByPlaceholder("Search apps, sessions, messages, and actions…").fill(phrase);
    const result = palette
      .getByTestId("os-palette-section-messages")
      .getByTestId(`os-palette-message-${session.id}`);
    await expect(result).toContainText("Archived planning");
    await expect(result).toContainText(message);
    await expect(result).toHaveAttribute("aria-selected", "true");
    const olderPage = appPage.waitForRequest(request => {
      const url = new URL(request.url());
      return url.pathname.endsWith(transcriptPath) && url.searchParams.has("before_sequence");
    });
    await appPage.keyboard.press("Enter");
    await olderPage;
    await expect(palette).toHaveCount(0);

    const sessionWin = sessionWindow(appPage, session.id);
    const find = sessionWin.getByTestId("session-find-bar");
    const expectFindAtMessage = async () => {
      await expect(find.getByTestId("session-find-input")).toHaveValue(phrase);
      await expect(find).toHaveAttribute("data-state", "matches");
      const match = find.getByTestId("session-find-match");
      await expect(match).toHaveCount(1);
      await expect(match).toHaveAttribute("aria-selected", "true");
      await expect(match).toHaveAttribute("data-sequence", String(sequence));
      await expect(
        sessionWindowSelectors(sessionWin, appPage).chatView.getByText(message)
      ).toBeInViewport();
    };
    await expectFindAtMessage();
    await find.getByTestId("session-find-close").click();
    await expect(find).toHaveCount(0);

    const sidebar = sessionWin.getByTestId("session-sidebar");
    const field = sidebar.getByRole("searchbox", { name: "Search sessions" });
    await field.fill(phrase);
    const row = sidebar
      .getByRole("region", { name: "In messages" })
      .getByRole("button", { name: /Archived planning/ });
    await expect(row).toContainText(message);
    await field.press("ArrowDown");
    await expect(row).toBeFocused();
    await row.press("Enter");
    await expectFindAtMessage();
  });
});

/** A Claude agent that calls the provider proxy in each turn, so the proxy can refuse the turn. */
function writeQuotaWaitFixture(): string {
  const turn = (name: string, prompt: string, reply: string) => ({
    name,
    match: { user_text_contains: prompt },
    steps: [{ kind: "assistant", text: reply }],
  });
  const target = path.join(
    mkdtempSync(path.join(os.tmpdir(), "compozy-quota-wait-fixture-")),
    "quota_wait_fixture.json"
  );
  const agent = {
    name: quotaWaitAgent,
    provider: "claude",
    model: quotaWaitModel,
    permissions: "approve-all",
    prompt: "You are a quota wait test agent.",
    providers_capability: true,
    proxy_verify_path: "/v1/messages",
    config_options: [
      {
        id: "model",
        name: "Model",
        category: "model",
        current: quotaWaitModel,
        values: [{ value: quotaWaitModel, label: "Claude Sonnet 5" }],
      },
      {
        id: "effort",
        name: "Effort",
        category: "thought_level",
        current: "high",
        values: [{ value: "high", label: "High" }],
      },
    ],
    turns: [
      turn("kept", "review the release notes", "The release notes are ready."),
      turn("stopped", "rename the export button", "The export button has a new name."),
      turn("after", "list the open tasks", "Two tasks are open."),
    ],
  };
  writeFileSync(target, JSON.stringify({ version: 2, agents: [agent] }), "utf8");
  return target;
}

/** Makes Claude run the mock agent, with its own sign-in signed out: only the proxy can serve it. */
async function routeClaudeToMockAgent(runtime: BrowserRuntime): Promise<void> {
  if (!runtime.paths?.homeDir) {
    throw new Error("quota wait E2E requires launch-mode runtime paths.");
  }
  await runtime.requestJSON("/api/settings/providers/claude", {
    method: "PUT",
    body: JSON.stringify({
      settings: {
        command: await readSeededAgentCommand(runtime.paths.homeDir, quotaWaitAgent),
        display_name: "Claude",
        harness: "acp",
        auth_mode: "native_cli",
        auth_status_command: "false",
        auth_login_command: "claude auth login",
        models: { default: quotaWaitModel, reasoning: { apply: "acp_option" } },
      },
    }),
  });
  // A provider change needs a restart of this isolated daemon.
  await restartDaemon(runtime);
}

/** Restarts this isolated daemon and waits until it serves again. */
async function restartDaemon(runtime: BrowserRuntime): Promise<void> {
  const restart = await runtime.requestJSON<{ operation_id: string }>(
    "/api/settings/actions/restart",
    { method: "POST", body: JSON.stringify({}) }
  );
  await expect
    .poll(
      async () => {
        try {
          const operation = await runtime.requestJSON<{ status: string }>(
            `/api/settings/actions/restart/${restart.operation_id}`
          );
          return operation.status;
        } catch {
          return "unavailable";
        }
      },
      { timeout: 120_000 }
    )
    .toBe("ready");
}

test.describe("provider quota wait E2E-003", () => {
  test.use({
    runtimeOptions: {
      modelsDevEnabled: false,
      seed: {
        mockAgents: [
          {
            fixturePath: writeQuotaWaitFixture(),
            fixtureAgent: quotaWaitAgent,
            runtimeProvider: "claude",
          },
        ],
      },
    },
  });

  test("E2E-003: a session without quota waits, continues when an account returns, and drops a message that the operator stops", async ({
    appPage,
    browserArtifacts,
    runtime,
  }) => {
    test.setTimeout(300_000);
    const returned = { timeout: 30_000 };
    const limit = () => new Date(Date.now() + 41 * 60_000);
    const account: ProviderProxyTestAccount = {
      provider: "claude",
      email: "mira@studio.example",
      plan: "max_20x",
      waitsUntil: limit(),
      usage: {
        five_hour: { utilization: 100, resets_at: limit().toISOString() },
        seven_day: { utilization: 48, resets_at: limit().toISOString() },
      },
    };
    const proxy = await startProviderProxyServer([account]);
    try {
      await routeClaudeToMockAgent(runtime);
      await requestBrowserRuntimeOperatorJSON(runtime, "/api/provider-proxy", {
        method: "PUT",
        body: JSON.stringify({
          base_url: proxy.baseURL,
          client_key: proxy.clientKey,
          management_key: proxy.managementKey,
          providers: { claude: "automatic" },
        }),
      });
      /** The daemon reads the account now, not at its next interval. */
      const setLimit = async (waitsUntil: Date | undefined) => {
        account.waitsUntil = waitsUntil;
        await requestBrowserRuntimeOperatorJSON(runtime, "/api/provider-proxy/check", {
          method: "POST",
        });
      };

      await appPage.setViewportSize({ width: 1440, height: 900 });
      const workspace = await prepareSessionRuntime(runtime, appPage);

      await test.step("a refused message waits in the session and in the list", async () => {
        const { session, sessionWin, ui } = await openSessionWindow(
          runtime,
          appPage,
          quotaWaitAgent,
          workspace.id
        );
        const notice = sessionWin.getByTestId("session-quota-wait");
        await ui.composerTextarea.fill("review the release notes");
        await ui.composerTextarea.press("Enter");

        await expect(notice).toHaveAttribute("data-quota-wait", "waiting", returned);
        await expect(notice).toContainText(
          /Your message runs when an account returns, in about \d+ minutes\./
        );
        const row = sessionWin.getByTestId(`session-sidebar-session-${session.id}`).locator("..");
        await expect(row).toContainText(/Waiting for quota · \d+m/);
        // A wait is not a failure of the turn.
        await expect(sessionWin.getByTestId("session-error-notice")).toHaveCount(0);
        await browserArtifacts.captureScreenshot("e2e-003-quota-wait", appPage);

        await setLimit(undefined);
        await expect(ui.chatView).toContainText("The release notes are ready.", returned);
        await expect(ui.chatView).toContainText(/Waited .+ for quota, then continued/);
        await expect(notice).toHaveCount(0);
        await expect(row).not.toContainText("Waiting for quota");
        await browserArtifacts.captureScreenshot("e2e-003-quota-returned", appPage);
      });

      await test.step("a message that the operator stops is not sent", async () => {
        await setLimit(limit());
        const { sessionWin, ui } = await openSessionWindow(
          runtime,
          appPage,
          quotaWaitAgent,
          workspace.id
        );
        const notice = sessionWin.getByTestId("session-quota-wait");
        await ui.composerTextarea.fill("rename the export button");
        await ui.composerTextarea.press("Enter");
        await expect(notice).toHaveAttribute("data-quota-wait", "waiting", returned);

        await notice.getByRole("button", { name: "Don't continue" }).click();
        await expect(notice).toHaveCount(0);
        await expect(sessionWin.getByTestId("user-message-not-sent")).toHaveText("Not sent");
        await browserArtifacts.captureScreenshot("e2e-003-quota-not-sent", appPage);

        // The next message runs, and the stopped one does not run before it.
        await setLimit(undefined);
        await ui.composerTextarea.fill("list the open tasks");
        await ui.composerTextarea.press("Enter");
        await expect(ui.chatView).toContainText("Two tasks are open.", returned);
        await expect(ui.chatView).not.toContainText("The export button has a new name.");
        await expect(sessionWin.getByTestId("user-message-not-sent")).toHaveCount(1);
      });
    } finally {
      await proxy.close();
    }
  });
});

/** An agent with a turn that ends, one that only a restart can end, one that asks, and the replies. */
function writeRestartFixture(): string {
  const target = path.join(
    mkdtempSync(path.join(os.tmpdir(), "compozy-restart-fixture-")),
    "restart_fixture.json"
  );
  const agent = {
    name: restartAgent,
    provider: "claude",
    permissions: "approve-all",
    prompt: "You are a restart test agent.",
    turns: [
      {
        name: "finished",
        match: { user_text: "summarize the changelog" },
        steps: [{ kind: "assistant", text: "The changelog has four entries." }],
      },
      {
        name: "cut",
        match: { user_text: "migrate the coupon tests" },
        steps: [
          { kind: "assistant", text: "Two of six coupon tests are migrated." },
          { kind: "driver_control", driver_control: { action: "block_until_cancel" } },
        ],
      },
      {
        name: "asks",
        match: { user_text: "refund order 4182" },
        steps: [
          {
            kind: "native_tool_call",
            tool_id: "compozy__clarify",
            tool_call_id: "refund-currency",
            raw_input: {
              question: "Which currency does the refund use?",
              choices: ["BRL, like the order", "USD, like the account"],
            },
          },
          { kind: "assistant", text: "The refund went out before the restart." },
        ],
      },
      {
        // Only the turn that carries the answer of the operator gets this reply.
        name: "answered",
        match: { user_text_contains: "BRL, like the order" },
        steps: [{ kind: "assistant", text: "The refund of order 4182 is in BRL." }],
      },
      {
        name: "continued",
        match: { user_text_contains: "The daemon restarted" },
        steps: [{ kind: "assistant", text: "All six coupon tests are migrated." }],
      },
    ],
  };
  writeFileSync(target, JSON.stringify({ version: 2, agents: [agent] }), "utf8");
  return target;
}

test.describe("session status after a restart E2E-001", () => {
  test.use({
    runtimeOptions: {
      seed: { mockAgents: [{ fixturePath: writeRestartFixture(), fixtureAgent: restartAgent }] },
    },
  });

  test("E2E-001: the list says Idle and Interrupted after a restart, and Continue completes the turn", async ({
    appPage,
    browserArtifacts,
    runtime,
  }) => {
    test.setTimeout(240_000);
    await appPage.setViewportSize({ width: 1440, height: 900 });
    const workspace = await prepareSessionRuntime(runtime, appPage);
    const paths = runtime.paths;
    if (!paths) throw new Error("restart E2E requires launch-mode runtime paths.");
    // Without it, the daemon continues the turn before a person can see the notice.
    const inherited = Object.entries(process.env).filter(([name]) => !name.startsWith("COMPOZY_"));
    await execFileAsync(
      paths.cliShim,
      ["config", "set", "session.restart.auto_continue", "false", "--scope", "user"],
      {
        cwd: paths.workspaceDir,
        env: {
          ...Object.fromEntries(inherited),
          COMPOZY_HOME: paths.homeDir,
          COMPOZY_CONFIG: paths.configFile,
          COMPOZY_SOCKET: paths.daemonSocket,
          HOME: paths.operatorHomeDir,
        },
      }
    );
    // The turn must start on a daemon that already has the setting.
    await restartDaemon(runtime);
    await appPage.reload({ waitUntil: "domcontentloaded" });

    const idle = await openSessionWindow(runtime, appPage, restartAgent, workspace.id);
    await idle.ui.composerTextarea.fill("summarize the changelog");
    await idle.ui.composerTextarea.press("Enter");
    await expect(idle.ui.chatView).toContainText("The changelog has four entries.");
    const cut = await openSessionWindow(runtime, appPage, restartAgent, workspace.id);
    await startBlockingTurn(
      cut.ui,
      runtime,
      workspace.id,
      cut.session.id,
      "migrate the coupon tests"
    );
    await expect(cut.ui.chatView).toContainText("Two of six coupon tests are migrated.");

    await restartDaemon(runtime);
    await appPage.goto(runtime.url(sessionPath(restartAgent, cut.session.id)), {
      waitUntil: "domcontentloaded",
    });
    const sessionWin = sessionWindow(appPage, cut.session.id);
    const rowOf = (id: string) =>
      sessionWin.getByTestId(`session-sidebar-session-${id}`).locator("..");
    await expect(rowOf(cut.session.id)).toContainText(/Interrupted.*Automatic continuation is off/);
    await expect(rowOf(idle.session.id).locator('[data-badge="idle"]')).toBeVisible();

    const notice = sessionWin.getByRole("region", { name: /^Interrupted by a restart at / });
    await expect(notice).toContainText("Automatic continuation is off");
    await browserArtifacts.captureScreenshot("e2e-001-restart-interrupted", appPage);
    await notice.getByRole("button", { name: "Continue" }).click();

    await expect(cut.ui.chatView).toContainText("All six coupon tests are migrated.", {
      timeout: 60_000,
    });
    await expect(notice).toHaveCount(0);
    await expect(sessionWin.getByTestId("session-restart")).toContainText("The agent continued.");
    await expect(rowOf(cut.session.id)).not.toContainText("Interrupted");
    await browserArtifacts.captureScreenshot("e2e-001-restart-continued", appPage);
  });

  test("E2E-003: a question from before a restart takes its answer in the dock, and the turn continues with it", async ({
    appPage,
    browserArtifacts,
    runtime,
  }) => {
    test.setTimeout(240_000);
    await appPage.setViewportSize({ width: 1440, height: 900 });
    const workspace = await prepareSessionRuntime(runtime, appPage);
    const { session, sessionWin, ui } = await openSessionWindow(
      runtime,
      appPage,
      restartAgent,
      workspace.id
    );
    const clarify = sessionClarifySelectors(sessionWin);
    await ui.composerTextarea.fill("refund order 4182");
    await ui.composerTextarea.press("Enter");
    await expect(clarify.question).toContainText("Which currency does the refund use?");

    await restartDaemon(runtime);
    await appPage.goto(runtime.url(sessionPath(restartAgent, session.id)), {
      waitUntil: "domcontentloaded",
    });
    await expect(clarify.card).toHaveCount(1);
    await expect(clarify.card).toContainText("Asked before a restart");
    await expect(sessionWin.getByTestId("session-restart")).toContainText(
      "The question still waits for you."
    );
    const row = sessionWin.getByTestId(`session-sidebar-session-${session.id}`).locator("..");
    await expect(row.locator('[data-badge="waiting-for-input"]')).toBeVisible();
    await browserArtifacts.captureScreenshot("e2e-003-question-after-restart", appPage);

    await clarify.choice(0).click();
    await clarify.submit.click();
    await expect(clarify.card).toHaveCount(0);
    await expect(ui.chatView).toContainText("The refund of order 4182 is in BRL.", {
      timeout: 60_000,
    });
    await expect(ui.chatView).not.toContainText("The refund went out before the restart.");
    await expect(sessionWin.getByTestId("session-restart")).toContainText("The agent continued.");
    await browserArtifacts.captureScreenshot("e2e-003-question-answered", appPage);
  });
});
