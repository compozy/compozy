import { execFile } from "node:child_process";
import { promisify } from "node:util";
import { randomUUID } from "node:crypto";
import { mkdir } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";

import type { Locator, Page } from "@playwright/test";

import { sessionWindow, setGlobalScope } from "../fixtures/os-navigation";
import {
  type BrowserRuntime,
  type WorkspacePayload,
  waitForSeedSessionActive,
} from "../fixtures/runtime";
import { expect, test } from "../fixtures/test";
import { completeOnboardingIfPrompted, ensureProjectWorkspace } from "../fixtures/workspace";

/**
 * Browser journeys for the attention program (E2E-009..E2E-015).
 *
 * Runtime truth comes from isolated acpmock sessions. Disconnected notification
 * ledger handling, failing-workspace group isolation, and unreported-badge
 * fallback are owned by the Vitest suites (`attention-bell.test.tsx`,
 * `use-os-attention.test.tsx`, `sessions-modal.test.tsx`).
 * E2E-020 (system notifications) belongs to the desktop lane.
 */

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
const attentionFixture = path.join(fixtureRoot, "attention_truth_fixture.json");
const faultFixture = path.join(fixtureRoot, "driver_fault_fixture.json");
const browserLifecycleFixture = path.join(fixtureRoot, "browser_session_lifecycle_fixture.json");
const attentionAgent = "attention-agent";
const faultAgent = "attention-fault-agent";
const monitoredChildAgent = "attention-monitored-child";

const bell = {
  trigger: '[data-slot="os-menubar-bell"]',
  popover: "os-bell-popover",
  needsYou: "os-bell-needs-you",
  finished: "os-bell-finished",
  empty: "os-bell-empty",
  disconnected: "os-bell-disconnected",
} as const;

interface SessionPayload {
  id: string;
  agent_name: string;
  badge: string;
  state: string;
  workspace_id: string;
}

interface SessionEnvelope {
  session: SessionPayload;
}

test.use({
  runtimeOptions: {
    seed: {
      mockAgents: [
        {
          agentName: attentionAgent,
          fixtureAgent: "attention",
          fixturePath: attentionFixture,
        },
        {
          agentName: faultAgent,
          fixtureAgent: "faulty",
          fixturePath: faultFixture,
        },
        {
          agentName: monitoredChildAgent,
          fixtureAgent: "browser-dashboard-agent",
          fixturePath: browserLifecycleFixture,
        },
      ],
    },
  },
});

test.beforeEach(async ({ appPage: page, runtime }) => {
  await ensureProjectWorkspace(page, runtime);
  await completeOnboardingIfPrompted(page);
});

test("Should recover an offline notice across restart and preserve read receipts", async ({
  appPage: page,
  runtime,
  browserArtifacts,
}) => {
  if (!runtime.paths) throw new Error("Isolated daemon required");
  const workspace = await globalWorkspace(runtime);
  const sender = await createSession(runtime, workspace, attentionAgent);
  const env = {
    ...process.env,
    COMPOZY_HOME: runtime.paths.homeDir,
    HOME: runtime.paths.operatorHomeDir,
  };
  await page.goto("about:blank");
  const cli = promisify(execFile);
  const result = await cli(
    runtime.paths.cliShim,
    ["notify", "Offline attention QA", "--body", "token=ghp_abcdefghijklmnopqrstuv"],
    {
      cwd: workspace.root_dir,
      env: { ...env, COMPOZY_SESSION_ID: sender.id, COMPOZY_AGENT: sender.agent_name },
    }
  );
  expect(result.stdout.trim()).toBe("OUTCOME   no-client");
  await cli(runtime.paths.cliShim, ["daemon", "stop", "-o", "json"], { env, timeout: 90000 });
  await cli(runtime.paths.cliShim, ["daemon", "start", "-o", "json"], { env, timeout: 90000 });
  await page.goto(runtime.url("/"));
  await completeOnboardingIfPrompted(page);
  await page.locator(bell.trigger).click();
  const popover = page.getByTestId(bell.popover);
  const row = popover.getByText("Offline attention QA", { exact: true });
  await expect(row).toBeVisible();
  const recovered = await runtime.requestJSON<{ items: { title: string; detail: string }[] }>(
    "/api/notifications/attention?profile=default"
  );
  expect(recovered.items.find(item => item.title === "Offline attention QA")?.detail).toBe(
    "token=[REDACTED]"
  );
  await browserArtifacts.captureScreenshot("offline-notice-after-daemon-restart", page);
  await row.click();
  await expect(sessionWindow(page, sender.id)).toBeVisible();
  await page.locator(bell.trigger).click();
  await popover.getByRole("button", { name: /^Mark Offline attention QA as read$/ }).click();
  await expect(row).toBeHidden();
  await reloadShell(page);
  await page.locator(bell.trigger).click();
  await expect(page.getByTestId(bell.popover)).toBeVisible();
  await expect(row).toBeHidden();
  await browserArtifacts.captureScreenshot("offline-notice-acknowledged-after-reload", page);
});

test("Should show and open a failed User automation and preserve its history", async ({
  appPage: page,
  runtime,
  browserArtifacts,
}) => {
  const { job } = await runtime.requestJSON<{ job: { id: string } }>("/api/automation/jobs", {
    method: "POST",
    body: JSON.stringify({
      name: "QA failed overnight briefing",
      agent_name: faultAgent,
      enabled: true,
      scope: "global",
      prompt: "trigger crash mid-stream",
      schedule: { mode: "cron", expr: "0 9 * * 1-5" },
      retry: { strategy: "none", max_retries: 0, base_delay: "" },
      fire_limit: { max: 24, window: "1h" },
    }),
  });
  await page.goto("about:blank");
  const response = await fetch(
    runtime.url("/api/automation/jobs/" + encodeURIComponent(job.id) + "/trigger"),
    { method: "POST" }
  );
  expect(response.ok).toBe(true);
  await expect
    .poll(
      async () => {
        const { runs } = await runtime.requestJSON<{ runs: { status: string }[] }>(
          "/api/automation/jobs/" + job.id + "/runs?limit=10"
        );
        return runs.some(r => r.status === "failed");
      },
      { timeout: 45000 }
    )
    .toBe(true);
  await page.goto(runtime.url("/"));
  await completeOnboardingIfPrompted(page);
  await page.locator(bell.trigger).click();
  const row = page
    .getByTestId(bell.popover)
    .getByTestId(/^os-attention-automation-failure-/)
    .filter({ hasText: "QA failed overnight briefing" });
  await expect(row).toBeVisible();
  await browserArtifacts.captureScreenshot("failed-automation-in-bell", page);
  await row.click();
  await expect(page.getByTestId(bell.popover)).toBeHidden();
  const automationWindow = page.locator(
    '[data-slot="os-window-surface"][data-app="automations"][data-shown]'
  );
  await expect(automationWindow).toBeVisible();
  await expect(
    automationWindow.getByText("QA failed overnight briefing", { exact: true }).first()
  ).toBeVisible();
  await browserArtifacts.captureScreenshot("failed-automation-opened-from-bell", page);
  await page.locator(bell.trigger).click();
  await row
    .locator("..")
    .getByRole("button", { name: /^Mark QA failed overnight briefing as read$/ })
    .click();
  await reloadShell(page);
  await page.locator(bell.trigger).click();
  await expect(row).toBeHidden();
  const { runs } = await runtime.requestJSON<{ runs: { status: string }[] }>(
    "/api/automation/jobs/" + job.id + "/runs?limit=10"
  );
  expect(runs.some(r => r.status === "failed")).toBe(true);
});

test.describe("E2E-009 attention bell", () => {
  test("Should acknowledge attention durably and navigate to the session a row names", async ({
    appPage: page,
    runtime,
    browserArtifacts,
  }) => {
    await test.step("Should separate Needs you from Finished, count only needs-you, and acknowledge durably", async () => {
      await page.locator(bell.trigger).click();
      await expect(page.getByTestId(bell.empty)).toContainText("All quiet");
      await page.keyboard.press("Escape");
      await expect(page.getByTestId(bell.popover)).toBeHidden();

      const workspace = await globalWorkspace(runtime);
      const failed = await createFailedSession(runtime, workspace);
      const done = await createDoneSession(runtime, workspace);

      await page.locator(bell.trigger).click();
      const popover = page.getByTestId(bell.popover);
      await expect(popover).toBeVisible();
      await expect(popover.getByTestId(`os-attention-session-${failed.id}`)).toBeVisible();
      await expect(popover.getByTestId(`os-attention-session-${done.id}`)).toBeVisible();
      await expect(popover.getByTestId(bell.needsYou)).toBeVisible();
      await expect(popover.getByTestId(bell.finished)).toBeVisible();

      await expect(page.locator(bell.trigger)).toHaveAccessibleName("Attention, 1 waiting");
      await expect(page.locator(`${bell.trigger} [data-slot="pill"]`)).toHaveText("1");

      const row = popover.getByTestId(`os-attention-session-${failed.id}`);
      await expect(row).toBeVisible();
      await row
        .locator("..")
        .getByRole("button", { name: /^Mark .* as read$/ })
        .click();
      await expect(row).toBeHidden();
      const source = await runtime.requestJSON<SessionEnvelope>(
        sessionAPIPath(workspace.id, failed.id)
      );
      expect(source.session.badge).toBe(failed.badge);
      expect(source.session.state).toBe(failed.state);
      await reloadShell(page);
      await page.locator(bell.trigger).click();
      await expect(page.getByTestId(`os-attention-session-${failed.id}`)).toBeHidden();
      await browserArtifacts.captureScreenshot("acknowledged-bell", page);
      await page.keyboard.press("Escape");
      await expect(page.getByTestId(bell.popover)).toBeHidden();
    });
    await test.step("Should land on the session a row names, switching workspace when needed", async () => {
      const workspace = await createWorkspace(runtime, "attention-jump");
      const failed = await createFailedSession(runtime, workspace);
      await reloadShell(page);

      await page.locator(bell.trigger).click();
      await page.getByTestId(`os-attention-session-${failed.id}`).click();

      await expect(page.getByTestId(bell.popover)).toBeHidden();
      await expect(sessionWindow(page, failed.id)).toBeVisible();
      await expect(page.locator('[data-slot="os-menubar-workspace"]')).toContainText(
        workspace.name
      );
    });
  });
});

test.describe("E2E-010 needs-you toasts", () => {
  test("Should toast an unfocused session and land on it when activated", async ({
    appPage: page,
    runtime,
  }) => {
    const workspace = await globalWorkspace(runtime);
    const session = await createSession(runtime, workspace, faultAgent);
    await promptSession(runtime, session, "trigger crash mid-stream");
    await waitForBadge(runtime, session.id, "failed");

    const toast = page.getByTestId("os-attention-toast-needs-you").first();
    await expect(toast).toBeVisible();
    await toast.click();
    await expect(sessionWindow(page, session.id)).toBeVisible();
  });

  test("Should stay silent for the session already on screen", async ({
    appPage: page,
    runtime,
  }) => {
    const workspace = await globalWorkspace(runtime);
    const session = await createSession(runtime, workspace, faultAgent);
    await page.goto(runtime.url(sessionPath(faultAgent, session.id)), {
      waitUntil: "domcontentloaded",
    });
    await expect(sessionWindow(page, session.id)).toBeVisible();

    await promptSession(runtime, session, "trigger crash mid-stream");
    await waitForBadge(runtime, session.id, "failed");
    await expect(page.getByTestId("os-attention-toast-needs-you")).toHaveCount(0);
  });
});

test.describe("E2E-011 silent completions in the bell", () => {
  test("Should record near-simultaneous completions in the bell without popping up toasts", async ({
    appPage: page,
    runtime,
  }) => {
    const workspace = await globalWorkspace(runtime);
    const first = await createSession(runtime, workspace, attentionAgent);
    const second = await createSession(runtime, workspace, attentionAgent);

    await Promise.all([
      promptSession(runtime, first, "complete turn"),
      promptSession(runtime, second, "complete turn"),
    ]);
    await Promise.all([
      waitForBadge(runtime, first.id, "done"),
      waitForBadge(runtime, second.id, "done"),
    ]);

    await page.waitForTimeout(1_500);
    await expect(page.getByTestId("os-attention-toast-finished")).toHaveCount(0);
    await expect(page.getByTestId("os-attention-toast-needs-you")).toHaveCount(0);
    await expect(page.getByTestId("os-attention-toast-agent")).toHaveCount(0);
    await page.locator(bell.trigger).click();
    await expect(page.getByTestId(bell.finished)).toBeVisible();
    await expect(page.getByTestId(`os-attention-session-${first.id}`)).toBeVisible();
    await expect(page.getByTestId(`os-attention-session-${second.id}`)).toBeVisible();
  });
});

test.describe("Sessions Kanban E2E-004 waiting is not done", () => {
  test("Should keep the parent waiting while a child works, then settle quietly in the bell", async ({
    appPage: page,
    runtime,
  }) => {
    const workspace = await globalWorkspace(runtime);
    const coordinator = await createSession(runtime, workspace, attentionAgent);
    const created = await runtime.requestJSON<SessionEnvelope>("/api/sessions", {
      method: "POST",
      body: JSON.stringify({
        agent_name: monitoredChildAgent,
        workspace: workspace.id,
        parent_session_id: coordinator.id,
      }),
    });
    await waitForSeedSessionActive(runtime, created.session.id);
    await promptSession(runtime, created.session, "wait for dashboard monitor");
    await waitForBadge(runtime, created.session.id, "waiting");

    // The child's armed monitor keeps the coordinator waiting after its turn settles.
    await promptSession(runtime, coordinator, "complete turn");
    const waiting = await waitForBadge(runtime, coordinator.id, "waiting");
    expect((waiting as SessionPayload & { waiting_on?: string }).waiting_on).toBe("sessions");
    const modal = await openSessionsModal(page);
    const row = modal.getByTestId(`os-sessions-modal-session-${coordinator.id}`);
    // The child is waiting between turns, so nothing lifts the mark (#1926).
    const mark = row.getByRole("img", { name: "Session badge: waiting" });
    await expect(mark).toHaveAttribute("data-waiting-on", "sessions");
    await expect(mark).not.toHaveAttribute("data-descendants");
    await expect(row.locator("..")).toContainText("Waiting on sessions");
    await page.keyboard.press("Escape");
    await expect(modal).toBeHidden();
    await expect(page.getByTestId("os-attention-toast-finished")).toHaveCount(0);
    await expect(page.getByTestId("os-attention-toast-needs-you")).toHaveCount(0);

    // The last child stops: the coordinator becomes done silently in the bell without a toast.
    const stopped = await fetch(
      runtime.url(sessionAPIPath(workspace.id, created.session.id, "/stop")),
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ wait: true }),
      }
    );
    expect(stopped.status).toBe(200);
    expect(await stopped.json()).toMatchObject({ session_id: created.session.id, verified: true });
    await waitForBadge(runtime, coordinator.id, "done");
    await page.waitForTimeout(1_500);
    await expect(page.getByTestId("os-attention-toast-finished")).toHaveCount(0);
    await expect(page.getByTestId("os-attention-toast-needs-you")).toHaveCount(0);
    await expect(page.getByTestId("os-attention-toast-agent")).toHaveCount(0);
    await page.locator(bell.trigger).click();
    await expect(page.getByTestId(`os-attention-session-${coordinator.id}`)).toBeVisible();
  });
});

test.describe("E2E-012 tab title count", () => {
  test("Should carry the cross-workspace needs-you total across navigation and clear at zero", async ({
    appPage: page,
    runtime,
  }) => {
    const workspace = await createWorkspace(runtime, "attention-title");
    await createFailedSession(runtime, workspace);
    await expect(page).toHaveTitle(/^\(1\) /);
    const before = await page.title();
    await page.goto(runtime.url("/settings/attention"));
    await expect(page).toHaveTitle(before);

    await page.locator(bell.trigger).click();
    await page.getByTestId(bell.popover).getByRole("button", { name: "Clear all" }).click();
    await expect(page).not.toHaveTitle(/^\(/);
  });
});

test.describe("E2E-013 Settings → Attention", () => {
  test("Should show platform state and persist delivery toggles and workspace muting", async ({
    appPage: page,
    runtime,
  }) => {
    await test.step("Should render the system channel's real platform state", async () => {
      await page.goto(runtime.url("/settings/attention"));
      await expect(
        page.getByTestId(/^settings-attention-system-(default|denied|unsupported)$/)
      ).toBeVisible();
      await expect(page.getByTestId("settings-attention-system")).toHaveAttribute(
        "aria-checked",
        "false"
      );
    });
    await test.step("Should keep a muted workspace's bell rows while silencing delivery", async () => {
      const workspace = await createWorkspace(runtime, "attention-muted");
      const failed = await createFailedSession(runtime, workspace);
      await reloadShell(page);
      await page.goto(runtime.url("/settings/attention"));
      const muted = page.waitForResponse(
        response =>
          response.request().method() === "PATCH" &&
          response.url().includes("/api/settings/attention")
      );
      await page.getByTestId("settings-attention-mute-picker").selectOption(workspace.id);
      expect((await muted).ok()).toBe(true);
      await expect(page.getByTestId(`settings-attention-unmute-${workspace.id}`)).toBeVisible();

      await page.locator(bell.trigger).click();
      await expect(page.getByTestId(`os-attention-session-${failed.id}`)).toHaveAttribute(
        "data-muted",
        "true"
      );
    });
    await test.step("Should round-trip the delivery toggles without a save bar", async () => {
      await page.goto(runtime.url("/settings/attention"));
      const sound = page.getByTestId("settings-attention-sound");
      await expect(sound).toBeVisible();
      await expect(page.getByTestId("settings-page-attention-save-bar")).toHaveCount(0);

      await sound.click();
      await page.reload();
      await expect(page.getByTestId("settings-attention-sound")).toHaveAttribute(
        "aria-checked",
        "false"
      );
    });
  });
});

test.describe("E2E-014 All workspaces breadth", () => {
  // All projects is the menubar globe (AP); the list groups by project by default (#1486),
  // giving each project its own independently loaded group.
  test("Should widen to every workspace, grouped and labelled, and persist breadth across reload", async ({
    appPage: page,
    runtime,
  }) => {
    const first = await createWorkspace(runtime, "attention-groups-first");
    const second = await createWorkspace(runtime, "attention-groups-second");
    await createSession(runtime, first, attentionAgent);
    await createSession(runtime, second, attentionAgent);
    await reloadShell(page);

    await setGlobalScope(page, true);
    const modal = await openSessionsModal(page);
    await groupSessionsByProject(page, modal);
    await expect(modal.getByTestId(`os-sessions-modal-group-project:${first.id}`)).toBeVisible();
    await expect(modal.getByTestId(`os-sessions-modal-group-project:${second.id}`)).toBeVisible();
    await reloadShell(page);

    await expect(page.getByTestId("os-global-scope-toggle")).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    // Narrow again so the persisted breadth returns to its default for the suites that follow.
    await setGlobalScope(page, false);
  });
});

test.describe("E2E-015 sidebar badges and sort", () => {
  test("Should label badges accessibly and float needs-you sessions when attention-first is chosen", async ({
    appPage: page,
    runtime,
  }) => {
    const workspace = await globalWorkspace(runtime);
    const done = await createDoneSession(runtime, workspace);
    const failed = await createFailedSession(runtime, workspace);

    const modal = await openSessionsModal(page);
    await expect(
      modal.getByTestId(`os-sessions-modal-session-${failed.id}`).getByRole("img")
    ).toHaveAttribute("aria-label", "Session badge: failed");
    await expect(
      modal.getByTestId(`os-sessions-modal-session-${done.id}`).getByRole("img")
    ).toHaveAttribute("aria-label", "Session badge: done");
    await modal.getByTestId("os-sessions-modal-view-options-trigger").click();
    await page.getByTestId("os-sessions-modal-sort-attention").click();

    const first = modal.getByTestId(/^os-sessions-modal-session-/).first();
    await expect(first).toHaveAttribute("data-status", "failed");
    await expect(first).toHaveAttribute("data-testid", `os-sessions-modal-session-${failed.id}`);
    await expect(modal.getByTestId(`os-sessions-modal-session-${done.id}`)).toBeVisible();
  });
});

async function globalWorkspace(runtime: BrowserRuntime): Promise<WorkspacePayload> {
  if (!runtime.paths?.homeDir) {
    throw new Error("attention E2E requires a launch-mode runtime");
  }
  return await runtime.resolveWorkspace(runtime.paths.workspaceDir);
}

async function createWorkspace(runtime: BrowserRuntime, label: string): Promise<WorkspacePayload> {
  if (!runtime.paths?.homeDir) {
    throw new Error("attention E2E requires a launch-mode runtime");
  }
  // Project workspaces must sit outside COMPOZY_HOME. Directories below the
  // runtime home are internal state and are intentionally absent from the
  // operator's workspace catalog.
  const rootDir = `${runtime.paths.homeDir}-${label}-${randomUUID()}`;
  await mkdir(rootDir, { recursive: true });
  return await runtime.resolveWorkspace(rootDir);
}

async function createSession(
  runtime: BrowserRuntime,
  workspace: WorkspacePayload,
  agentName: string
): Promise<SessionPayload> {
  const payload = await runtime.requestJSON<SessionEnvelope>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({ agent_name: agentName, workspace: workspace.id }),
  });
  await waitForSeedSessionActive(runtime, payload.session.id);
  return payload.session;
}

async function createFailedSession(
  runtime: BrowserRuntime,
  workspace: WorkspacePayload
): Promise<SessionPayload> {
  const session = await createSession(runtime, workspace, faultAgent);
  await promptSession(runtime, session, "trigger crash mid-stream");
  return await waitForBadge(runtime, session.id, "failed");
}

async function createDoneSession(
  runtime: BrowserRuntime,
  workspace: WorkspacePayload
): Promise<SessionPayload> {
  const session = await createSession(runtime, workspace, attentionAgent);
  await promptSession(runtime, session, "complete turn");
  return await waitForBadge(runtime, session.id, "done");
}

async function promptSession(
  runtime: BrowserRuntime,
  session: SessionPayload,
  message: string
): Promise<void> {
  const response = await fetch(
    runtime.url(sessionAPIPath(session.workspace_id, session.id, "/prompt")),
    {
      headers: { "content-type": "application/json" },
      method: "POST",
      body: JSON.stringify({
        idempotency_key: randomUUID(),
        message,
        message_id: randomUUID(),
      }),
    }
  );
  if (!response.ok) {
    throw new Error(`prompt failed with ${response.status}: ${await response.text()}`);
  }
  expect(response.headers.get("content-type")).toContain("text/event-stream");
  await response.text();
}

async function waitForBadge(
  runtime: BrowserRuntime,
  sessionID: string,
  badge: string
): Promise<SessionPayload> {
  let current: SessionPayload | undefined;
  await expect
    .poll(
      async () => {
        const payload = await runtime.requestJSON<SessionEnvelope>(
          `/api/sessions/${encodeURIComponent(sessionID)}?include_health=true`
        );
        current = payload.session;
        return payload.session.badge;
      },
      { timeout: 30_000 }
    )
    .toBe(badge);
  if (!current) throw new Error(`session ${sessionID} never produced badge ${badge}`);
  return current;
}

async function openSessionsModal(page: Page) {
  await page.getByRole("menuitem", { name: "Session", exact: true }).click();
  await expect(page.getByTestId("os-menu-session")).toBeVisible();
  await page.getByTestId("os-menubar-command-shell.sessions.toggle").click();
  const modal = page.getByTestId("os-sessions-modal");
  await expect(modal).toBeVisible();
  return modal;
}

async function reloadShell(page: Page): Promise<void> {
  await page.reload({ waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(page);
}

async function groupSessionsByProject(page: Page, modal: Locator): Promise<void> {
  await modal.getByTestId("os-sessions-modal-view-options-trigger").click();
  await page.getByTestId("os-sessions-modal-group-by-project").click();
  await page.keyboard.press("Escape");
}

function sessionPath(agentName: string, sessionID: string): string {
  return `/agents/${agentName}/sessions/${sessionID}`;
}

function sessionAPIPath(workspaceID: string, sessionID: string, suffix = ""): string {
  return `/api/workspaces/${encodeURIComponent(workspaceID)}/sessions/${encodeURIComponent(
    sessionID
  )}${suffix}`;
}
