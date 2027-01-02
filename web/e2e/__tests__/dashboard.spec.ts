// Suite: daemon-served Home application
// Invariant: Home renders the current overview truth, degrades honestly, and preserves
// HTTP/UDS/CLI parity through real browser flows.
// Boundary IN: daemon-served Web, overview transports, workspace switching, and QA artifacts.
// Boundary OUT: overview aggregation internals (owned by internal/observe suites).
import { execFile } from "node:child_process";
import { randomUUID } from "node:crypto";
import { mkdtemp, readFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

import type { Locator, Page } from "@playwright/test";

import type { OperationResponse } from "@/lib/api-contract";
import type { AutomationSuggestion } from "@/systems/automation";

import { maskHashedAssetNames } from "../fixtures/artifacts";
import { reloadDaemonServedPage } from "../fixtures/navigation";
import {
  appWindow,
  ensureAppWindow,
  openAppWindow,
  setGlobalScope,
  switchWorkspace,
  windowPane,
} from "../fixtures/os-navigation";
import type { BrowserRuntime, WorkspacePayload } from "../fixtures/runtime";
import { waitForSeedSessionActive } from "../fixtures/runtime";
import { sessionLifecycleTestIds } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";
import { completeOnboardingIfPrompted, ensureProjectWorkspace } from "../fixtures/workspace";
import { humanizeAgentSlug } from "@compozy/client-core/identity";

const execFileAsync = promisify(execFile);
const homeAgentAlpha = "home-agent-alpha";
const homeAgentBeta = "home-agent-beta";
const browserLifecycleFixture = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "..",
  "..",
  "..",
  "internal",
  "testutil",
  "acpmock",
  "testdata",
  "browser_session_lifecycle_fixture.json"
);
const sensitivePattern =
  /compozy_claim_|claim_token["':\s]|telegram-bot-token|pkce|oauth|webhook_secret|provider[_-]?credentials?["'\s]*[:=]/i;

type HomeOverview = OperationResponse<"getObserveOverview", 200>["overview"];
type HomeAgentCatalog = OperationResponse<"listAgentCatalog", 200>;

interface SessionSummary {
  id: string;
  state: string;
  workspace_id: string;
}

interface SettingsRestartAction {
  operation_id: string;
  status_url: string;
}

interface SettingsRestartStatus {
  status: string;
}

interface HomeSnapshot {
  catalog: HomeAgentCatalog;
  cli?: HomeOverview;
  http: HomeOverview;
  uds?: HomeOverview;
  workspace: WorkspacePayload;
}

test.use({
  runtimeOptions: {
    seed: {
      mockAgents: [
        {
          agentName: homeAgentAlpha,
          fixtureAgent: "browser-dashboard-agent",
          fixturePath: browserLifecycleFixture,
        },
        {
          agentName: homeAgentBeta,
          fixtureAgent: "browser-dashboard-agent",
          fixturePath: browserLifecycleFixture,
        },
      ],
    },
  },
});

test("operator sees truthful Home overview, navigation, artifacts, and transport parity", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const { workspace, sessionId } = await prepareHomeRuntime(runtime);
  await promptDashboardSession(runtime, workspace.id, sessionId, "wait for dashboard monitor");
  await createDashboardSession(runtime, workspace.id, "Idle session");
  const settled = await createDashboardSession(runtime, workspace.id, "Settled session");
  await promptDashboardSession(runtime, workspace.id, settled.id, "finish dashboard work");

  await ensureProjectWorkspace(appPage, runtime);
  await completeOnboardingIfPrompted(workspaceShell(appPage));
  await appPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  const home = await ensureAppWindow(appPage, "Dashboard", "dashboard");
  const snapshot = await captureHomeSnapshot(runtime, workspace);

  await expect(home.getByTestId("home-body")).toBeVisible();
  await expect(home.getByTestId("home-connection-indicator")).toHaveAttribute(
    "data-status",
    "connected"
  );
  await expect(home.locator('[data-slot="home-page-meta"]')).toBeVisible();
  const finishedTodayTotal =
    snapshot.http.today.runs_completed + snapshot.http.today.sessions_finished;
  const expectedMetricCount =
    2 + (snapshot.http.attention.total === 0 ? 1 : 0) + (finishedTodayTotal > 0 ? 1 : 0);
  await expect(home.locator('[data-slot="home-kpi-strip"] [data-slot="metric"]')).toHaveCount(
    expectedMetricCount
  );
  if (snapshot.http.attention.total === 0) {
    await expect(homeMetricValue(home, "Needs you")).toHaveText("0");
  }
  if (finishedTodayTotal > 0) {
    await expect(homeMetricValue(home, "Finished today")).toHaveText(String(finishedTodayTotal));
  }
  await expect(homeMetricValue(home, "Usage")).toHaveText(
    formatTokenCount(snapshot.http.usage.total_tokens)
  );
  await expect(homeMetricValue(home, "Working now")).toHaveText("1");
  const workCards = home.locator('[data-slot="home-run-card"]');
  await expect(workCards).toHaveCount(1);
  await expect(workCards).toContainText("Monitoring");
  await expect(workCards.filter({ hasText: "Idle session" })).toHaveCount(0);
  await expect(workCards.filter({ hasText: "Settled session" })).toHaveCount(0);
  await expect(home.locator('[data-slot="home-agent-row"]')).toHaveCount(
    snapshot.catalog.agents.length
  );
  await expect(
    home
      .locator('[data-slot="home-agent-row"]')
      .filter({ hasText: humanizeAgentSlug(homeAgentAlpha) })
  ).toBeVisible();
  await expect(home.locator('[data-slot="home-pulse"]')).toBeVisible();
  await expect(home.locator('[data-slot="home-usage"]')).toBeVisible();
  await expect(home.locator('[data-slot="home-activity"]')).toBeVisible();

  assertOverviewParity(snapshot);
  await assertHomeNavigation(appPage, home);
  await assertHomeViewportMatrix(appPage, browserArtifacts, home, expectedMetricCount);
  await assertHomeFocus(appPage);

  await runtime.artifactCollector.captureJSON("browser_api_snapshots", snapshot);
  await browserArtifacts.captureScreenshot("home-truthful", appPage);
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
    home_view_visible: true,
    home_connection_status: "connected",
    home_metric_count: expectedMetricCount,
    home_usage_value: formatTokenCount(snapshot.http.usage.total_tokens),
    home_agent_count: snapshot.catalog.agents.length,
    ...(snapshot.http.attention.total === 0 ? { home_needs_you_value: "0" } : {}),
    ...(finishedTodayTotal > 0 ? { home_finished_today_value: String(finishedTodayTotal) } : {}),
  });

  await assertNoSensitiveLeak(appPage, runtime, snapshot);
});

test("E2E-005: Home displays Working now, Needs you with quarantined Loop nodes, Outcomes, and Finished today with zero Task KPIs", async ({
  appPage,
  runtime,
}) => {
  const { workspace, sessionId } = await prepareHomeRuntime(runtime);
  await promptDashboardSession(runtime, workspace.id, sessionId, "wait for dashboard monitor");
  await ensureProjectWorkspace(appPage, runtime);
  await completeOnboardingIfPrompted(workspaceShell(appPage));

  const today = new Date().toISOString().slice(0, 10);
  const nowISO = new Date().toISOString();
  const taskRequests: string[] = [];
  appPage.on("request", request => {
    const pathname = new URL(request.url()).pathname;
    if (pathname.startsWith("/api/tasks") || pathname.startsWith("/api/observe/tasks")) {
      taskRequests.push(pathname);
    }
  });

  await appPage.route("**/api/loop-executions/summary**", async route => {
    await route.fulfill({
      json: {
        days: [{ date: today, finished: 4, failed: 1, canceled: 0, replaced: 1 }],
      },
    });
  });
  await appPage.route("**/api/sessions/finished-summary**", async route => {
    await route.fulfill({
      json: {
        days: [{ date: today, finished: 2 }],
      },
    });
  });
  await appPage.route("**/loop-nodes**", async route => {
    await route.fulfill({
      json: {
        items: [
          {
            loop_run_id: "lr-quarantined-home",
            loop_name: "release-train",
            workspace_id: workspace.id,
            generation: 2,
            node_id: "deploy_prod",
            item_index: 0,
            state: "quarantined",
            state_at: nowISO,
            control: {
              death_resume_streak: 0,
              loop_run_id: "lr-quarantined-home",
              node_id: "deploy_prod",
              paused: false,
              quarantined: true,
              quarantined_at: nowISO,
              quarantine_entry: {
                reason: "upgrade_unclassified",
                episodes: [{ attempts: [{ attempt: 1 }] }],
              },
              revision: 1,
              updated_at: nowISO,
            },
          },
        ],
        next_cursor: "",
      },
    });
  });

  await appPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  const home = await ensureAppWindow(appPage, "Dashboard", "dashboard");

  await expect(home.getByTestId("home-body")).toBeVisible();
  // Working now shows live session work.
  await expect(homeMetricValue(home, "Working now")).toHaveText("1");
  await expect(home.locator('[data-slot="home-run-card"]')).toHaveCount(1);

  // Needs you renders quarantined Loop node with "Needs a decision" pill & inline actions.
  const attentionZone = home.locator('[data-slot="home-attention"]');
  await expect(attentionZone).toBeVisible();
  const quarantinedRow = attentionZone.locator(
    '[data-slot="home-attention-row"][data-kind="loop_quarantined"]'
  );
  await expect(quarantinedRow).toBeVisible();
  await expect(quarantinedRow).toContainText("Needs a decision");
  await expect(quarantinedRow).toContainText("release-train");
  await expect(quarantinedRow.getByRole("button", { name: "Retry" })).toBeVisible();
  await expect(quarantinedRow.getByRole("link", { name: "Open" })).toBeVisible();

  // Outcomes chart backed by /api/loop-executions/summary (zero task runs copy).
  const outcomes = home.locator('[data-slot="home-outcomes"]');
  await expect(outcomes).toBeVisible();
  await expect(outcomes).toContainText("80%");
  await expect(outcomes).toContainText("finished — 4 of 5 Loop steps");
  await expect(outcomes).not.toContainText(/task run/i);

  // Finished today tile combines /api/sessions/finished-summary + /api/loop-executions/summary.
  await expect(homeMetricValue(home, "Finished today")).toHaveText("6");
  await expect(homeMetric(home, "Finished today")).toContainText("2 sessions · 4 Loop steps");

  // Zero Task API calls or Task KPI links.
  expect(taskRequests).toEqual([]);
  await expect(home.locator('a[href^="/tasks"]')).toHaveCount(0);
});

test("Home preserves its overview through health loss and recovers after a daemon restart", async ({
  page,
  browserArtifacts,
  runtime,
}) => {
  await prepareHomeRuntime(runtime);
  await page.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  await ensureProjectWorkspace(page, runtime);
  await completeOnboardingIfPrompted(workspaceShell(page));
  const home = await ensureAppWindow(page, "Dashboard", "dashboard");
  await expect(home.getByTestId("home-connection-indicator")).toHaveAttribute(
    "data-status",
    "connected"
  );

  await test.step("Home preserves its loaded overview and recovers when health requests resume", async () => {
    // Connection consumers use identity; diagnostic consumers use the full status endpoint.
    const healthRequests = /\/api\/status(?:\/identity)?(?:\?|$)/;
    await page.route(healthRequests, async route => {
      await route.abort("failed");
    });

    await expect(home.getByTestId("home-connection-indicator")).toHaveAttribute(
      "data-status",
      /reconnecting|disconnected|error/,
      { timeout: 15_000 }
    );
    await expect(home.getByTestId("home-body")).toBeVisible();
    await expect(homeMetricValue(home, "Working now")).toBeVisible();
    await expect(homeMetricValue(home, "Usage")).toBeVisible();

    await page.unroute(healthRequests);
    await expect(home.getByTestId("home-connection-indicator")).toHaveAttribute(
      "data-status",
      "connected",
      { timeout: 20_000 }
    );
    await expect(home.getByTestId("home-body")).toBeVisible();
  });
  await test.step("Home recovers after a daemon restart without retaining a stale overview", async () => {
    const beforeRestart = await requestOverview(runtime);

    await expect(homeMetricValue(home, "Needs you")).toHaveText(
      String(beforeRestart.attention.total)
    );
    const restart = await runtime.requestJSON<SettingsRestartAction>(
      "/api/settings/actions/restart",
      { method: "POST", body: "{}" }
    );
    expect(restart.operation_id).toMatch(
      /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i
    );

    await expect
      .poll(async () => await pollRestartStatus(runtime, restart.status_url), { timeout: 45_000 })
      .toBe("ready");
    await reloadDaemonServedPage(page, runtime, "/", { readyTestId: "home-body" });
    const afterRestart = await requestOverview(runtime);

    await expect(home.getByTestId("home-connection-indicator")).toHaveAttribute(
      "data-status",
      "connected"
    );
    await expect(homeMetricValue(home, "Needs you")).toHaveText(
      String(afterRestart.attention.total)
    );
    expect(afterRestart.schema_version).toBe(beforeRestart.schema_version);
    expect(afterRestart.generated_at).not.toBe(beforeRestart.generated_at);
    await browserArtifacts.captureScreenshot("home-restart-ready", page);
  });
});

test("Home scope follows the active workspace", async ({ appPage, runtime }) => {
  if (!runtime.paths?.homeDir) {
    throw new Error("Home workspace switching requires launch-mode runtime paths.");
  }

  const { workspace, sessionId: parentId } = await prepareHomeRuntime(runtime);
  const child = await createDashboardSession(runtime, workspace.id, "Monitored child", parentId);
  await promptDashboardSession(runtime, workspace.id, child.id, "wait for dashboard monitor");
  await ensureProjectWorkspace(appPage, runtime);
  const betaRoot = await mkdtemp(path.join(os.tmpdir(), "compozy-home-workspace-beta-"));
  const beta = await runtime.resolveWorkspace(betaRoot);

  await completeOnboardingIfPrompted(workspaceShell(appPage));
  await serveFirstTasks(appPage, beta.id);
  await appPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  let home = await ensureAppWindow(appPage, "Dashboard", "dashboard");
  await switchWorkspace(appPage, beta.id, beta.name);
  home = await ensureAppWindow(appPage, "Dashboard", "dashboard");

  await expect(home.locator('[data-slot="home-page-meta"]')).toContainText(`project ${beta.name}`);
  // An empty project gets the first-run state instead of an all-zero KPI strip, and a person who
  // skips the first task gets the present starts.
  await home.getByTestId("home-first-run-skip").click();
  await expect(home.getByTestId("home-first-run")).toContainText(
    `No agent work yet in ${beta.name}`
  );
  await expect(home.locator('[data-slot="home-kpi-strip"]')).toHaveCount(0);

  await setGlobalScope(appPage, true);
  home = await ensureAppWindow(appPage, "Dashboard", "dashboard");
  await expect(home.locator('[data-slot="home-page-meta"]')).not.toContainText("project");
  await expect(home.getByTestId("home-first-run")).toHaveCount(0);
  await expect(homeMetricValue(home, "Working now")).toHaveText("2");
  const workCards = home.locator('[data-slot="home-run-card"]');
  await expect(workCards.filter({ hasText: "Monitoring" })).toHaveCount(1);
  await expect(workCards.filter({ hasText: "Waiting on sessions" })).toHaveCount(1);

  // The child has already finished its turn. Canceling the monitor removes the
  // only reason for either session to remain in Working now.
  const monitors = `${dashboardSessionPath(workspace.id, child.id)}/monitors`;
  const registered =
    await runtime.requestJSON<OperationResponse<"listSessionMonitors", 200>>(monitors);
  const timer = registered.monitors.find(monitor => monitor.kind === "timer");
  if (!timer) throw new Error("Expected the child to arm a timer monitor.");
  expect(timer.status).toBe("active");
  await runtime.requestJSON(`${monitors}/${encodeURIComponent(timer.monitor_id)}/cancel`, {
    method: "POST",
    body: "{}",
  });
  // If the parent is inspected first, the cleared wait reaches it on the next supervision pass.
  await expect(homeMetricValue(home, "Working now")).toHaveText("0", { timeout: 50_000 });
  await expect(workCards).toHaveCount(0);
});

test("E2E-001: a new user picks a goal, reads the result and makes a routine with no prompt", async ({
  appPage,
  runtime,
}) => {
  const projectRoot = await mkdtemp(path.join(os.tmpdir(), "compozy-home-first-task-"));
  const project = await runtime.resolveWorkspace(projectRoot);
  const suggestion = (await projectSuggestions(runtime, project, "pending"))[0];
  if (!suggestion) throw new Error("Expected one pending suggestion for the new project.");
  const accepted = async () =>
    (await projectSuggestions(runtime, project, "accepted")).map(item => item.id);
  const daemon = await serveFirstTasks(appPage, project.id, suggestion);

  await completeOnboardingIfPrompted(workspaceShell(appPage));
  await appPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  await ensureAppWindow(appPage, "Dashboard", "dashboard");
  await switchWorkspace(appPage, project.id, project.name);
  const home = await ensureAppWindow(appPage, "Dashboard", "dashboard");

  await home.getByRole("radio", { name: /Understand a project/ }).click();
  await home.getByRole("button", { name: /Project overview/ }).click();
  const preview = home.getByTestId("home-first-task-preview");
  await expect(preview).toContainText(FIRST_TASK_CREDITS);
  await preview.getByRole("button", { name: "Show the files" }).click();
  await expect(preview).toContainText("README.md");
  expect(daemon.starts).toHaveLength(0);

  await home.getByTestId("home-first-task-run").click();
  const output = home.getByTestId("home-first-task-output");
  await expect(output).toContainText(FIRST_TASK_ANSWER);
  expect(daemon.starts).toHaveLength(1);

  // The suggestion is a real one of this daemon, so the acceptance creates a real automation.
  await output.getByRole("button", { name: "Make it a routine" }).click();
  const editor = appPage.getByTestId("automation-editor-dialog");
  await expect(editor).toBeVisible();
  expect(await accepted()).toEqual([]);
  await editor.getByTestId("automation-form-submit").click();
  await expect(editor).toBeHidden();
  await expect.poll(accepted).toEqual([suggestion.id]);
});

const FIRST_TASK_CREDITS = "This run uses your provider credits. It cannot change your files.";
const FIRST_TASK_ANSWER = "This project sells tickets.";

async function projectSuggestions(
  runtime: BrowserRuntime,
  project: WorkspacePayload,
  status: "pending" | "accepted"
): Promise<AutomationSuggestion[]> {
  const path = `/api/workspaces/${encodeURIComponent(project.id)}/automation/suggestions`;
  return (
    await runtime.requestJSON<{ suggestions: AutomationSuggestion[] }>(`${path}?status=${status}`)
  ).suggestions;
}

/**
 * Answers the first task routes in place of the daemon. A first task needs a provider with a
 * verified read-only mode, and the mock agent of this runtime has none.
 */
async function serveFirstTasks(
  page: Page,
  workspaceId: string,
  suggestion?: AutomationSuggestion
): Promise<{ starts: unknown[] }> {
  const starts: unknown[] = [];
  const catalog: OperationResponse<"listFirstTasks", 200> = {
    workspace: workspaceId,
    provider: "claude",
    model: "claude-sonnet-5",
    read_only_supported: true,
    alternate_providers: [],
    credit_notice: FIRST_TASK_CREDITS,
    file_bytes: 4096,
    tasks: [
      {
        id: "project-overview",
        goal: "project",
        goal_title: "Understand a project",
        title: "Project overview",
        input: "none",
        reads: ["README.md"],
        preview_id: "preview-overview",
      },
    ],
  };
  const run: OperationResponse<"getFirstTaskRun", 200> = {
    id: "first-run-e2e",
    task_id: "project-overview",
    profile_id: "default",
    workspace_id: workspaceId,
    provider: catalog.provider,
    model: catalog.model,
    reads: ["README.md"],
    state: "running",
  };
  await page.route(/\/api\/first-tasks(?:[/?]|$)/, async route => {
    const request = route.request();
    const { pathname } = new URL(request.url());
    if (pathname.endsWith("/routine")) return await route.fulfill({ json: { suggestion } });
    if (pathname.endsWith("/runs")) {
      starts.push(request.postDataJSON());
      return await route.fulfill({ status: 202, json: run });
    }
    if (pathname.endsWith("/first-tasks")) return await route.fulfill({ json: catalog });
    return await route.fulfill({ json: { ...run, state: "done", result: FIRST_TASK_ANSWER } });
  });
  return { starts };
}

async function prepareHomeRuntime(
  runtime: BrowserRuntime
): Promise<{ workspace: WorkspacePayload; sessionId: string }> {
  if (!runtime.paths?.homeDir) {
    throw new Error("Home E2E requires launch-mode runtime paths.");
  }

  const workspace = await runtime.resolveWorkspace(runtime.paths.workspaceDir);
  const sessions = await runtime.requestJSON<{ sessions: SessionSummary[] }>(
    `/api/sessions?workspace_id=${encodeURIComponent(workspace.id)}`
  );
  const pending = sessions.sessions.find(
    session =>
      session.workspace_id === workspace.id &&
      (session.state === "active" || session.state === "starting")
  );
  const session = pending ?? (await createDashboardSession(runtime, workspace.id));
  await waitForSeedSessionActive(runtime, session.id);
  return { workspace, sessionId: session.id };
}

async function createDashboardSession(
  runtime: BrowserRuntime,
  workspaceId: string,
  name?: string,
  parentId?: string
): Promise<SessionSummary> {
  const { session } = await runtime.requestJSON<{ session: SessionSummary }>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({
      agent_name: homeAgentAlpha,
      workspace: workspaceId,
      name,
      parent_session_id: parentId,
    }),
  });
  return session;
}

function dashboardSessionPath(workspaceId: string, sessionId: string): string {
  return `/api/workspaces/${encodeURIComponent(workspaceId)}/sessions/${encodeURIComponent(sessionId)}`;
}

async function promptDashboardSession(
  runtime: BrowserRuntime,
  workspaceId: string,
  sessionId: string,
  message: string
): Promise<void> {
  const response = await fetch(
    runtime.url(`${dashboardSessionPath(workspaceId, sessionId)}/prompt`),
    {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        message,
        message_id: randomUUID(),
        idempotency_key: randomUUID(),
      }),
    }
  );
  if (!response.ok) {
    throw new Error(`Dashboard prompt failed with ${response.status}: ${await response.text()}`);
  }
  expect(await response.text()).toContain('"finishReason":"stop"');
}

async function captureHomeSnapshot(
  runtime: BrowserRuntime,
  workspace: WorkspacePayload
): Promise<HomeSnapshot> {
  const [http, uds, cli, catalog] = await Promise.all([
    requestOverview(runtime),
    runtime.requestOperatorJSON?.<{ overview: HomeOverview }>(overviewPath()),
    captureCLIOverview(runtime),
    runtime.requestJSON<HomeAgentCatalog>(
      `/api/agents/catalog?workspace=${encodeURIComponent(workspace.id)}&limit=6`
    ),
  ]);
  return { catalog, http, uds: uds?.overview, cli, workspace };
}

function overviewPath(workspace?: string): string {
  const search = new URLSearchParams({ usage_window: "30" });
  if (workspace) search.set("workspace", workspace);
  return `/api/observe/overview?${search.toString()}`;
}

async function requestOverview(runtime: BrowserRuntime, workspace?: string): Promise<HomeOverview> {
  const response = await runtime.requestJSON<{ overview: HomeOverview }>(overviewPath(workspace));
  return response.overview;
}

async function captureCLIOverview(runtime: BrowserRuntime): Promise<HomeOverview | undefined> {
  if (!runtime.paths) return undefined;
  return await runCLIJSON<HomeOverview>(runtime, [
    "observe",
    "overview",
    "--usage-window",
    "30",
    "-o",
    "json",
  ]);
}

async function runCLIJSON<T>(runtime: BrowserRuntime, args: string[]): Promise<T> {
  if (!runtime.paths) {
    throw new Error(`CLI snapshot ${args.join(" ")} requires launch-mode runtime paths.`);
  }
  const { stdout } = await execFileAsync(runtime.paths.cliShim, args, {
    env: {
      ...process.env,
      COMPOZY_HOME: runtime.paths.homeDir,
      HOME: runtime.paths.operatorHomeDir,
    },
    maxBuffer: 10 * 1024 * 1024,
  });
  return JSON.parse(stdout) as T;
}

function assertOverviewParity(snapshot: HomeSnapshot): void {
  const expected = comparableOverview(snapshot.http);
  for (const candidate of [snapshot.uds, snapshot.cli]) {
    if (!candidate) continue;
    expect(comparableOverview(candidate)).toEqual(expected);
    assertLongestSessionDurationClose(snapshot.http, candidate);
  }
}

function comparableOverview(overview: HomeOverview) {
  const longestSession = overview.pulse.longest_session;
  return {
    schema_version: overview.schema_version,
    attention: overview.attention,
    today: overview.today,
    outcomes: overview.outcomes,
    usage: overview.usage,
    pulse: {
      ...overview.pulse,
      longest_session: longestSession
        ? {
            agent_name: longestSession.agent_name,
            date: longestSession.date,
            session_id: longestSession.session_id,
          }
        : longestSession,
    },
    system: overview.system,
  };
}

function assertLongestSessionDurationClose(expected: HomeOverview, actual: HomeOverview): void {
  const expectedDuration = expected.pulse.longest_session?.duration_seconds;
  const actualDuration = actual.pulse.longest_session?.duration_seconds;
  if (expectedDuration === undefined || actualDuration === undefined) {
    expect(actualDuration).toBe(expectedDuration);
    return;
  }
  expect(Math.abs(actualDuration - expectedDuration)).toBeLessThanOrEqual(5);
}

function homeMetric(root: Locator, label: string): Locator {
  return root
    .locator('[data-slot="home-kpi-strip"] [data-slot="metric"]')
    .filter({ hasText: label })
    .first();
}

function homeMetricValue(root: Locator, label: string): Locator {
  return homeMetric(root, label).locator('[data-slot="metric-value"]');
}

function formatTokenCount(total: number): string {
  if (total >= 1_000_000) {
    const millions = total / 1_000_000;
    return `${Number.isInteger(millions) ? millions : millions.toFixed(1)}M`;
  }
  if (total >= 1_000) return `${Math.round(total / 1_000)}K`;
  return String(total);
}

async function pollRestartStatus(runtime: BrowserRuntime, statusURL: string): Promise<string> {
  try {
    return (await runtime.requestJSON<SettingsRestartStatus>(statusURL)).status;
  } catch {
    // Transport loss is the observable restart state until the operation endpoint returns.
    return "restarting";
  }
}

function workspaceShell(page: Page) {
  return {
    osDesktop: page.getByTestId(sessionLifecycleTestIds.osDesktop),
  };
}

async function assertHomeNavigation(page: Page, home: Locator): Promise<void> {
  await home.getByRole("link", { name: /Working now/i }).click();
  await expect.poll(() => new URL(page.url()).pathname).toBe("/sessions");
  // URL intent precedes the window manager's acknowledgement. Prove the
  // destination owns focus before clicking the next Dock control.
  await expect(windowPane(appWindow(page, "session"))).toHaveAttribute("data-focused", "");

  const focusedHome = await openAppWindow(page, "Dashboard", "dashboard");
  await focusedHome
    .locator('[data-slot="home-agents"]')
    .getByRole("link", { name: new RegExp(humanizeAgentSlug(homeAgentAlpha)) })
    .click();
  await expect.poll(() => new URL(page.url()).pathname).toBe(`/agents/${homeAgentAlpha}`);
  await expect(windowPane(appWindow(page, "agents"))).toHaveAttribute("data-focused", "");

  const returnedHome = await openAppWindow(page, "Dashboard", "dashboard");
  await expect(returnedHome.getByTestId("home-body")).toBeVisible();
}

async function assertHomeViewportMatrix(
  page: Page,
  browserArtifacts: {
    captureScreenshot(name?: string, page?: Page): Promise<unknown>;
  },
  home: Locator,
  expectedMetricCount: number
): Promise<void> {
  const viewports = [
    { width: 375, height: 812, name: "mobile" },
    { width: 768, height: 1024, name: "tablet" },
    { width: 1280, height: 900, name: "desktop" },
  ];

  for (const viewport of viewports) {
    await page.setViewportSize({ width: viewport.width, height: viewport.height });
    await expect(home.getByTestId("home-body")).toBeVisible();
    await expect(home.locator('[data-slot="home-kpi-strip"] [data-slot="metric"]')).toHaveCount(
      expectedMetricCount
    );
    await expect(home.locator('[data-slot="home-run-card"]').first()).toBeVisible();
    await expect(home.locator('[data-slot="home-agents"]')).toBeVisible();
    await browserArtifacts.captureScreenshot(`home-${viewport.name}`, page);
  }
}

async function assertHomeFocus(page: Page): Promise<void> {
  const homeLauncher = page.getByRole("button", { name: "Dashboard", exact: true });
  await expect(homeLauncher).toHaveAccessibleName("Dashboard");
  await homeLauncher.focus();
  await expect(homeLauncher).toBeFocused();
}

async function assertNoSensitiveLeak(
  page: Page,
  runtime: BrowserRuntime,
  snapshot: HomeSnapshot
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
