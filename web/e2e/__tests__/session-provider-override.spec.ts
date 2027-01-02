import { execFile } from "node:child_process";
import { chmod, mkdir, mkdtemp, readFile, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

import type { OperationResponse } from "@/lib/api-contract";

import {
  closeAppWindow,
  focusUserScope,
  openAppWindow,
  sessionWindow,
  switchWorkspace,
} from "../fixtures/os-navigation";
import { reloadDaemonServedPage } from "../fixtures/navigation";
import {
  cleanupBrowserSettingsFixtures,
  seedBrowserSettingsFixtures,
  waitForSeedSessionActive,
} from "../fixtures/runtime";
import {
  profilesOperatorSelectors,
  SESSION_CREATE_FIRST_MESSAGE,
  sessionLifecycleSelectors,
  sessionWindowSelectors,
} from "../fixtures/selectors";
import { expect, test as base } from "../fixtures/test";
import { ensureProjectWorkspace, completeOnboardingIfPrompted } from "../fixtures/workspace";

const execFileAsync = promisify(execFile);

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

const browserLifecycleAgent = "browser-lifecycle-agent";
const agyNativeAgent = "browser-agy-native-agent";
const mockAgentProvider = "acpmock";
const catalogModel = "qa-browser-model-alt";
const catalogModelLabel = "QA Browser Model Alt";
const overrideProvider = "qa-browser-override";
const driftedDefaultProvider = "gemini";

function browserLifecycleSessionPath(sessionId: string): string {
  return `/agents/${browserLifecycleAgent}/sessions/${sessionId}`;
}

function agyNativeSessionPath(sessionId: string): string {
  return `/agents/${agyNativeAgent}/sessions/${sessionId}`;
}

interface SessionPayload {
  id: string;
  profile_name: string;
  name: string;
  agent_name: string;
  runtime: {
    effective?: {
      model?: string | null;
      provider: string;
      reasoning_effort?: string | null;
    } | null;
    selected?: { model?: string; provider: string } | null;
    status: string;
  };
  state: string;
  workspace_id: string;
}

interface SessionEnvelope {
  session: SessionPayload;
}

interface SessionListEnvelope {
  sessions: SessionPayload[];
}

interface WorkspaceDetailPayload {
  id: string;
  providers: Array<{ name: string }>;
}

interface ProviderCatalogFixture {
  overrideCommand: string;
}

const test = base.extend<{ providerCatalog: ProviderCatalogFixture }>({
  providerCatalog: async ({ runtime }, use) => {
    if (!runtime.paths) {
      throw new Error("provider override browser test requires launch-mode runtime paths");
    }
    const overrideCommand = await readAgentCommand(runtime.paths.homeDir, browserLifecycleAgent);
    const settingsSeed = await seedBrowserSettingsFixtures(runtime, {
      providers: [
        {
          name: overrideProvider,
          settings: {
            command: overrideCommand,
            display_name: "QA Browser Override",
            harness: "acp",
            auth_mode: "none",
            models: {
              default: "qa-browser-model",
              reasoning: { apply: "acp_option" },
              curated: [
                {
                  id: "qa-browser-model",
                  display_name: "QA Browser Model",
                  supports_reasoning: true,
                  reasoning_efforts: ["low", "medium", "high"],
                  default_reasoning_effort: "medium",
                },
                ...Array.from({ length: 30 }, (_, index) => {
                  const suffix = (index + 1).toString().padStart(2, "0");
                  return {
                    id: `qa-browser-model-${suffix}`,
                    display_name: `QA Browser Model ${suffix}`,
                  };
                }),
              ],
            },
          },
        },
      ],
    });

    try {
      await use({ overrideCommand });
    } finally {
      await cleanupBrowserSettingsFixtures(runtime, settingsSeed);
    }
  },
});

test.use({
  runtimeOptions: {
    env: { PATH: ["/usr/bin", "/bin"].join(path.delimiter) },
    modelsDevEnabled: false,
    seed: {
      mockAgents: [
        {
          fixturePath: browserLifecycleFixture,
          fixtureAgent: browserLifecycleAgent,
        },
        {
          fixturePath: browserLifecycleFixture,
          fixtureAgent: agyNativeAgent,
        },
      ],
    },
  },
});

test("operator can create a provider/model override session and attach without losing provider truth", async ({
  appPage,
  browserArtifacts,
  providerCatalog,
  runtime,
}) => {
  if (!runtime.paths) {
    throw new Error("provider override browser test requires launch-mode runtime paths");
  }

  const ui = sessionLifecycleSelectors(appPage);
  const workspaceRoot = await mkdtemp(
    path.join(os.tmpdir(), "compozy-provider-override-workspace-")
  );
  const { overrideCommand } = providerCatalog;
  await writeWorkspaceConfig({
    rootDir: workspaceRoot,
    defaultProvider: mockAgentProvider,
    overrideCommand,
    includeOverride: true,
  });

  const workspace = await runtime.resolveWorkspace(workspaceRoot);
  const workspaceDetail = await runtime.requestJSON<WorkspaceDetailPayload>(
    `/api/workspaces/${encodeURIComponent(workspace.id)}`
  );

  await appPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(ui);
  await expect(ui.osDesktop).toBeVisible();
  await switchWorkspace(appPage, workspace.id, workspace.name);
  const agentsWin = await openAppWindow(appPage, "Agents", "agents");
  const fleet = sessionLifecycleSelectors(agentsWin);
  await expect.poll(() => new URL(appPage.url()).pathname).toBe("/agents");
  await expect(fleet.agentRow(browserLifecycleAgent)).toBeVisible();

  await fleet.agentRow(browserLifecycleAgent).click();
  await expect.poll(() => new URL(appPage.url()).pathname).toBe(`/agents/${browserLifecycleAgent}`);
  await expect(fleet.agentPageNewSession).toBeVisible();
  await fleet.agentPageNewSession.click();

  await expect(appPage.getByTestId("session-create-dialog")).toBeVisible();
  const createRequestPromise = appPage.waitForRequest(
    request => request.method() === "POST" && new URL(request.url()).pathname === "/api/sessions"
  );
  const createResponsePromise = appPage.waitForResponse(
    response =>
      response.request().method() === "POST" && new URL(response.url()).pathname === "/api/sessions"
  );

  await appPage.getByTestId("session-create-submit").click();

  const createRequest = await createRequestPromise;
  const createResponse = await createResponsePromise;
  expect(createRequest.postDataJSON()).toMatchObject({
    agent_name: browserLifecycleAgent,
    workspace: workspace.id,
  });
  expect(createResponse.ok()).toBeTruthy();

  const createdSession = (await createResponse.json()) as SessionEnvelope;
  expect(createdSession.session.runtime.status).toBe("unbound");

  await expect
    .poll(() => new URL(appPage.url()).pathname)
    .toBe(browserLifecycleSessionPath(createdSession.session.id));
  const sessionWin = sessionWindow(appPage, createdSession.session.id);
  const sessionUi = sessionWindowSelectors(sessionWin, appPage);
  await expect(sessionWin).toBeVisible();
  await sessionUi.sessionRowActions(createdSession.session.id).click();
  await sessionUi.sessionRowMenuItem("rename", createdSession.session.id).click();
  const renameResponsePromise = appPage.waitForResponse(
    response =>
      response.request().method() === "PATCH" &&
      new URL(response.url()).pathname ===
        sessionAPIPath(createdSession.session.workspace_id, createdSession.session.id)
  );
  await appPage.getByTestId("session-rename-name").fill("Provider override review");
  await appPage.getByTestId("session-rename-confirm").click();
  const renameResponse = await renameResponsePromise;
  expect(new URL(renameResponse.url()).searchParams.get("profile")).toBe(
    createdSession.session.profile_name
  );
  expect(renameResponse.ok()).toBe(true);
  await expect(sessionWin.locator('[data-slot="topbar-title"]')).toContainText(
    "Provider override review"
  );
  await assertSessionNameParity(
    runtime,
    createdSession.session.workspace_id,
    createdSession.session.id,
    "Provider override review"
  );
  const runtimeTrigger = sessionWin.getByTestId("session-prompt-runtime-select");
  await runtimeTrigger.click();
  await expect(appPage.getByTestId("runtime-selector-popup")).toBeVisible();
  const railProviders = await appPage
    .locator('[role="radiogroup"] [data-rail]')
    .evaluateAll(items =>
      items
        .map(item => item.getAttribute("data-rail"))
        .filter((value): value is string => Boolean(value) && value !== "all" && value !== "fav")
        .sort()
    );
  expect(railProviders).toEqual(workspaceDetail.providers.map(provider => provider.name).sort());
  await appPage.locator(`[data-rail="${overrideProvider}"]`).click();
  const selectorScroll = appPage.getByTestId("runtime-selector-scroll");
  await expect
    .poll(() => selectorScroll.evaluate(element => element.scrollHeight > element.clientHeight))
    .toBe(true);
  const documentScrollBefore = await appPage.evaluate(() => document.scrollingElement?.scrollTop);
  await selectorScroll.hover();
  await appPage.mouse.wheel(0, 100_000);
  await expect.poll(() => selectorScroll.evaluate(element => element.scrollTop)).toBeGreaterThan(0);
  await appPage.mouse.wheel(0, 1_000);
  expect(await appPage.evaluate(() => document.scrollingElement?.scrollTop)).toBe(
    documentScrollBefore
  );
  await appPage.getByTestId("runtime-selector-search").fill("qa-browser-model");
  await appPage
    .locator(`[data-provider="${overrideProvider}"][data-model="qa-browser-model"]`)
    .click();
  await appPage.keyboard.press("Escape");
  await sessionUi.composerTextarea.fill(SESSION_CREATE_FIRST_MESSAGE);
  await expect(appPage.getByTestId("runtime-selector-popup")).toBeHidden();
  await expect(sessionUi.composerTextarea).toBeFocused();
  const promptRequestPromise = appPage.waitForRequest(
    request => request.method() === "POST" && request.url().endsWith("/prompt")
  );
  await sessionUi.composerTextarea.press("Enter");
  expect((await promptRequestPromise).postDataJSON()).toMatchObject({
    message: SESSION_CREATE_FIRST_MESSAGE,
    runtime: { model: "qa-browser-model", provider: overrideProvider },
  });
  await waitForSeedSessionActive(runtime, createdSession.session.id);
  // The window topbar spends its status zone on the PR chip; the row mark names the provider.
  await expect(
    sessionWin.getByTestId(`session-provider-mark-${createdSession.session.id}`)
  ).toHaveAttribute("data-kind", overrideProvider);
  await browserArtifacts.captureScreenshot("session-provider-created", appPage);

  await assertSessionParity(
    runtime,
    createdSession.session.workspace_id,
    createdSession.session.id,
    overrideProvider
  );
  const focusedAgentsWin = await openAppWindow(appPage, "Agents", "agents");
  await closeAppWindow(appPage, focusedAgentsWin);

  await writeWorkspaceConfig({
    rootDir: workspaceRoot,
    defaultProvider: driftedDefaultProvider,
    overrideCommand,
    includeOverride: true,
  });
  await sessionUi.expectStopAvailable(true);
  await expect(
    sessionWin.getByTestId(`session-provider-mark-${createdSession.session.id}`)
  ).toHaveAttribute("data-kind", overrideProvider);
  await assertSessionParity(
    runtime,
    createdSession.session.workspace_id,
    createdSession.session.id,
    overrideProvider
  );
  await sessionUi.stopSession();
  await sessionUi.expectStopAvailable(false);
});

test("operator selects an exact AGY catalog model and keeps agy session attribution", async ({
  appPage,
  browserArtifacts,
  providerCatalog,
  runtime,
}) => {
  test.setTimeout(300_000);
  if (!runtime.paths) {
    throw new Error("provider override browser test requires launch-mode runtime paths");
  }

  const agyModel = "gemini-4-hydrogen";
  const agyArgonModel = "gemini-4-argon";
  // The overlay points the built-in `agy` at the deterministic peer agent that
  // reannounces per-model thought levels, and curates both advertised logical
  // IDs. Provider overlays apply on restart, so the test restarts the daemon
  // once, then drives the real picker-to-session path with no Google account.
  const agyNativeCommand = await readAgentCommand(runtime.paths.homeDir, agyNativeAgent);
  const agySeed = await seedBrowserSettingsFixtures(runtime, {
    providers: [
      {
        name: "agy",
        settings: {
          command: agyNativeCommand,
          auth_acp_method: "oauth-personal",
          models: {
            curated: [
              { id: agyModel, display_name: "Gemini 4 Hydrogen" },
              { id: agyArgonModel, display_name: "Gemini 4 Argon" },
            ],
          },
        },
      },
    ],
  });
  try {
    const restartResponse = await runtime.requestJSON<{ operation_id: string }>(
      "/api/settings/actions/restart",
      { method: "POST", body: JSON.stringify({}) }
    );
    await expect
      .poll(
        async () => {
          try {
            const payload = await runtime.requestJSON<{ status: string }>(
              `/api/settings/actions/restart/${encodeURIComponent(restartResponse.operation_id)}`
            );
            return payload.status;
          } catch {
            return "unavailable";
          }
        },
        { timeout: 120_000 }
      )
      .toBe("ready");
    await reloadDaemonServedPage(appPage, runtime, "/", {});

    await expect
      .poll(
        async () => {
          const catalog = await runtime.requestJSON<{
            models: Array<{
              provider_id: string;
              model_id: string;
              availability_state?: string;
              reasoning_efforts?: string[];
            }>;
          }>("/api/model-catalog/models?view=all&include_stale=true");
          const agyRows = catalog.models.filter(
            row => row.provider_id === "agy" && row.availability_state === "available_live"
          );
          return agyRows
            .map(row => `${row.model_id}:${(row.reasoning_efforts ?? []).join("|")}`)
            .sort()
            .join(",");
        },
        { timeout: 60_000 }
      )
      .toBe(`${agyArgonModel}:low|medium|high,${agyModel}:low|medium|high|xhigh`);

    const ui = sessionLifecycleSelectors(appPage);
    const workspaceRoot = await mkdtemp(path.join(os.tmpdir(), "compozy-agy-override-workspace-"));
    await writeWorkspaceConfig({
      rootDir: workspaceRoot,
      defaultProvider: mockAgentProvider,
      overrideCommand: providerCatalog.overrideCommand,
      includeOverride: false,
    });

    const workspace = await runtime.resolveWorkspace(workspaceRoot);

    await appPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
    await completeOnboardingIfPrompted(ui);
    await expect(ui.osDesktop).toBeVisible();
    await switchWorkspace(appPage, workspace.id, workspace.name);
    const agentsWin = await openAppWindow(appPage, "Agents", "agents");
    const fleet = sessionLifecycleSelectors(agentsWin);
    await expect.poll(() => new URL(appPage.url()).pathname).toBe("/agents");
    await expect(fleet.agentRow(agyNativeAgent)).toBeVisible();

    // The AGY journey verifies the picker and attribution, not permission
    // enforcement, so it runs under the AGY agent's approve-all policy.
    await fleet.agentRow(agyNativeAgent).click();
    await expect.poll(() => new URL(appPage.url()).pathname).toBe(`/agents/${agyNativeAgent}`);
    await fleet.agentPageNewSession.click();
    await expect(appPage.getByTestId("session-create-dialog")).toBeVisible();
    const createResponsePromise = appPage.waitForResponse(
      response =>
        response.request().method() === "POST" &&
        new URL(response.url()).pathname === "/api/sessions"
    );
    await appPage.getByTestId("session-create-submit").click();
    const createdSession = (await (await createResponsePromise).json()) as SessionEnvelope;
    expect(createdSession.session.runtime.status).toBe("unbound");
    await expect
      .poll(() => new URL(appPage.url()).pathname)
      .toBe(agyNativeSessionPath(createdSession.session.id));
    const sessionWin = sessionWindow(appPage, createdSession.session.id);
    const sessionUi = sessionWindowSelectors(sessionWin, appPage);
    await expect(sessionWin).toBeVisible();

    const runtimeTrigger = sessionWin.getByTestId("session-prompt-runtime-select");
    await runtimeTrigger.click();
    await expect(appPage.getByTestId("runtime-selector-popup")).toBeVisible();
    await appPage.locator('[data-rail="agy"]').click();
    // The same choice can appear in Recent and in its provider section.
    // Search the catalog by its exact ID to select a single provider row.
    const chooseAgyModel = async (model: string) => {
      const popup = appPage.getByTestId("runtime-selector-popup");
      await popup.getByTestId("runtime-selector-search").fill(model);
      const row = popup.locator(`[data-provider="agy"][data-model="${model}"]`);
      await expect(row).toHaveCount(1, { timeout: 30_000 });
      await row.click();
    };
    await chooseAgyModel(agyModel);
    const reasoningStrip = appPage.getByTestId("runtime-selector-reasoning");
    await expect(reasoningStrip).toHaveAttribute("data-reasoning-mode", "levels");
    const reasoningSlider = reasoningStrip.getByRole("slider");
    await expect(reasoningSlider).toBeEnabled();
    // Hydrogen reannounces four levels; the fourth stop is its own xhigh and the
    // highest offered level is not a universal `max`.
    await expect(reasoningSlider).toHaveAttribute("aria-valuemax", "3");
    await reasoningSlider.press("End");
    await expect(reasoningSlider).toHaveAttribute("aria-valuetext", "Extra high");

    // Argon reannounces three levels only: switching models re-evaluates the new
    // model's supported set instead of borrowing Hydrogen's fourth.
    await chooseAgyModel(agyArgonModel);
    await expect(reasoningSlider).toBeEnabled();
    await expect(reasoningSlider).toHaveAttribute("aria-valuemax", "2");
    await reasoningSlider.press("End");
    await expect(reasoningSlider).toHaveAttribute("aria-valuetext", "High");
    await expect(reasoningStrip.getByText("Max", { exact: true })).toHaveCount(0);
    await expect(reasoningStrip.getByText("Extra high", { exact: true })).toHaveCount(0);

    // The advertised thought_level option stays the reasoning slider rather than a
    // duplicate raw advanced control.
    await expect(appPage.getByTestId("runtime-selector-option-thought_level")).toHaveCount(0);
    await expect(appPage.getByTestId("runtime-selector-advanced-toggle")).toHaveCount(0);

    await chooseAgyModel(agyModel);
    await expect(reasoningSlider).toBeEnabled();
    await expect(reasoningSlider).toHaveAttribute("aria-valuemax", "3");
    await reasoningSlider.press("End");
    await expect(reasoningSlider).toHaveAttribute("aria-valuetext", "Extra high");
    await appPage.keyboard.press("Escape");
    await expect(appPage.getByTestId("runtime-selector-popup")).toBeHidden();

    await sessionUi.composerTextarea.fill(SESSION_CREATE_FIRST_MESSAGE);
    const promptRequestPromise = appPage.waitForRequest(
      request => request.method() === "POST" && request.url().endsWith("/prompt")
    );
    await sessionUi.composerTextarea.press("Enter");
    expect((await promptRequestPromise).postDataJSON()).toMatchObject({
      message: SESSION_CREATE_FIRST_MESSAGE,
      runtime: { model: agyModel, provider: "agy", reasoning_effort: "xhigh" },
    });

    await waitForSeedSessionActive(runtime, createdSession.session.id);
    await expect
      .poll(async () => {
        const rehydrated = await runtime.requestJSON<SessionEnvelope>(
          sessionAPIPath(createdSession.session.workspace_id, createdSession.session.id)
        );
        return rehydrated.session.runtime.effective;
      })
      .toMatchObject({ provider: "agy", model: agyModel, reasoning_effort: "xhigh" });
    await expect(runtimeTrigger).toContainText("Gemini 4 Hydrogen");
    await expect(
      sessionWin.getByTestId(`session-provider-mark-${createdSession.session.id}`)
    ).toHaveAttribute("data-kind", "agy");
    await assertSessionParity(
      runtime,
      createdSession.session.workspace_id,
      createdSession.session.id,
      "agy"
    );
    await browserArtifacts.captureScreenshot("session-provider-agy-attribution", appPage);

    await sessionUi.openSessionActions();
    if (await sessionUi.stopButton.isVisible().catch(() => false)) {
      await sessionUi.stopSession();
      await sessionUi.expectStopAvailable(false);
    } else {
      await sessionUi.closeSessionActions();
    }
  } finally {
    await cleanupBrowserSettingsFixtures(runtime, agySeed);
  }
});

test("operator persists an advertised model and non-empty reasoning effort on the created session", async ({
  appPage,
  runtime,
}) => {
  const ui = sessionLifecycleSelectors(appPage);

  await ensureProjectWorkspace(appPage, runtime);
  await expect(ui.osDesktop).toBeVisible();
  const agentsWin = await openAppWindow(appPage, "Agents", "agents");
  const fleet = sessionLifecycleSelectors(agentsWin);
  await expect.poll(() => new URL(appPage.url()).pathname).toBe("/agents");
  await expect(fleet.agentRow(browserLifecycleAgent)).toBeVisible();

  await fleet.agentRow(browserLifecycleAgent).click();
  await expect.poll(() => new URL(appPage.url()).pathname).toBe(`/agents/${browserLifecycleAgent}`);
  await fleet.agentPageNewSession.click();
  await expect(appPage.getByTestId("session-create-dialog")).toBeVisible();

  const createRequestPromise = appPage.waitForRequest(
    request => request.method() === "POST" && new URL(request.url()).pathname === "/api/sessions"
  );
  const createResponsePromise = appPage.waitForResponse(
    response =>
      response.request().method() === "POST" && new URL(response.url()).pathname === "/api/sessions"
  );
  await appPage.getByTestId("session-create-submit").click();

  const createRequest = await createRequestPromise;
  const createResponse = await createResponsePromise;
  expect(createRequest.postDataJSON()).toMatchObject({
    agent_name: browserLifecycleAgent,
  });
  expect(createResponse.ok()).toBe(true);

  const created = (await createResponse.json()) as SessionEnvelope;
  expect(created.session.runtime.status).toBe("unbound");
  await expect
    .poll(() => new URL(appPage.url()).pathname)
    .toBe(browserLifecycleSessionPath(created.session.id));
  const sessionWin = sessionWindow(appPage, created.session.id);
  await expect(sessionWin).toBeVisible();
  const sessionUi = sessionWindowSelectors(sessionWin, appPage);
  const runtimeTrigger = sessionWin.getByTestId("session-prompt-runtime-select");
  await runtimeTrigger.click();
  const catalogRow = appPage.locator(
    `[data-provider="${mockAgentProvider}"][data-model="${catalogModel}"]`
  );
  await expect(catalogRow).toBeVisible();
  await catalogRow.click();
  const reasoningStrip = appPage.getByTestId("runtime-selector-reasoning");
  await expect(reasoningStrip).toHaveAttribute("data-reasoning-mode", "levels");
  const reasoningSlider = reasoningStrip.getByRole("slider");
  await expect(reasoningSlider).toBeEnabled();
  await reasoningSlider.press("End");
  await expect(reasoningSlider).toHaveAttribute("aria-valuetext", "High");
  await appPage.keyboard.press("Escape");
  await expect(appPage.getByRole("dialog", { name: "Choose model" })).toBeHidden();
  await expect(runtimeTrigger).toContainText(catalogModelLabel);
  await expect(runtimeTrigger).toContainText("High");
  const promptRequestPromise = appPage.waitForRequest(
    request => request.method() === "POST" && request.url().endsWith("/prompt")
  );
  await sessionUi.composerTextarea.fill(SESSION_CREATE_FIRST_MESSAGE);
  await sessionUi.composerTextarea.press("Enter");
  expect((await promptRequestPromise).postDataJSON()).toMatchObject({
    message: SESSION_CREATE_FIRST_MESSAGE,
    runtime: {
      model: catalogModel,
      provider: mockAgentProvider,
      reasoning_effort: "high",
    },
  });

  await expect
    .poll(async () => {
      const rehydrated = await runtime.requestJSON<SessionEnvelope>(
        sessionAPIPath(created.session.workspace_id, created.session.id)
      );
      return rehydrated.session.runtime.effective;
    })
    .toMatchObject({
      provider: mockAgentProvider,
      model: catalogModel,
      reasoning_effort: "high",
    });
});

test("operator reopens a User session with the model saved in its owner profile", async ({
  appPage,
  runtime,
}) => {
  await ensureProjectWorkspace(appPage, runtime);
  const profile = "runtime-selection";
  await runtime.requestJSON("/api/profiles", {
    method: "POST",
    body: JSON.stringify({ name: profile, color: "#4ea7fc", icon: "briefcase" }),
  });
  await appPage.reload({ waitUntil: "domcontentloaded" });
  const profiles = profilesOperatorSelectors(appPage);
  await profiles.switcher.click();
  await profiles.switcherOption(profile).click();
  await expect(profiles.switcher).toHaveAccessibleName(`Profile: ${profile}`);
  await focusUserScope(appPage);

  const { session } = await runtime.requestJSON<OperationResponse<"createSession", 201>>(
    `/api/sessions?profile=${profile}`,
    {
      method: "POST",
      body: JSON.stringify({ agent_name: browserLifecycleAgent, workspace: "@user" }),
    }
  );
  expect(session).toMatchObject({ profile_name: profile, scope: "user" });
  expect(session).not.toHaveProperty("workspace_id");

  const sessionPath = browserLifecycleSessionPath(session.id);
  const scopedCatalogs = Promise.all(
    ["/api/providers", "/api/model-catalog/models"].map(path =>
      appPage.waitForResponse(response => {
        const url = new URL(response.url());
        return url.pathname === path && url.searchParams.get("profile") === profile;
      })
    )
  );
  await appPage.goto(runtime.url(sessionPath));
  const win = sessionWindow(appPage, session.id);
  const runtimeTrigger = win.getByTestId("session-prompt-runtime-select");
  await expect(runtimeTrigger).toBeEnabled();
  for (const response of await scopedCatalogs) expect(response.ok()).toBe(true);
  await runtimeTrigger.click();
  await appPage
    .locator(`[data-provider="${mockAgentProvider}"][data-model="${catalogModel}"]`)
    .click();
  await appPage.keyboard.press("Escape");
  await expect
    .poll(async () => {
      const saved = await runtime.requestJSON<OperationResponse<"getSession", 200>>(
        `${sessionAPIPath("@user", session.id)}?profile=${profile}`
      );
      return saved.session.runtime.selected;
    })
    .toMatchObject({ model: catalogModel, provider: mockAgentProvider });

  await closeAppWindow(appPage, win);
  await appPage.goto(runtime.url(sessionPath));
  await expect(runtimeTrigger).toContainText(catalogModelLabel);
});

const openCodeJourneyAgent = "opencode-journey";
const openCodeJourneyModel = "openrouter/acme/coding-default";
const openCodeJourneyModelLabel = "Coding default";
const openCodeJourneyEffort = "high";
const openCodeJourneyV2Model = "openai/qa-next";
const openCodeBrowserFixture = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "..",
  "..",
  "..",
  "internal",
  "testutil",
  "acpmock",
  "testdata",
  "opencode_browser_fixture.json"
);

function shellEscape(value: string): string {
  return `'${value.replaceAll("'", `'\\''`)}'`;
}

function openCodeCallArgs(raw: string): string[] {
  return raw
    .split("\n")
    .filter(line => line.startsWith("args="))
    .map(line => line.slice("args=".length));
}

async function writeOpenCodeBrowserData(dataDir: string, major: "1" | "2"): Promise<void> {
  await writeFile(path.join(dataDir, "major"), `${major}\n`, "utf8");
  await writeFile(
    path.join(dataDir, "version"),
    major === "1" ? "opencode v1.18.33\n" : "opencode v2.0.32\n",
    "utf8"
  );
  await writeFile(
    path.join(dataDir, "v1.txt"),
    [
      "openrouter/acme/coding-default",
      '{"name":"Coding default","capabilities":{"reasoning":true,"toolcall":true},"limit":{"context":262144},"variants":{"high":{},"low":{}}}',
      "openai/qa-next",
      '{"name":"QA Next","limit":{"context":128000}}',
      "",
    ].join("\n"),
    "utf8"
  );
  await writeFile(
    path.join(dataDir, "v2.json"),
    JSON.stringify({
      data: [
        {
          providerID: "openai",
          id: "qa-next",
          name: "QA Next",
          enabled: true,
          limit: { context: 400000, input: 200000, output: 64000 },
          capabilities: { tools: true },
          variants: [{ id: "high" }, { id: "low" }],
          status: "active",
        },
        {
          providerID: "openrouter",
          id: "acme/coding-default",
          name: "Coding default",
          enabled: true,
          limit: { context: 300000, input: 200000, output: 64000 },
          capabilities: { tools: true },
          variants: [{ id: "high" }, { id: "low" }],
        },
      ],
    }),
    "utf8"
  );
}

const openCodeBrowserV2Helper = `const http = require("node:http");
const fs = require("node:fs");
const path = require("node:path");

if (!process.argv.slice(2).includes("serve")) {
  process.exit(1);
}
const dataDir = process.env.OPENCODE_BROWSER_DATA_DIR || "";
if (!dataDir) {
  process.exit(1);
}
const expectedAuth = "Basic " + Buffer.from("opencode:" + (process.env.OPENCODE_SERVER_PASSWORD || "")).toString("base64");
const server = http.createServer((req, res) => {
  if (req.headers.authorization !== expectedAuth) {
    res.writeHead(401, { "WWW-Authenticate": 'Basic realm="opencode"' });
    res.end();
    return;
  }
  if ((req.url || "").startsWith("/api/plugin")) {
    res.writeHead(200, { "Content-Type": "application/json" });
    res.end(JSON.stringify({ data: [{ id: "fixture-plugin" }] }));
    return;
  }
  if ((req.url || "").startsWith("/api/model")) {
    try {
      const body = fs.readFileSync(path.join(dataDir, "v2.json"), "utf8");
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(body);
    } catch {
      res.writeHead(500);
      res.end();
    }
    return;
  }
  res.writeHead(404);
  res.end();
});
server.listen(0, "127.0.0.1", () => {
  const address = server.address();
  process.stdout.write("opencode fixture banner\\n");
  process.stdout.write(JSON.stringify({ url: "http://127.0.0.1:" + address.port }) + "\\n");
});
let stopping = false;
const stop = () => {
  if (stopping) return;
  stopping = true;
  server.close(() => process.exit(0));
  setTimeout(() => process.exit(0), 250).unref();
};
process.stdin.resume();
process.stdin.on("end", stop);
process.stdin.on("close", stop);
`;

async function installOpenCodeBrowserFixture(input: {
  homeDir: string;
  dataDir: string;
  callsLog: string;
  diagnosticsPath: string;
}): Promise<string> {
  const driverPath = path.join(input.homeDir, "bin", "acpmock-driver");
  const opencodePath = path.join(input.homeDir, "bin", "opencode");
  const v2HelperPath = path.join(input.dataDir, "opencode-v2-helper.cjs");
  await writeFile(v2HelperPath, openCodeBrowserV2Helper, "utf8");
  const script = [
    "#!/bin/sh",
    `printf 'exe=%s\\nargs=%s\\n' "$0" "$*" >> ${shellEscape(input.callsLog)}`,
    `data=${shellEscape(input.dataDir)}`,
    'major="$(cat "$data/major")"',
    'case "$1" in',
    '  --version) cat "$data/version";;',
    '  models) if [ "$major" = "1" ]; then cat "$data/v1.txt"; else echo "unexpected opencode discovery: $* (fixture major $major)" >&2; exit 1; fi;;',
    '  serve) if [ "$major" != "2" ]; then echo "unexpected opencode serve: $* (fixture major $major)" >&2; exit 1; fi',
    `    export OPENCODE_BROWSER_DATA_DIR="$data"`,
    `    exec ${shellEscape(process.execPath)} ${shellEscape(v2HelperPath)} "$@";;`,
    '  acp) if [ "$#" -ne 1 ]; then echo "unexpected opencode acp args: $*" >&2; exit 1; fi',
    `    exec ${shellEscape(driverPath)} --fixture ${shellEscape(openCodeBrowserFixture)} --agent opencode-browser --diagnostics ${shellEscape(input.diagnosticsPath)} --provider opencode;;`,
    '  *) echo "unexpected opencode command: $*" >&2; exit 1;;',
    "esac",
    "",
  ].join("\n");
  await writeFile(opencodePath, script, "utf8");
  await chmod(opencodePath, 0o755);
  return opencodePath;
}

async function createOpenCodeJourneyAgent(homeDir: string): Promise<void> {
  // No command override: the journey exercises the inherited `opencode acp` launch.
  const agentDir = path.join(homeDir, "agents", openCodeJourneyAgent);
  await mkdir(agentDir, { recursive: true });
  await writeFile(
    path.join(agentDir, "AGENT.md"),
    [
      "---",
      `name: ${openCodeJourneyAgent}`,
      "provider: opencode",
      "---",
      "",
      "You are a coding assistant.",
      "",
    ].join("\n"),
    "utf8"
  );
}

async function readTranscriptText(
  runtime: {
    requestJSON: <T>(pathname: string, init?: RequestInit) => Promise<T>;
  },
  workspaceID: string,
  sessionID: string
): Promise<string> {
  const payload = await runtime.requestJSON<{ entries: Array<{ message: unknown }> }>(
    sessionAPIPath(workspaceID, sessionID, "/transcript")
  );
  return JSON.stringify(payload.entries.map(entry => entry.message));
}

async function pollSessionEffective(
  runtime: {
    requestJSON: <T>(pathname: string, init?: RequestInit) => Promise<T>;
  },
  workspaceID: string,
  sessionID: string
): Promise<NonNullable<SessionPayload["runtime"]["effective"]>> {
  const record = await runtime.requestJSON<SessionEnvelope>(sessionAPIPath(workspaceID, sessionID));
  return record.session.runtime.effective as NonNullable<SessionPayload["runtime"]["effective"]>;
}

async function assertOpenCodeJourneyParity(
  runtime: {
    requestJSON: <T>(pathname: string, init?: RequestInit) => Promise<T>;
    requestOperatorJSON?: <T>(pathname: string, init?: RequestInit) => Promise<T>;
    paths?: { cliShim: string; homeDir: string; operatorHomeDir: string };
  },
  workspaceID: string,
  sessionID: string,
  expected: { provider: string; model: string; reasoning_effort?: string }
): Promise<void> {
  const httpRecord = await runtime.requestJSON<SessionEnvelope>(
    sessionAPIPath(workspaceID, sessionID)
  );
  expect(httpRecord.session.runtime.effective).toMatchObject(expected);

  if (!runtime.requestOperatorJSON) {
    throw new Error("opencode journey parity check requires operator UDS access");
  }
  const udsRecord = await runtime.requestOperatorJSON<SessionEnvelope>(
    sessionAPIPath(workspaceID, sessionID)
  );
  expect(udsRecord.session.runtime.effective).toMatchObject(expected);

  if (!runtime.paths) {
    throw new Error("opencode journey parity check requires runtime CLI paths");
  }
  const { stdout } = await execFileAsync(
    runtime.paths.cliShim,
    ["session", "list", "--all", "-o", "json"],
    { env: cliEnv(runtime.paths) }
  );
  const cliRecord = (JSON.parse(stdout) as SessionListEnvelope).sessions.find(
    session => session.id === sessionID
  );
  expect(cliRecord?.runtime.effective).toMatchObject(expected);
}

async function countOpenCodePromptTurns(
  diagnosticsPath: string,
  sessionID: string
): Promise<number> {
  const raw = await readFile(diagnosticsPath, "utf8");
  let count = 0;
  for (const line of raw.split("\n")) {
    if (line.trim() === "") {
      continue;
    }
    const record = JSON.parse(line) as {
      compozy_session_id?: string;
      lifecycle_event?: string;
      prompt_index?: number;
    };
    if (
      record.compozy_session_id === sessionID &&
      (record.lifecycle_event ?? "") === "" &&
      (record.prompt_index ?? 0) > 0
    ) {
      count += 1;
    }
  }
  return count;
}

test("operator discovers, selects, and completes prompts on both native OpenCode majors", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  if (!runtime.paths) {
    throw new Error("opencode journey browser test requires launch-mode runtime paths");
  }

  const dataDir = await mkdtemp(path.join(os.tmpdir(), "compozy-opencode-e2e-"));
  const callsLog = path.join(dataDir, "calls.log");
  const diagnosticsPath = path.join(
    runtime.paths.homeDir,
    "logs",
    "acpmock",
    "opencode-browser.jsonl"
  );
  await writeOpenCodeBrowserData(dataDir, "1");
  const opencodePath = await installOpenCodeBrowserFixture({
    homeDir: runtime.paths.homeDir,
    dataDir,
    callsLog,
    diagnosticsPath,
  });
  await createOpenCodeJourneyAgent(runtime.paths.homeDir);
  const agentDef = await readFile(
    path.join(runtime.paths.homeDir, "agents", openCodeJourneyAgent, "AGENT.md"),
    "utf8"
  );
  expect(agentDef).not.toMatch(/^command:/m);

  // A retired curated model must not hide live rows in the provider rail.
  await seedBrowserSettingsFixtures(runtime, {
    providers: [
      {
        name: "opencode",
        settings: {
          models: {
            curated: [{ id: "opencode/retired-model", deprecated: true }],
          },
        },
      },
    ],
  });
  // Automatic title child sessions spawn extra acp calls; disable them so call-log counts isolate discovery.
  const roles = await runtime.requestJSON<{
    config: { auto_title: Record<string, unknown> & { enabled?: boolean } };
  }>("/api/settings/roles");
  if (roles.config.auto_title.enabled !== false) {
    await runtime.requestJSON("/api/settings/roles", {
      method: "PATCH",
      body: JSON.stringify({
        config: { auto_title: { ...roles.config.auto_title, enabled: false } },
      }),
    });
  }

  const ui = sessionLifecycleSelectors(appPage);
  const workspaceRoot = await mkdtemp(
    path.join(os.tmpdir(), "compozy-opencode-journey-workspace-")
  );
  const workspace = await runtime.resolveWorkspace(workspaceRoot);

  await appPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(ui);
  await expect(ui.osDesktop).toBeVisible();
  await switchWorkspace(appPage, workspace.id, workspace.name);
  const agentsWin = await openAppWindow(appPage, "Agents", "agents");
  const fleet = sessionLifecycleSelectors(agentsWin);
  await expect.poll(() => new URL(appPage.url()).pathname).toBe("/agents");
  await expect(fleet.agentRow(openCodeJourneyAgent)).toBeVisible();

  await fleet.agentRow(openCodeJourneyAgent).click();
  await expect.poll(() => new URL(appPage.url()).pathname).toBe(`/agents/${openCodeJourneyAgent}`);
  await expect(fleet.agentPageNewSession).toBeVisible();
  await fleet.agentPageNewSession.click();

  await expect(appPage.getByTestId("session-create-dialog")).toBeVisible();
  const createResponsePromise = appPage.waitForResponse(
    response =>
      response.request().method() === "POST" && new URL(response.url()).pathname === "/api/sessions"
  );
  await appPage.getByTestId("session-create-submit").click();
  const createResponse = await createResponsePromise;
  expect(createResponse.ok()).toBeTruthy();

  const created = (await createResponse.json()) as SessionEnvelope;
  expect(created.session.runtime.status).toBe("unbound");
  await expect
    .poll(() => new URL(appPage.url()).pathname)
    .toBe(`/agents/${openCodeJourneyAgent}/sessions/${created.session.id}`);
  const sessionWin = sessionWindow(appPage, created.session.id);
  const sessionUi = sessionWindowSelectors(sessionWin, appPage);
  await expect(sessionWin).toBeVisible();

  const composer = sessionWin.getByTestId("composer-input").getByRole("textbox");
  const runtimeTrigger = sessionWin.getByTestId("session-prompt-runtime-select");
  await runtimeTrigger.click();
  await expect(appPage.getByTestId("runtime-selector-popup")).toBeVisible();
  await appPage.locator('[data-rail="opencode"]').click();
  await appPage.getByTestId("runtime-selector-refresh").click();
  const v1Row = appPage.locator(`[data-provider="opencode"][data-model="${openCodeJourneyModel}"]`);
  await expect(v1Row).toBeVisible({ timeout: 30_000 });
  const catalog = await runtime.requestJSON<{
    models: Array<{ provider_id: string; model_id: string; curated: boolean }>;
  }>("/api/model-catalog/models?view=all&include_stale=true");
  expect(catalog.models.find(model => model.model_id === openCodeJourneyModel)).toMatchObject({
    provider_id: "opencode",
    curated: false,
  });
  await expect(appPage.getByTestId("runtime-selector-search")).toHaveValue("");
  await expect(appPage.locator('[data-provider="opencode"][data-model]')).toHaveCount(3);
  await expect(v1Row.getByText("openrouter", { exact: true })).toBeVisible();
  expect(
    await appPage
      .locator('[data-provider="opencode"][data-model]')
      .evaluateAll(rows => rows.map(row => row.getAttribute("data-model")))
  ).toEqual([openCodeJourneyV2Model, "opencode/retired-model", openCodeJourneyModel]);
  await v1Row.click();
  const reasoningStrip = appPage.getByTestId("runtime-selector-reasoning");
  await expect(reasoningStrip).toHaveAttribute("data-reasoning-mode", "levels");
  const reasoningSlider = reasoningStrip.getByRole("slider");
  await expect(reasoningSlider).toBeEnabled();
  await reasoningSlider.press("End");
  await expect(reasoningSlider).toHaveAttribute("aria-valuetext", "High");
  await appPage.keyboard.press("Escape");
  await expect(runtimeTrigger).toContainText(openCodeJourneyModelLabel);
  await expect(runtimeTrigger).toContainText("High");

  await composer.fill("opencode browser first prompt");
  const firstPromptRequestPromise = appPage.waitForRequest(
    request => request.method() === "POST" && request.url().endsWith("/prompt")
  );
  await composer.press("Enter");
  expect((await firstPromptRequestPromise).postDataJSON()).toMatchObject({
    message: "opencode browser first prompt",
    runtime: {
      model: openCodeJourneyModel,
      provider: "opencode",
      reasoning_effort: openCodeJourneyEffort,
    },
  });

  await expect
    .poll(() => readTranscriptText(runtime, workspace.id, created.session.id), {
      timeout: 30_000,
    })
    .toContain("opencode browser v1 first response");
  await expect
    .poll(() => pollSessionEffective(runtime, workspace.id, created.session.id), {
      timeout: 30_000,
    })
    .toMatchObject({
      provider: "opencode",
      model: openCodeJourneyModel,
      reasoning_effort: openCodeJourneyEffort,
    });
  await assertOpenCodeJourneyParity(runtime, workspace.id, created.session.id, {
    provider: "opencode",
    model: openCodeJourneyModel,
    reasoning_effort: openCodeJourneyEffort,
  });
  await browserArtifacts.captureScreenshot("opencode-journey-first-prompt", appPage);

  // Hold a turn open so stop and the next prompt prove a fresh process bind.
  await composer.fill("opencode browser interrupted prompt");
  await composer.press("Enter");
  await expect(
    sessionWin.getByText("opencode browser ready for stop", { exact: true })
  ).toBeVisible();
  await sessionUi.expectStopAvailable(true, { timeout: 30_000 });
  await sessionUi.stopSession();
  await expect
    .poll(async () => {
      const record = await runtime.requestJSON<SessionEnvelope>(
        sessionAPIPath(workspace.id, created.session.id)
      );
      return record.session.state;
    })
    .toBe("stopped");
  await expect(sessionWin.getByTestId("session-stopping-row")).not.toBeVisible();
  await composer.fill("opencode browser second prompt");
  const secondPromptRequestPromise = appPage.waitForRequest(
    request => request.method() === "POST" && request.url().endsWith("/prompt")
  );
  await composer.press("Enter");
  expect((await secondPromptRequestPromise).postDataJSON()).toMatchObject({
    message: "opencode browser second prompt",
    runtime: { model: openCodeJourneyModel, provider: "opencode" },
  });
  await expect
    .poll(() => readTranscriptText(runtime, workspace.id, created.session.id), {
      timeout: 30_000,
    })
    .toContain("opencode browser v1 second response");
  await expect
    .poll(() => countOpenCodePromptTurns(diagnosticsPath, created.session.id), {
      timeout: 30_000,
    })
    .toBeGreaterThanOrEqual(2);

  const calls = await readFile(callsLog, "utf8");
  expect(calls).toContain(`exe=${opencodePath}`);
  const acpCallsBeforeV2 = openCodeCallArgs(calls).filter(arg => arg === "acp").length;
  expect(acpCallsBeforeV2).toBeGreaterThan(0);

  await writeOpenCodeBrowserData(dataDir, "2");
  await runtimeTrigger.click();
  await expect(appPage.getByTestId("runtime-selector-popup")).toBeVisible();
  await appPage.locator('[data-rail="opencode"]').click();
  const v2RefreshResponsePromise = appPage.waitForResponse(
    response =>
      response.request().method() === "POST" &&
      new URL(response.url()).pathname === "/api/model-catalog/models/refresh",
    { timeout: 30_000 }
  );
  await appPage.getByTestId("runtime-selector-refresh").click();
  const v2RefreshResponse = await v2RefreshResponsePromise;
  expect(v2RefreshResponse.status()).toBe(200);
  const v2Row = appPage.locator(
    `[data-provider="opencode"][data-model="${openCodeJourneyV2Model}"]`
  );
  await expect(v2Row).toBeVisible({ timeout: 30_000 });
  const callsAfterV2Refresh = await readFile(callsLog, "utf8");
  expect(callsAfterV2Refresh).toContain(`exe=${opencodePath}`);
  const discoveryArgs = openCodeCallArgs(callsAfterV2Refresh);
  expect(discoveryArgs).toContain("serve --stdio --port 0");
  expect(discoveryArgs.filter(arg => arg === "acp")).toHaveLength(acpCallsBeforeV2);
  expect(discoveryArgs.filter(arg => arg === "--version").length).toBeGreaterThanOrEqual(2);
  discoveryArgs.forEach((arg, index) => {
    if (arg === "--version") {
      expect(["models --verbose", "serve --stdio --port 0"]).toContain(
        discoveryArgs[index + 1] ?? ""
      );
    }
  });
  expect(callsAfterV2Refresh).not.toContain("args=api");
  const v2Catalog = await runtime.requestJSON<{
    models: Array<{
      provider_id: string;
      model_id: string;
      display_name?: string;
      curated: boolean;
      deprecated: boolean;
      context_window?: number;
      max_input_tokens?: number;
      max_output_tokens?: number;
      supports_tools?: boolean;
      supports_reasoning?: boolean;
      reasoning_efforts?: string[];
      default_reasoning_effort?: string;
      availability_state: string;
    }>;
  }>("/api/model-catalog/models?view=all&include_stale=true");
  const v2CatalogRow = v2Catalog.models.find(model => model.model_id === openCodeJourneyV2Model);
  expect(v2CatalogRow).toMatchObject({
    provider_id: "opencode",
    model_id: openCodeJourneyV2Model,
    display_name: "QA Next",
    curated: false,
    deprecated: false,
    context_window: 400000,
    max_input_tokens: 200000,
    max_output_tokens: 64000,
    supports_tools: true,
    supports_reasoning: true,
    reasoning_efforts: ["low", "high"],
    availability_state: "available_live",
  });
  expect(v2CatalogRow?.default_reasoning_effort ?? null).toBeNull();
  await expect(appPage.getByTestId("runtime-selector-search")).toHaveValue("");
  await expect(appPage.locator('[data-provider="opencode"][data-model]')).toHaveCount(3);
  await expect(v2Row).toContainText("QA Next");
  await expect(v2Row.getByText("openai", { exact: true })).toBeVisible();
  await v2Row.click();
  await appPage.keyboard.press("Escape");
  const promptTurnsBeforeV2 = await countOpenCodePromptTurns(diagnosticsPath, created.session.id);
  expect(promptTurnsBeforeV2).toBeGreaterThanOrEqual(2);
  await composer.fill("opencode browser v2 prompt");
  const v2PromptRequestPromise = appPage.waitForRequest(
    request => request.method() === "POST" && request.url().endsWith("/prompt")
  );
  await composer.press("Enter");
  expect((await v2PromptRequestPromise).postDataJSON()).toMatchObject({
    message: "opencode browser v2 prompt",
    runtime: { model: openCodeJourneyV2Model, provider: "opencode" },
  });
  await expect
    .poll(() => readTranscriptText(runtime, workspace.id, created.session.id), {
      timeout: 30_000,
    })
    .toContain("opencode browser v2 response");
  await expect
    .poll(() => pollSessionEffective(runtime, workspace.id, created.session.id), {
      timeout: 30_000,
    })
    .toMatchObject({ provider: "opencode", model: openCodeJourneyV2Model });
  // Only the acp fixture branch invokes the mock driver that appends this diagnostic turn.
  await expect
    .poll(() => countOpenCodePromptTurns(diagnosticsPath, created.session.id), {
      timeout: 30_000,
    })
    .toBeGreaterThan(promptTurnsBeforeV2);
  await assertOpenCodeJourneyParity(runtime, workspace.id, created.session.id, {
    provider: "opencode",
    model: openCodeJourneyV2Model,
  });

  await sessionUi.openSessionActions();
  if (await sessionUi.stopButton.isVisible()) {
    await sessionUi.stopSession();
    await sessionUi.expectStopAvailable(false);
  } else {
    await sessionUi.closeSessionActions();
  }
});

async function assertSessionParity(
  runtime: {
    requestJSON: <T>(pathname: string, init?: RequestInit) => Promise<T>;
    requestOperatorJSON?: <T>(pathname: string, init?: RequestInit) => Promise<T>;
    paths?: { cliShim: string; homeDir: string; operatorHomeDir: string };
  },
  workspaceID: string,
  sessionID: string,
  expectedProvider: string
): Promise<void> {
  const path = sessionAPIPath(workspaceID, sessionID);
  // The runtime binds after the first prompt is admitted; wait for the daemon's effective truth.
  await expect
    .poll(async () => {
      const httpRecord = await runtime.requestJSON<SessionEnvelope>(path);
      return httpRecord.session.runtime.effective?.provider;
    })
    .toBe(expectedProvider);

  if (!runtime.requestOperatorJSON) {
    throw new Error("provider override parity check requires operator UDS access");
  }
  const udsRecord = await runtime.requestOperatorJSON<SessionEnvelope>(path);
  expect(udsRecord.session.runtime.effective?.provider).toBe(expectedProvider);

  if (!runtime.paths) {
    throw new Error("provider override parity check requires runtime CLI paths");
  }
  const { stdout } = await execFileAsync(
    runtime.paths.cliShim,
    ["session", "list", "--all", "-o", "json"],
    {
      env: cliEnv(runtime.paths),
    }
  );
  const cliRecords = (JSON.parse(stdout) as SessionListEnvelope).sessions;
  const cliRecord = cliRecords.find(session => session.id === sessionID);
  expect(cliRecord?.runtime.effective?.provider).toBe(expectedProvider);
}

async function assertSessionNameParity(
  runtime: {
    requestJSON: <T>(pathname: string, init?: RequestInit) => Promise<T>;
    requestOperatorJSON?: <T>(pathname: string, init?: RequestInit) => Promise<T>;
    paths?: { cliShim: string; homeDir: string; operatorHomeDir: string };
  },
  workspaceID: string,
  sessionID: string,
  expectedName: string
): Promise<void> {
  const apiPath = sessionAPIPath(workspaceID, sessionID);
  expect((await runtime.requestJSON<SessionEnvelope>(apiPath)).session.name).toBe(expectedName);
  if (!runtime.requestOperatorJSON || !runtime.paths) {
    throw new Error("rename parity check requires UDS and CLI access");
  }
  expect((await runtime.requestOperatorJSON<SessionEnvelope>(apiPath)).session.name).toBe(
    expectedName
  );
  const { stdout } = await execFileAsync(
    runtime.paths.cliShim,
    ["session", "list", "--all", "-o", "json"],
    { env: cliEnv(runtime.paths) }
  );
  const renamed = (JSON.parse(stdout) as SessionListEnvelope).sessions.find(
    session => session.id === sessionID
  );
  expect(renamed?.name).toBe(expectedName);
}

function sessionAPIPath(workspaceID: string, sessionID: string, suffix = ""): string {
  return `/api/workspaces/${encodeURIComponent(workspaceID)}/sessions/${encodeURIComponent(
    sessionID
  )}${suffix}`;
}

function cliEnv(paths: {
  cliShim: string;
  homeDir: string;
  operatorHomeDir: string;
}): NodeJS.ProcessEnv {
  return {
    COMPOZY_HOME: paths.homeDir,
    HOME: paths.operatorHomeDir,
    PATH: `${path.dirname(paths.cliShim)}:${process.env.PATH ?? ""}`,
  };
}

async function readAgentCommand(homeDir: string, agentName: string): Promise<string> {
  const agentDefPath = path.join(homeDir, "agents", agentName, "AGENT.md");
  const agentDef = await readFile(agentDefPath, "utf8");
  const match = agentDef.match(/^command:\s+(.+)$/m);
  if (!match) {
    throw new Error(`agent definition ${agentDefPath} is missing a command line`);
  }
  return match[1].trim();
}

async function writeWorkspaceConfig(input: {
  rootDir: string;
  defaultProvider: string;
  overrideCommand: string;
  includeOverride: boolean;
}): Promise<void> {
  const configDir = path.join(input.rootDir, ".compozy");
  const configPath = path.join(configDir, "config.toml");

  await mkdir(configDir, { recursive: true });

  const lines = [
    "[defaults]",
    `agent = "${browserLifecycleAgent}"`,
    `provider = "${input.defaultProvider}"`,
    "",
  ];

  if (input.includeOverride) {
    lines.push(
      `[providers.${overrideProvider}]`,
      `command = "${escapeTomlString(input.overrideCommand)}"`,
      `display_name = "QA Browser Override"`,
      `harness = "acp"`,
      `auth_mode = "none"`,
      `none_security = "local_transport"`,
      `[providers.${overrideProvider}.models]`,
      `default = "qa-browser-model"`,
      `[providers.${overrideProvider}.models.reasoning]`,
      `apply = "acp_option"`,
      `[[providers.${overrideProvider}.models.curated]]`,
      `id = "qa-browser-model"`,
      `display_name = "QA Browser Model"`,
      `supports_reasoning = true`,
      `reasoning_efforts = ["low", "medium", "high"]`,
      `default_reasoning_effort = "medium"`,
      ""
    );
  }

  await writeFile(configPath, `${lines.join("\n")}\n`, "utf8");
}

function escapeTomlString(value: string): string {
  return value.replaceAll("\\", "\\\\").replaceAll('"', '\\"');
}
