import { mkdtemp } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

import { reloadDaemonServedPage } from "../fixtures/navigation";
import { appWindow, sessionWindow, switchWorkspace } from "../fixtures/os-navigation";
import {
  startProviderProxyServer,
  type ProviderProxyTestAccount,
} from "../fixtures/provider-proxy-server";
import {
  settingsOperatorSelectors,
  sessionLifecycleSelectors,
  sessionWindowSelectors,
} from "../fixtures/selectors";
import {
  browserSettingsOperatorFlowScenario,
  cleanupBrowserSettingsFixtures,
  seedBrowserSettingsFixtures,
} from "../fixtures/runtime";
import { expect, test } from "../fixtures/test";
import { ensureProjectWorkspace, completeOnboardingIfPrompted } from "../fixtures/workspace";
import {
  settingsUpdateApplyingFixture,
  settingsUpdateBothAvailableFixture,
  settingsUpdateRolledBackFixture,
} from "@/systems/settings/mocks/settings-update-fixture";

/** Host-install shapes the update projection can report, shared by the update journeys. */
const updateFixtures = {
  bothAvailable: settingsUpdateBothAvailableFixture,
  applying: settingsUpdateApplyingFixture,
  rolledBack: settingsUpdateRolledBackFixture,
} as const;

test.use({
  runtimeOptions: {
    env: {
      ...process.env,
      COMPOZY_TEST_TELEGRAM_TOKEN: "telegram-bot-token",
    },
    extensionsAllowUnverified: true,
  },
});

test("operator can navigate the settings shell and complete a restart-aware general save that survives refresh polling", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const sessionUI = sessionLifecycleSelectors(appPage);

  await ensureProjectWorkspace(appPage, runtime);
  await completeOnboardingIfPrompted(sessionUI);
  await appPage.goto(runtime.url("/settings/general"), { waitUntil: "domcontentloaded" });
  const settingsWin = appWindow(appPage, "settings");
  await expect(settingsWin).toBeVisible({ timeout: 20_000 });
  const settingsUI = settingsOperatorSelectors(settingsWin);
  await expect(settingsUI.shell.shell).toBeVisible({ timeout: 20_000 });
  await expect(settingsUI.shell.sectionNav).toBeVisible({ timeout: 20_000 });

  await expect
    .poll(async () => normalizeTexts(await settingsUI.shell.sectionItems.allTextContents()))
    .toEqual([
      "General",
      "Terminal",
      "Browser",
      "Appearance",
      "Layouts",
      "Profiles",
      "Labels",
      "Providers",
      "Provider usage",
      "Account",
      "Shortcuts",
      "Palette",
      "Notifications",
      "Diagnostics",
      "Roles",
      "Skills",
      "MCP servers",
      "Automation",
      "Computers",
      "Hooks",
      "Extensions",
      "Marketplace",
    ]);

  await expect.poll(() => new URL(appPage.url()).pathname).toBe("/settings/general");
  await expect(settingsUI.shell.sectionLink("general")).toHaveAttribute("aria-current", "page");
  await expect(settingsUI.general.page).toBeVisible();

  await settingsUI.shell.sectionLink("automation").click();
  await expect.poll(() => new URL(appPage.url()).pathname).toBe("/settings/automation");
  await expect(settingsUI.shell.sectionLink("automation")).toHaveAttribute("aria-current", "page");

  await settingsUI.shell.sectionLink("hooks").click();
  await expect.poll(() => new URL(appPage.url()).pathname).toBe("/settings/hooks");
  await expect(settingsUI.shell.sectionActive("hooks")).toBeVisible();

  await settingsUI.shell.sectionLink("extensions").click();
  await expect.poll(() => new URL(appPage.url()).pathname).toBe("/settings/extensions");
  await expect(settingsUI.shell.sectionActive("extensions")).toBeVisible();

  await appPage.goBack({ waitUntil: "domcontentloaded" });
  await expect.poll(() => new URL(appPage.url()).pathname).toBe("/settings/hooks");
  await appPage.goForward({ waitUntil: "domcontentloaded" });
  await expect.poll(() => new URL(appPage.url()).pathname).toBe("/settings/extensions");

  await settingsUI.shell.sectionLink("general").click();
  await expect.poll(() => new URL(appPage.url()).pathname).toBe("/settings/general");
  await expect(settingsUI.general.page).toBeVisible();

  const nextIdleRelease = await nextIdleReleaseValue(settingsUI.general.idleReleaseInput);
  await settingsUI.general.idleReleaseInput.selectOption(nextIdleRelease);
  await expect(settingsUI.general.saveButton).toBeEnabled();
  await settingsUI.general.saveButton.click();

  await expect(settingsUI.general.restartNotice).toBeVisible();
  await expect(settingsUI.general.restartNotice).toContainText("Restart needed");
  await expect(settingsUI.general.restartTrigger).toBeVisible();
  await browserArtifacts.captureScreenshot("tc-func-001-settings-shell-navigation", appPage);

  const restartResponse = appPage.waitForResponse(
    response =>
      new URL(response.url()).pathname === "/api/settings/actions/restart" &&
      response.request().method() === "POST"
  );
  await settingsUI.general.restartTrigger.click();
  await appPage.getByTestId("restart-dialog-now").click();
  const operationID = ((await (await restartResponse).json()) as { operation_id: string })
    .operation_id;
  expect(operationID).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i);

  await expect(settingsUI.general.restartNotice).toContainText("Restarting…");
  await browserArtifacts.captureScreenshot("tc-func-002-general-restart-polling", appPage);

  await reloadDaemonServedPage(appPage, runtime, "/settings/general", {
    readyTestId: "settings-page-general",
  });
  if (!(await settingsUI.general.restartNotice.isVisible().catch(() => false))) {
    const payload = await runtime.requestJSON<{ status: string }>(
      `/api/settings/actions/restart/${encodeURIComponent(operationID)}`
    );
    expect(payload.status).toBe("ready");
  }

  await expect
    .poll(
      async () => {
        try {
          const payload = await runtime.requestJSON<{ status: string }>(
            `/api/settings/actions/restart/${encodeURIComponent(operationID)}`
          );
          return payload.status;
        } catch {
          return "unavailable";
        }
      },
      {
        timeout: 45_000,
      }
    )
    .toBe("ready");

  if (await settingsUI.general.restartNotice.isVisible().catch(() => false)) {
    await expect(settingsUI.general.restartNotice).toContainText("Restarted");
  }
  await browserArtifacts.captureScreenshot("tc-int-016-general-restart-ready", appPage);
});

test("Herdr E2E-017: Shortcut alternates update the live cheatsheet", async ({
  appPage,
  runtime,
}) => {
  await test.step("Shortcut alternates persist and refresh the live cheatsheet", async () => {
    const sessionUI = sessionLifecycleSelectors(appPage);
    const workspaceRoot = await mkdtemp(path.join(os.tmpdir(), "compozy-shortcuts-settings-"));
    const workspace = await runtime.resolveWorkspace(workspaceRoot);

    await ensureProjectWorkspace(appPage, runtime);
    await completeOnboardingIfPrompted(sessionUI);
    await appPage.goto(runtime.url("/"), { waitUntil: "domcontentloaded" });
    await switchWorkspace(appPage, workspace.id, workspace.name);
    await appPage.goto(runtime.url("/settings/shortcuts"), { waitUntil: "domcontentloaded" });

    const settingsWin = appWindow(appPage, "settings");
    await expect(settingsWin.getByTestId("settings-page-shortcuts")).toBeVisible({
      timeout: 20_000,
    });

    const newTab = settingsWin.getByTestId("window-manager-shortcut-window.tab.new");
    await newTab.getByRole("button", { name: "Add an alternate shortcut for New tab" }).click();
    const saveResponse = appPage.waitForResponse(
      response =>
        new URL(response.url()).pathname === "/api/settings/window-manager" &&
        response.request().method() === "PATCH"
    );
    await appPage.keyboard.press("Alt+r");
    const saved = await saveResponse;
    expect(saved.ok()).toBe(true);
    const id = "window.tab.new";
    // The editor appends to the inherited keys. The command catalog sorts the active chords.
    const stored = ["layout:alt+KeyT", "layout:meta+KeyT", "alt+KeyR"];
    const legacy = ["alt+KeyT", "meta+KeyT", "alt+KeyR"];
    const effective = ["alt+KeyR", "alt+KeyT", "meta+KeyT"];
    expect(await saved.json()).toMatchObject({
      config: { shortcuts: { [id]: stored } },
      effective_shortcuts: { [id]: effective },
    });
    for (const [accept, expected] of [
      ["application/json; shortcuts=layout-v1", stored],
      ["application/json", legacy],
    ] as const) {
      const loaded = await appPage.request.get(saved.url(), { headers: { Accept: accept } });
      expect(loaded.ok()).toBe(true);
      expect(await loaded.json()).toMatchObject({
        config: { shortcuts: { [id]: expected } },
        effective_shortcuts: { [id]: effective },
      });
    }
    await expect(newTab).toContainText("⌥R");

    await appPage.keyboard.press("Shift+/");
    const cheatsheet = appPage.getByTestId("os-shortcuts-dialog");
    await expect(cheatsheet).toBeVisible();
    await expect(cheatsheet.getByTestId("os-shortcut-row-window.tab.new")).toContainText("⌥R");
    await appPage.keyboard.press("Escape");

    await newTab.getByRole("button", { name: "New tab shortcut" }).click();
    await appPage.keyboard.press("Control+Alt+ArrowLeft");
    const conflict = settingsWin.getByTestId("shortcut-conflict-window.tab.new");
    await expect(conflict).toContainText("⌃⌥← is already used by Move to tab's left edge");
    await expect(conflict).toContainText("Overwriting leaves Move to tab's left edge unbound.");
    await expect(conflict.getByRole("button", { name: "Overwrite" })).toBeVisible();
    await expect(conflict.getByRole("button", { name: "Cancel" })).toBeVisible();
    await expect(settingsWin.getByTestId("window-manager-shortcut-sidebar.toggle")).toContainText(
      "Shadowed"
    );
    const resetResponse = appPage.waitForResponse(
      response =>
        new URL(response.url()).pathname === "/api/settings/window-manager" &&
        response.request().method() === "PATCH"
    );
    await newTab.getByRole("button", { name: "Reset New tab to its default shortcut" }).click();
    const reset = await resetResponse;
    expect(reset.ok()).toBe(true);
    const resetSection = await reset.json();
    expect(resetSection.config.shortcuts[id]).toBeUndefined();
    expect(resetSection.effective_shortcuts[id]).toEqual(["alt+KeyT", "meta+KeyT"]);
    await expect(newTab).not.toContainText("⌥R");
  });
});

test("operator can distinguish skills actions that apply now from policy changes that require restart", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const sessionUI = sessionLifecycleSelectors(appPage);
  const seeded = await seedBrowserSettingsFixtures(runtime, {
    disabledSkills: [browserSettingsOperatorFlowScenario.skills.disabledSkill],
  });

  try {
    await ensureProjectWorkspace(appPage, runtime);
    await completeOnboardingIfPrompted(sessionUI);
    await appPage.goto(runtime.url("/settings/skills"), { waitUntil: "domcontentloaded" });
    const settingsWin = appWindow(appPage, "settings");
    await expect(settingsWin).toBeVisible({ timeout: 20_000 });
    const settingsUI = settingsOperatorSelectors(settingsWin);

    await expect(settingsUI.skills.page).toBeVisible();
    await expect(settingsUI.skills.disabledList).toBeVisible();
    await expect(
      settingsUI.skills.disabledToggle(browserSettingsOperatorFlowScenario.skills.disabledSkill)
    ).toBeVisible();

    await settingsUI.skills
      .disabledToggle(browserSettingsOperatorFlowScenario.skills.disabledSkill)
      .click();
    await expect(settingsUI.skills.disabledSave).toBeEnabled();
    await settingsUI.skills.disabledSave.click();

    await expect(settingsUI.skills.disabledMessage).toContainText("applied immediately");
    await expect(settingsUI.skills.restartNotice).not.toBeVisible();

    await settingsWin.getByTestId("settings-page-skills-enabled-switch").click();
    await expect(settingsUI.skills.save).toBeEnabled();
    await settingsUI.skills.save.click();

    await expect(settingsUI.skills.restartNotice).toBeVisible();
    await expect(settingsUI.skills.restartNotice).toContainText("Restart needed");
    await browserArtifacts.captureScreenshot("tc-func-005-skills-applied-now-vs-restart", appPage);
  } finally {
    await cleanupBrowserSettingsFixtures(runtime, seeded);
  }
});

test("operator can replace a builtin provider with a config overlay and delete it back to builtin fallback", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const sessionUI = sessionLifecycleSelectors(appPage);
  const builtinProviderName = await pickBuiltinProviderName(runtime);

  await ensureProjectWorkspace(appPage, runtime);
  await completeOnboardingIfPrompted(sessionUI);
  await appPage.goto(runtime.url("/settings/providers"), { waitUntil: "domcontentloaded" });
  const settingsWin = appWindow(appPage, "settings");
  await expect(settingsWin).toBeVisible({ timeout: 20_000 });
  const settingsUI = settingsOperatorSelectors(settingsWin);

  await expect(settingsUI.providers.page).toBeVisible();
  await expect(settingsUI.providers.list).toBeVisible();
  await expect(settingsUI.providers.card(builtinProviderName)).toBeVisible();

  await settingsUI.providers.card(builtinProviderName).click();
  await settingsUI.providers.editorEdit.click();
  await expect(settingsUI.providers.editor).toBeVisible();
  await settingsUI.providers.editorCommandInput.fill(
    browserSettingsOperatorFlowScenario.providers.overlayCommand
  );
  // Runtime and model overrides live in the Advanced tier of the provider editor.
  await settingsUI.providers.editorModeAdvanced.click();
  await settingsUI.providers.editorModelInput.fill(
    browserSettingsOperatorFlowScenario.providers.overlayModel
  );
  await settingsUI.providers.editorSave.click();

  await expect(settingsUI.providers.editor).toBeHidden();
  await expect(settingsUI.providers.actionResult).toContainText(
    `Saved provider "${builtinProviderName}"`
  );
  await expect(settingsUI.providers.actionResult).toContainText("restart required");
  await settingsUI.providers.card(builtinProviderName).click();
  await settingsUI.providers.inspectorTechnical.getByTestId("settings-advanced-toggle").click();
  await expect(settingsUI.providers.inspectorCommand).toContainText(
    browserSettingsOperatorFlowScenario.providers.overlayCommand
  );
  // The overlay's effective source is the global config, replacing the builtin.
  await expect(
    settingsUI.providers.inspectorSource.getByTestId("inspect-source-effective")
  ).toHaveText("From settings");
  await expect(
    settingsUI.providers.inspectorSource.getByTestId("inspect-source-shadowed")
  ).toContainText("Built in");
  await settingsUI.providers.editorDelete.click();
  await expect(settingsUI.providers.deleteDialog).toBeVisible();
  await settingsUI.providers.deleteConfirm.click();

  await expect(settingsUI.providers.actionResult).toContainText(
    `Reset "${builtinProviderName}" to its default setup`
  );
  await expect(settingsUI.providers.card(builtinProviderName)).toBeVisible();
  await settingsUI.providers.card(builtinProviderName).click();
  await expect(
    settingsUI.providers.inspectorSource.getByTestId("inspect-source-effective")
  ).toHaveText("Built in");
  await browserArtifacts.captureScreenshot(
    "tc-func-008-providers-crud-and-builtin-fallback",
    appPage
  );
});

test("operator can manage MCP servers across global and workspace scopes with visible target semantics", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const sessionUI = sessionLifecycleSelectors(appPage);
  const settingsUI = settingsOperatorSelectors(appPage);
  const workspaceRoot = await mkdtemp(path.join(os.tmpdir(), "compozy-settings-mcp-workspace-"));
  const workspace = await runtime.resolveWorkspace(workspaceRoot);

  await ensureProjectWorkspace(appPage, runtime);
  await completeOnboardingIfPrompted(sessionUI);
  await appPage.goto(runtime.url("/settings/mcp"), {
    waitUntil: "domcontentloaded",
  });

  await expect(settingsUI.mcpServers.page).toBeVisible();

  await appPage.getByTestId("settings-page-mcp-scope-workspace").click();
  await appPage.getByTestId("settings-page-mcp-workspace").selectOption(workspace.id);

  await createMCPServerViaUI(settingsUI, {
    name: browserSettingsOperatorFlowScenario.mcpServers.workspace.name,
    command: browserSettingsOperatorFlowScenario.mcpServers.workspace.command,
    target: browserSettingsOperatorFlowScenario.mcpServers.workspace.target,
  });

  await expect(
    settingsUI.mcpServers.rowSource(browserSettingsOperatorFlowScenario.mcpServers.workspace.name)
  ).toHaveText(`project settings · project · ${workspace.id}`);
  await expect(
    settingsUI.mcpServers.row(browserSettingsOperatorFlowScenario.mcpServers.workspace.name)
  ).toBeVisible();

  await appPage.getByTestId("settings-page-mcp-scope-user").click();

  await createMCPServerViaUI(settingsUI, {
    name: browserSettingsOperatorFlowScenario.mcpServers.global.name,
    command: browserSettingsOperatorFlowScenario.mcpServers.global.command,
    target: browserSettingsOperatorFlowScenario.mcpServers.global.target,
  });

  await expect(
    settingsUI.mcpServers.rowSource(browserSettingsOperatorFlowScenario.mcpServers.global.name)
  ).toHaveText("mcp.json · personal");
  await expect(
    settingsUI.mcpServers.row(browserSettingsOperatorFlowScenario.mcpServers.global.name)
  ).toBeVisible();

  await appPage.reload({ waitUntil: "domcontentloaded" });
  await appPage.getByTestId("settings-page-mcp-scope-workspace").click();
  await appPage.getByTestId("settings-page-mcp-workspace").selectOption(workspace.id);
  await expect(
    settingsUI.mcpServers.row(browserSettingsOperatorFlowScenario.mcpServers.workspace.name)
  ).toBeVisible();

  await settingsUI.mcpServers
    .editRow(browserSettingsOperatorFlowScenario.mcpServers.workspace.name)
    .click();
  await expect(settingsUI.mcpServers.editor).toBeVisible();
  await settingsUI.mcpServers.editorRemove.click();
  await expect(settingsUI.mcpServers.deleteDialog).toContainText(
    `Remove ${browserSettingsOperatorFlowScenario.mcpServers.workspace.name}?`
  );
  const removedResponse = appPage.waitForResponse(
    response =>
      response.request().method() === "DELETE" &&
      new URL(response.url()).pathname ===
        `/api/settings/mcp-servers/${browserSettingsOperatorFlowScenario.mcpServers.workspace.name}`
  );
  await settingsUI.mcpServers.deleteConfirm.click();
  const removed = await removedResponse;
  expect(removed.ok()).toBe(true);
  // The delete names the scope it removes from, never the page's default.
  const removedURL = new URL(removed.url());
  expect(removedURL.searchParams.get("scope")).toBe("workspace");
  expect(removedURL.searchParams.get("workspace_id")).toBe(workspace.id);
  const removal = await removed.json();
  expect(removal).toMatchObject({ applied: true, next_action: "none" });
  expect(removal.restart_required ?? false).toBe(false);
  await expect(
    settingsUI.mcpServers.row(browserSettingsOperatorFlowScenario.mcpServers.workspace.name)
  ).not.toBeVisible();
  await appPage.getByTestId("settings-page-mcp-scope-user").click();
  await expect(
    settingsUI.mcpServers.row(browserSettingsOperatorFlowScenario.mcpServers.global.name)
  ).toBeVisible();
  await browserArtifacts.captureScreenshot("tc-int-011-mcp-workspace-scope", appPage);
});

test("operator can manage restart-aware hooks and extension policy on split settings routes", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const sessionUI = sessionLifecycleSelectors(appPage);
  const seeded = await seedBrowserSettingsFixtures(runtime, {
    hooks: [
      {
        name: browserSettingsOperatorFlowScenario.hooks.hookName,
        declaration: {
          name: browserSettingsOperatorFlowScenario.hooks.hookName,
          event: "turn.end",
          mode: "sync",
          command: "/bin/echo",
          args: ["settings-hook"],
          matcher: {},
          required: true,
          enabled: true,
        },
      },
    ],
  });

  try {
    await ensureProjectWorkspace(appPage, runtime);
    await completeOnboardingIfPrompted(sessionUI);
    await appPage.goto(runtime.url("/settings/hooks"), {
      waitUntil: "domcontentloaded",
    });
    const settingsWin = appWindow(appPage, "settings");
    await expect(settingsWin).toBeVisible({ timeout: 20_000 });
    const settingsUI = settingsOperatorSelectors(settingsWin);

    await expect(settingsUI.hooks.page).toBeVisible();
    await expect(
      settingsUI.hooks.hookToggle(browserSettingsOperatorFlowScenario.hooks.hookName)
    ).toBeVisible();

    await settingsUI.hooks.hookToggle(browserSettingsOperatorFlowScenario.hooks.hookName).click();
    await expect(
      settingsUI.hooks.hookToggle(browserSettingsOperatorFlowScenario.hooks.hookName)
    ).not.toBeChecked();
    await expect(settingsUI.hooks.restartNotice).toBeVisible();

    // Prove failure-fatality (`required`) and dispatch enablement (`enabled`) are
    // independent fields: disabling the hook flips `enabled` to false while
    // `required` stays true in the real daemon response.
    const hooksResponse = await runtime.requestJSON<{
      hooks: Array<{ name: string; declaration: { enabled?: boolean; required?: boolean } }>;
    }>("/api/settings/hooks");
    const toggledHook = hooksResponse.hooks.find(
      hook => hook.name === browserSettingsOperatorFlowScenario.hooks.hookName
    );
    expect(toggledHook?.declaration.enabled).toBe(false);
    expect(toggledHook?.declaration.required).toBe(true);

    await appPage.goto(runtime.url("/settings/extensions"), {
      waitUntil: "domcontentloaded",
    });
    await expect(settingsUI.extensions.page).toBeVisible();
    await expect(settingsUI.hooks.hooksList).toHaveCount(0);

    await expect(settingsUI.extensions.githubEnabled).toBeChecked();
    // The GitHub API URL lives in the page's Advanced fold.
    await settingsWin
      .getByTestId("settings-page-extensions-advanced")
      .getByTestId("settings-advanced-toggle")
      .click();
    await settingsUI.extensions.githubBaseURLInput.fill("https://github.example/api/v3");
    await expect(settingsUI.extensions.save).toBeEnabled();
    await settingsUI.extensions.save.click();

    await expect(settingsUI.extensions.restartNotice).toBeVisible();
    await browserArtifacts.captureScreenshot("tc-func-012-extensions-policy", appPage);
  } finally {
    await cleanupBrowserSettingsFixtures(runtime, seeded);
  }
});

test.describe(() => {
  // Role routing must not depend on an operator's local provider sign-in.
  const fixturePath = path.resolve(
    path.dirname(fileURLToPath(import.meta.url)),
    "../../../internal/testutil/acpmock/testdata/browser_session_lifecycle_fixture.json"
  );
  test.use({
    runtimeOptions: {
      modelsDevEnabled: false,
      seed: { mockAgents: [{ fixturePath, fixtureAgent: "browser-lifecycle-agent" }] },
    },
  });

  test("operator routes a background role, persists it across reload, and keeps builtins out of the Agents fleet", async ({
    appPage,
    browserArtifacts,
    runtime,
  }) => {
    const sessionUI = sessionLifecycleSelectors(appPage);
    const settingsUI = settingsOperatorSelectors(appPage);

    await ensureProjectWorkspace(appPage, runtime);
    await completeOnboardingIfPrompted(sessionUI);
    const catalog = await runtime.requestJSON<{
      models: Array<{ display_name?: string; model_id: string; provider_id: string }>;
    }>("/api/model-catalog/models?include_stale=true&view=all");
    const next = catalog.models.find(
      model => model.provider_id === "acpmock" && model.model_id === "qa-browser-model-alt"
    );
    if (!next) throw new Error("The model catalog does not include the test provider.");
    const nextModel = next.model_id;
    const nextModelLabel = next.display_name?.trim() || nextModel;
    const nextProvider = next.provider_id;
    await appPage.goto(runtime.url("/settings/roles"), { waitUntil: "domcontentloaded" });

    await expect(settingsUI.roles.page).toBeVisible({ timeout: 20_000 });
    // Coordinator role was retired in v0.9.0; surviving roles (auto_title) remain configurable.
    await expect(settingsUI.roles.group("coordinator")).toHaveCount(0);
    // Nothing is pinned yet, so no route chip is invented for auto_title.
    await expect(settingsUI.roles.routeSummary("auto_title")).toHaveCount(0);

    await settingsUI.roles.toggle("auto_title").click();
    await settingsUI.roles.runtimeSelect("auto_title").click();
    await expect(appPage.getByTestId("runtime-selector-popup")).toBeVisible();
    // Pick the provider-backed catalog row so the selector owns the complete
    // provider/model decision instead of treating a known model as a custom ID.
    await appPage.getByTestId("runtime-selector-search").fill(nextModel);
    await appPage
      .locator(`[role="option"][data-provider="${nextProvider}"][data-model="${nextModel}"]`)
      .click();
    await appPage.keyboard.press("Escape");
    await expect(appPage.getByTestId("runtime-selector-popup")).toHaveCount(0);
    await expect(settingsUI.roles.runtimeSelect("auto_title")).toContainText(nextModelLabel);
    await expect(settingsUI.roles.saveButton).toBeEnabled();

    const applyResponse = appPage.waitForResponse(
      response =>
        new URL(response.url()).pathname === "/api/settings/roles" &&
        response.request().method() === "PATCH"
    );
    await settingsUI.roles.saveButton.click();
    await applyResponse;
    await expect(settingsUI.roles.saveMessage).toContainText("applied immediately");
    await browserArtifacts.captureScreenshot("e2e-006-roles-auto-title-saved", appPage);

    // The routed model survives a reload — panel and daemon config agree.
    await reloadDaemonServedPage(appPage, runtime, "/settings/roles", {
      readyTestId: "settings-page-roles",
    });
    await expect(settingsUI.roles.routeSummary("auto_title")).toContainText(
      `${nextProvider} · ${nextModel}`
    );

    const section = await runtime.requestJSON<{ config: { auto_title: { model: string } } }>(
      "/api/settings/roles"
    );
    expect(section.config.auto_title.model).toBe(nextModel);

    // Virtual builtins never enter the Agents fleet.
    await appPage.goto(runtime.url("/agents"), { waitUntil: "domcontentloaded" });
    await expect(appPage.getByTestId("agent-fleet-empty")).toHaveCount(0);
    await expect(sessionUI.agentRow("general")).toBeVisible();
    await expect(sessionUI.agentRow("coordinator")).toHaveCount(0);
    await browserArtifacts.captureScreenshot("e2e-006-agents-fleet-no-builtins", appPage);
  });
});

/**
 * E2E-020 — one-click update from a plain browser: the single Update action issues
 * every eligible target in one ordered request, progress renders from the polled projection, and the terminal
 * outcome is read back rather than assumed (US-029 EC-2/EC-5).
 */
test("browser operator updates CompozyOS in one click and reads progress and terminal truth from the daemon", async ({
  appPage,
  runtime,
}) => {
  const sessionUI = sessionLifecycleSelectors(appPage);
  await ensureProjectWorkspace(appPage, runtime);
  await completeOnboardingIfPrompted(sessionUI);

  let updatePayload: unknown = updateFixtures.bothAvailable;
  const applyTargets: string[] = [];
  await appPage.route("**/api/settings/update", async route => {
    await route.fulfill({ json: updatePayload });
  });
  await appPage.route("**/api/settings/update/apply", async route => {
    const body = route.request().postDataJSON() as { targets: string[] };
    applyTargets.push(...body.targets);
    // Apply only acknowledges acquisition; the GET above becomes the progress feed.
    updatePayload = updateFixtures.applying;
    await route.fulfill({
      json: {
        targets: body.targets,
        status: "accepted",
        operation_id: "op-e2e",
        message: "Started the requested updates.",
        holder: null,
      },
    });
  });

  await appPage.goto(runtime.url("/settings/general"), { waitUntil: "domcontentloaded" });
  const settingsWin = appWindow(appPage, "settings");
  await expect(settingsWin).toBeVisible({ timeout: 20_000 });
  const settingsUI = settingsOperatorSelectors(settingsWin);
  await expect(settingsUI.general.updateApply()).toBeVisible({ timeout: 20_000 });

  await settingsUI.general.updateApply().click();
  await appPage.getByTestId("restart-dialog-now").click();
  await expect.poll(() => applyTargets).toEqual(["runtime", "app"]);

  // The visible label is one plain "Updating"; the daemon's phase rides on data-phase.
  await expect(settingsUI.general.updateProgress()).toHaveAttribute("data-phase", "install", {
    timeout: 20_000,
  });
  await expect(settingsUI.general.updateApply()).toHaveCount(0);

  // Terminal truth arrives through the polled read, including rollback.
  updatePayload = updateFixtures.rolledBack;
  await expect(settingsUI.general.updateStatus).toContainText("went back to 0.5.0", {
    timeout: 20_000,
  });
  await expect(settingsUI.general.updateLastError).toContainText("health check failed after swap");
});

test("operator can inspect and edit the Antigravity sign-in method without credential controls", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const sessionUI = sessionLifecycleSelectors(appPage);
  await ensureProjectWorkspace(appPage, runtime);
  await completeOnboardingIfPrompted(sessionUI);

  const seeded = await seedBrowserSettingsFixtures(runtime, {
    providers: [
      {
        name: "agy",
        settings: { command: "/bin/true", auth_acp_method: "oauth-personal" },
      },
    ],
  });

  try {
    await appPage.goto(runtime.url("/settings/providers"), { waitUntil: "domcontentloaded" });
    const settingsWin = appWindow(appPage, "settings");
    await expect(settingsWin).toBeVisible({ timeout: 20_000 });
    const settingsUI = settingsOperatorSelectors(settingsWin);
    await expect(settingsUI.providers.page).toBeVisible();

    const agyCard = settingsWin.getByTestId("settings-page-providers-card-agy");
    await expect(agyCard).toBeVisible();
    await expect(agyCard.getByTestId("settings-page-providers-card-agy-name")).toContainText(
      "Google Antigravity"
    );
    // Presence is not readiness: the cheap declared read stays unverified, never Ready.
    await expect(agyCard.getByTestId("settings-page-providers-card-agy-status")).toContainText(
      "Sign-in unverified"
    );
    await browserArtifacts.captureScreenshot("agy-settings-card-unverified", appPage);

    // Keyboard path: the card is a native button, so Enter opens the inspector.
    await agyCard.focus();
    await appPage.keyboard.press("Enter");
    const detail = settingsWin.getByTestId("provider-detail-dialog");
    await expect(detail).toBeVisible();
    await detail.getByTestId("provider-detail-edit").click();
    await expect(
      detail.getByTestId("settings-providers-editor-auth-acp-method-input")
    ).toBeVisible();

    const methodInput = detail.getByTestId("settings-providers-editor-auth-acp-method-input");
    await expect(methodInput).toHaveValue("oauth-personal");
    await expect(detail.getByLabel(/Sign-in method/)).toBeVisible();
    // Native auth mounts no secret, key, ref, or rotation controls.
    await expect(
      detail.getByTestId("settings-providers-editor-auth-login-descriptor")
    ).toContainText("true");
    await expect(
      detail.getByTestId("settings-providers-editor-auth-login-descriptor")
    ).not.toContainText("write-only config");
    await expect(
      detail.locator('[data-testid^="settings-providers-editor-credential-slot"]')
    ).toHaveCount(0);
    await expect(detail.getByLabel("Credential value")).toHaveCount(0);

    // An unrelated edit preserves the stored method across save and reopen.
    await detail.getByTestId("settings-providers-editor-display-name-input").fill("AGY Renamed");
    await detail.getByTestId("provider-detail-save").click();
    await expect(detail).toBeHidden();
    await expect(settingsUI.providers.actionResult).toContainText('Saved provider "agy"');
    // Focus returns to the card that opened the dialog.
    await expect(agyCard).toBeFocused();

    await agyCard.click();
    await expect(detail).toBeVisible();
    await detail.getByTestId("provider-detail-edit").click();
    await expect(detail.getByTestId("settings-providers-editor-auth-acp-method-input")).toHaveValue(
      "oauth-personal"
    );
    await browserArtifacts.captureScreenshot("agy-settings-method-preserved", appPage);

    // Narrow viewport: the editor keeps every control reachable without clipping.
    await appPage.setViewportSize({ width: 375, height: 820 });
    const narrowMethodInput = detail.getByTestId("settings-providers-editor-auth-acp-method-input");
    await narrowMethodInput.scrollIntoViewIfNeeded();
    await expect(narrowMethodInput).toBeVisible();
    const overflow = await detail
      .getByTestId("provider-detail-body")
      .evaluate(element => element.scrollWidth - element.clientWidth <= 1);
    expect(overflow).toBe(true);
    await browserArtifacts.captureScreenshot("agy-settings-method-narrow", appPage);
  } finally {
    await cleanupBrowserSettingsFixtures(runtime, seeded);
  }
});

function normalizeTexts(values: string[]): string[] {
  return values.map(value => value.trim()).filter(value => value !== "");
}

async function nextIdleReleaseValue(
  input: ReturnType<typeof settingsOperatorSelectors>["general"]["idleReleaseInput"]
): Promise<string> {
  const currentValue = Number.parseInt((await input.inputValue()) || "0", 10);
  const primary = browserSettingsOperatorFlowScenario.general.primaryIdleReleaseSeconds;
  const fallback = browserSettingsOperatorFlowScenario.general.fallbackIdleReleaseSeconds;
  return String(currentValue === primary ? fallback : primary);
}

async function pickBuiltinProviderName(runtime: {
  requestJSON<T>(pathname: string, init?: RequestInit): Promise<T>;
}) {
  const payload = await runtime.requestJSON<{
    providers: Array<{
      name: string;
      source_metadata: { effective_source: { kind: string } };
    }>;
  }>("/api/settings/providers");
  const builtinProvider =
    payload.providers.find(
      provider =>
        provider.name === "codex" &&
        provider.source_metadata.effective_source.kind === "builtin-provider"
    ) ??
    payload.providers.find(
      provider => provider.source_metadata.effective_source.kind === "builtin-provider"
    );

  if (!builtinProvider) {
    throw new Error("Expected at least one builtin provider in the settings providers list.");
  }

  return builtinProvider.name;
}

async function createMCPServerViaUI(
  settingsUI: ReturnType<typeof settingsOperatorSelectors>,
  input: {
    command: string;
    name: string;
    target: "auto" | "config" | "sidecar";
  }
) {
  await settingsUI.mcpServers.create.click();
  await expect(settingsUI.mcpServers.editor).toBeVisible();
  await settingsUI.mcpServers.editorNameInput.fill(input.name);
  await settingsUI.mcpServers.editorCommandInput.fill(input.command);
  // Where it's saved lives under the editor's More options fold.
  await settingsUI.mcpServers.editorMoreOptions.click();
  await settingsUI.mcpServers.editorTargetInput.selectOption(input.target);
  const savedResponse = settingsUI.mcpServers.editorSave
    .page()
    .waitForResponse(
      response =>
        response.request().method() === "PUT" &&
        new URL(response.url()).pathname === `/api/settings/mcp-servers/${input.name}`
    );
  await settingsUI.mcpServers.editorSave.click();
  const saved = await savedResponse;
  expect(saved.ok()).toBe(true);
  const mutation = await saved.json();
  expect(mutation).toMatchObject({ applied: true, next_action: "none" });
  expect(mutation.restart_required ?? false).toBe(false);
  await expect(settingsUI.mcpServers.editor).toBeHidden();
}

test("S10: Settings Hooks displays retired task and safety veto hooks disabled and preserved with replacement guidance", async ({
  appPage,
  runtime,
}) => {
  const sessionUI = sessionLifecycleSelectors(appPage);
  await ensureProjectWorkspace(appPage, runtime);
  await completeOnboardingIfPrompted(sessionUI);

  await appPage.route("**/api/hooks/catalog**", async route => {
    await route.fulfill({
      json: {
        hooks: [
          {
            name: "notify-on-finish",
            event: "task.run.completed",
            mode: "async",
            source: "config",
            order: 0,
            priority: 100,
            required: false,
            matcher: {},
            retired: true,
            retirement_replacement: "loop.execution.completed",
          },
          {
            name: "block-weekend-deploys",
            event: "task.run.pre_claim",
            mode: "sync",
            source: "config",
            order: 0,
            priority: 100,
            required: true,
            matcher: {},
            retired: true,
            retirement_replacement: "loop.execution.pre_claim",
          },
        ],
      },
    });
  });

  await appPage.goto(runtime.url("/settings/hooks"), { waitUntil: "domcontentloaded" });
  const settingsUI = settingsOperatorSelectors(appPage);
  await expect(settingsUI.hooks.page).toBeVisible({ timeout: 20_000 });

  await expect(appPage.getByTestId("settings-page-hooks-row-notify-on-finish")).toBeVisible();
  await expect(appPage.getByTestId("settings-page-hooks-row-notify-on-finish-toggle")).toHaveCount(
    0
  );
  await expect(
    appPage.getByTestId("settings-page-hooks-row-notify-on-finish-retired-badge")
  ).toHaveText("Retired");
  await expect(
    appPage.getByTestId("settings-page-hooks-row-notify-on-finish-retired")
  ).toContainText("Use loop.execution.completed.");

  await expect(appPage.getByTestId("settings-page-hooks-row-block-weekend-deploys")).toBeVisible();
  await expect(
    appPage.getByTestId("settings-page-hooks-row-block-weekend-deploys-toggle")
  ).toHaveCount(0);
  await expect(
    appPage.getByTestId("settings-page-hooks-row-block-weekend-deploys-retired-badge")
  ).toHaveText("Safety hook retired");
  await expect(
    appPage.getByTestId("settings-page-hooks-row-block-weekend-deploys-retired")
  ).toContainText("Safety hook no longer vetoes claims. Use loop.execution.pre_claim.");

  await expect(appPage.getByTestId("settings-page-hooks-error-message")).toHaveCount(0);
});

test("E2E-002: Settings → Labels opens from navigation, creates groups, reorders via keyboard, resolves Single conflict via affected root + Manage labels, archives/restores, and deletes group keeping labels", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const sessionUI = sessionLifecycleSelectors(appPage);
  await ensureProjectWorkspace(appPage, runtime);
  await completeOnboardingIfPrompted(sessionUI);
  const workspace =
    runtime.seeded.workspace ??
    (runtime.paths?.workspaceDir
      ? await runtime.resolveWorkspace(runtime.paths.workspaceDir)
      : null);
  if (!workspace) throw new Error("Settings labels E2E requires a seeded workspace");

  await appPage.setViewportSize({ width: 1440, height: 900 });
  // Open Settings → Labels from Settings navigation (beside Profiles).
  await appPage.goto(runtime.url("/settings/general"), { waitUntil: "domcontentloaded" });
  const settingsWin = appWindow(appPage, "settings");
  await expect(settingsWin).toBeVisible({ timeout: 20_000 });
  const settingsUI = settingsOperatorSelectors(settingsWin);
  await expect(settingsUI.shell.sectionNav).toBeVisible({ timeout: 20_000 });
  await settingsUI.shell.sectionLink("labels").click();
  await expect.poll(() => new URL(appPage.url()).pathname).toBe("/settings/labels");
  await expect(settingsUI.shell.sectionLink("labels")).toHaveAttribute("aria-current", "page");
  await expect(settingsWin.getByTestId("session-label-settings-owner")).toBeVisible({
    timeout: 20_000,
  });
  await expect(settingsWin.getByText("No labels yet")).toBeVisible();

  // Create Priority (Single) group.
  await settingsWin.getByRole("button", { name: "New group" }).click();
  await appPage.getByPlaceholder("Group name").fill("Priority");
  await appPage.getByRole("button", { name: "Create group" }).click();
  await expect(settingsWin.getByText("Priority")).toBeVisible();

  // Create Area (Multiple) group.
  await settingsWin.getByRole("button", { name: "New group" }).click();
  await appPage.getByPlaceholder("Group name").fill("Area");
  await appPage.getByRole("radio", { name: /Multiple/i }).click();
  await appPage.getByRole("button", { name: "Create group" }).click();
  await expect(settingsWin.getByText("Area")).toBeVisible();

  // Seed Urgent, High, Normal in Priority and Web, API in Area + standalone Release via live API.
  const cat0 = await runtime.requestJSON<{
    revision: string;
    groups: Array<{ id: string; name: string }>;
  }>("/api/session-labels?profile=default");
  const prioId = cat0.groups.find(g => g.name === "Priority")!.id;
  const areaId = cat0.groups.find(g => g.name === "Area")!.id;
  let rev = cat0.revision;
  const createdIds: Record<string, string> = {};
  for (const [name, color, group_id] of [
    ["Urgent", "#EF4444", prioId],
    ["High", "#F97316", prioId],
    ["Normal", "#3B82F6", prioId],
    ["Web", "#10B981", areaId],
    ["API", "#8B5CF6", areaId],
    ["Release", "#EC4899", null],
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
    createdIds[name] = res.label.id;
  }

  await appPage.reload({ waitUntil: "domcontentloaded" });
  await expect(settingsWin.getByText("Urgent")).toBeVisible();
  await expect(settingsWin.getByText("Release")).toBeVisible();

  // Capture desktop dark + light + mobile Settings → Labels for visual parity.
  await browserArtifacts.captureScreenshot("session-labels-settings-desktop-dark", appPage);
  await appPage.evaluate(() => {
    document.documentElement.classList.remove("dark");
    document.documentElement.dataset.theme = "light";
  });
  await browserArtifacts.captureScreenshot("session-labels-settings-desktop-light", appPage);
  await appPage.evaluate(() => {
    document.documentElement.classList.add("dark");
    document.documentElement.dataset.theme = "dark";
  });
  await appPage.setViewportSize({ width: 390, height: 844 });
  await browserArtifacts.captureScreenshot("session-labels-settings-mobile-dark", appPage);
  await appPage.setViewportSize({ width: 1440, height: 900 });

  // REAL keyboard reorder: focus Actions for Urgent -> Enter -> ArrowDown to Move down -> Enter.
  const urgentActions = settingsWin.getByRole("button", { name: "Actions for Urgent" });
  await urgentActions.focus();
  await expect(urgentActions).toBeFocused();
  await appPage.keyboard.press("Enter");
  const moveDownItem = appPage.getByRole("menuitem", { name: "Move down" });
  await expect(moveDownItem).toBeVisible();
  for (let step = 0; step < 6; step += 1) {
    const active = await moveDownItem.evaluate(
      el => el === document.activeElement || el.getAttribute("data-highlighted") !== null
    );
    if (active) break;
    await appPage.keyboard.press("ArrowDown");
  }
  await appPage.keyboard.press("Enter");
  await expect
    .poll(async () => {
      const cat = await runtime.requestJSON<{
        labels: Array<{ name: string; group_id: string | null; position: number }>;
      }>("/api/session-labels?profile=default");
      return cat.labels
        .filter(l => l.group_id === prioId)
        .sort((a, b) => a.position - b.position)
        .map(l => l.name);
    })
    .toEqual(["High", "Urgent", "Normal"]);
  // Verify DOM order inside Priority matches [High, Urgent, Normal].
  const prioSection = settingsWin.getByTestId(`session-label-settings-section-${prioId}`);
  await expect
    .poll(async () =>
      prioSection
        .locator('[data-testid^="session-label-settings-row-"]')
        .evaluateAll(rows =>
          rows.map(row =>
            row.getAttribute("data-testid")?.replace("session-label-settings-row-", "")
          )
        )
    )
    .toEqual([createdIds.High, createdIds.Urgent, createdIds.Normal]);

  // Archive Normal, switch to Archived tab, Restore it.
  await settingsWin.getByRole("button", { name: "Actions for Normal" }).click();
  await appPage.getByRole("menuitem", { name: "Archive label" }).click();
  await expect(settingsWin.getByRole("button", { name: "Actions for Normal" })).toHaveCount(0);
  await settingsWin.getByRole("button", { name: "Archived", exact: true }).click();
  await expect(settingsWin.getByText("Normal")).toBeVisible();
  await settingsWin.getByRole("button", { name: "Restore", exact: true }).click();
  await settingsWin.getByRole("button", { name: "Active", exact: true }).click();
  await expect(settingsWin.getByText("Normal")).toBeVisible();

  // Convert Area from Multiple -> Single while a root holds both Web and API -> expect conflict.
  const agentsRes = await runtime.requestJSON<{ agents: Array<{ name: string }> }>(
    `/api/agents?workspace=${encodeURIComponent(workspace.id)}&profile=default`
  );
  const conflictAgent = agentsRes.agents[0]?.name ?? "general";
  const conflictSession = await runtime.requestJSON<{ session: { id: string } }>(
    "/api/sessions?profile=default",
    {
      method: "POST",
      body: JSON.stringify({
        agent_name: conflictAgent,
        workspace: workspace.id,
        name: "Area conflict session",
      }),
    }
  );
  const conflictId = conflictSession.session.id;
  const conflictBefore = await runtime.requestJSON<{ revision: string; catalog_revision: string }>(
    `/api/workspaces/${workspace.id}/sessions/${conflictId}/labels?profile=default`
  );
  await runtime.requestJSON(
    `/api/workspaces/${workspace.id}/sessions/${conflictId}/labels?profile=default`,
    {
      method: "PATCH",
      body: JSON.stringify({
        expected_revision: conflictBefore.revision,
        catalog_revision: conflictBefore.catalog_revision,
        add: [createdIds.Web, createdIds.API],
      }),
    }
  );
  await settingsWin.getByRole("button", { name: "Actions for Area" }).click();
  await appPage.getByRole("menuitem", { name: "Edit group" }).click();
  await appPage.getByRole("radio", { name: /Single/i }).click();
  await appPage.getByRole("button", { name: "Save changes" }).click();
  const conflictBanner = appPage.getByTestId("session-label-settings-conflict");
  await expect(conflictBanner).toContainText(/1 session has more than/i);

  // Follow the affected root link from the conflict alert into the real session window.
  const affectedRootLink = conflictBanner.getByRole("button", { name: conflictId });
  await expect(affectedRootLink).toBeVisible();
  await affectedRootLink.click();

  const conflictWin = appPage.locator(
    `[data-slot="os-window-surface"][data-app="session"][data-instance-key="${conflictId}"]`
  );
  await expect(conflictWin).toBeVisible({ timeout: 20_000 });
  const conflictSidebar = conflictWin.getByTestId("session-sidebar");
  const conflictMarks = conflictSidebar.locator(`#session-label-marks-${conflictId}`);
  await expect(conflictMarks).toBeVisible({ timeout: 20_000 });

  // Resolve the conflict through the real root label picker by unchecking API.
  await conflictMarks.click();
  const picker = appPage.getByTestId("session-label-picker");
  await expect(picker).toBeVisible();
  const apiRow = picker.locator("label").filter({ hasText: /^API$/ });
  await apiRow.click();
  await expect
    .poll(async () => {
      const updated = await runtime.requestJSON<{ label_ids: string[] }>(
        `/api/workspaces/${workspace.id}/sessions/${conflictId}/labels?profile=default`
      );
      return updated.label_ids;
    })
    .toEqual([createdIds.Web]);

  // Follow Manage labels from the picker back to Settings → Labels on the same owner.
  await picker.getByRole("button", { name: "Manage labels" }).click();
  await expect(settingsWin).toBeVisible({ timeout: 20_000 });
  await expect.poll(() => new URL(appPage.url()).pathname).toBe("/settings/labels");
  await expect(settingsWin.getByLabel("Computer")).toHaveValue("local");
  await expect(settingsWin.getByLabel("Profile")).toHaveValue("default");

  // Retry converting Area from Multiple -> Single now that conflict is resolved.
  await settingsWin.getByRole("button", { name: "Actions for Area" }).click();
  await appPage.getByRole("menuitem", { name: "Edit group" }).click();
  await appPage.getByRole("radio", { name: /Single/i }).click();
  await appPage.getByRole("button", { name: "Save changes" }).click();
  await expect(appPage.getByRole("button", { name: "Save changes" })).toHaveCount(0);
  const areaSection = settingsWin.getByTestId(`session-label-settings-section-${areaId}`);
  await expect(areaSection).toContainText("Single");

  // Delete Area group -> confirm dialog explains labels become Ungrouped -> Web & API survive
  // and existing root assignment keeps Web.
  await settingsWin.getByRole("button", { name: "Actions for Area" }).click();
  await appPage.getByRole("menuitem", { name: "Delete group" }).click();
  await expect(appPage.getByText(/2 labels move to Ungrouped/i)).toBeVisible();
  await appPage.getByRole("button", { name: "Delete group" }).click();
  await expect(appPage.getByRole("button", { name: "Delete group" })).toHaveCount(0);
  const ungrouped = settingsWin.getByTestId("session-label-settings-section-ungrouped");
  await expect(ungrouped.getByText("Web", { exact: true })).toBeVisible();
  await expect(ungrouped.getByText("API", { exact: true })).toBeVisible();
  const rootAfterDelete = await runtime.requestJSON<{ label_ids: string[] }>(
    `/api/workspaces/${workspace.id}/sessions/${conflictId}/labels?profile=default`
  );
  expect(rootAfterDelete.label_ids).toEqual([createdIds.Web]);
});

const PROXY_HOUR = 3_600_000;

/** Two Claude accounts, of which one waits for its quota, and one Codex account. */
function connectionAccounts(now: number): ProviderProxyTestAccount[] {
  const iso = (offset: number) => new Date(now + offset).toISOString();
  const claudeUsage = (session: number) => ({
    five_hour: { utilization: session, resets_at: iso(2 * PROXY_HOUR) },
    seven_day: { utilization: 40, resets_at: iso(72 * PROXY_HOUR) },
  });
  return [
    { provider: "claude", email: "mira@studio.example", plan: "pro", usage: claudeUsage(20) },
    {
      provider: "claude",
      email: "theo@studio.example",
      plan: "pro",
      waitsUntil: new Date(now + 2 * PROXY_HOUR),
      usage: claudeUsage(100),
    },
    {
      provider: "codex",
      email: "ravi@studio.example",
      plan: "pro",
      usage: {
        plan_type: "pro",
        rate_limit: {
          primary_window: {
            used_percent: 12,
            limit_window_seconds: 18_000,
            reset_at: Math.floor((now + 3 * PROXY_HOUR) / 1000),
          },
        },
      },
    },
  ];
}

// Invariant: an operator connects a provider proxy after the cleartext warning, adds its management
// key from Usage, keeps a provider on its direct sign-in, turns the proxy off and disconnects it.
// No key comes back to the browser. Real daemon and browser; the proxy is a local HTTP server with
// invented accounts. Usage itself belongs to provider-usage.spec.ts (E2E-002).
test("operator connects a provider proxy, sees its accounts, turns it off and disconnects it (E2E-001)", async ({
  appPage,
  browserArtifacts,
  runtime,
}) => {
  const proxy = await startProviderProxyServer(connectionAccounts(Date.now()));
  try {
    await ensureProjectWorkspace(appPage, runtime);
    await completeOnboardingIfPrompted(sessionLifecycleSelectors(appPage));
    await appPage.goto(runtime.url("/settings/providers"), { waitUntil: "domcontentloaded" });
    const settingsWin = appWindow(appPage, "settings");
    await expect(settingsWin).toBeVisible({ timeout: 20_000 });
    // Dialogs open outside the window.
    const part = (name: string) => appPage.getByTestId(`settings-provider-proxy-${name}`);
    const row = (provider: string) => part(`provider-${provider}`);
    const editor = part("editor");
    const address = editor.getByLabel("Address");
    const managementKey = editor.getByLabel("Management key");
    const usageControl = appPage.locator('[data-slot="os-menubar-usage"] button');
    const usagePopover = appPage.getByTestId("os-usage-popover");
    const changes: string[] = [];
    appPage.on("request", request => {
      const { pathname } = new URL(request.url());
      if (pathname.startsWith("/api/provider-proxy") && request.method() !== "GET") {
        changes.push(`${request.method()} ${pathname}`);
      }
    });

    await test.step("warns about cleartext before a key can leave the form", async () => {
      await part("connect").click();
      await expect(address).toBeFocused();
      await address.fill("http://192.168.1.20:8317");
      await editor.getByLabel("Client key").fill(proxy.clientKey);
      await expect(part("cleartext")).toContainText("This connection is not encrypted");
      await expect(part("editor-save")).toBeEnabled();
      await browserArtifacts.captureScreenshot("provider-proxy-cleartext-warning", appPage);
      expect(changes).toEqual([]);
    });

    await test.step("connects with the client key only", async () => {
      await address.fill(proxy.baseURL);
      await expect(part("cleartext")).toHaveCount(0);
      await part("editor-save").click();
      await expect(editor).toHaveCount(0, { timeout: 20_000 });
      await expect(part("state")).toHaveText("Connected");
      await expect(part("notice")).toContainText("Accounts are not visible");
      await expect(row("claude")).toContainText("Through the provider proxy");
      await expect(row("codex")).toContainText("Through the provider proxy");
      expect(changes).toEqual(["PUT /api/provider-proxy"]);
    });

    await test.step("opens the management key from Usage and shows the accounts", async () => {
      await usageControl.click();
      await usagePopover
        .getByRole("button", { name: "Add management key" })
        .click({ timeout: 30_000 });
      await expect(usagePopover).toBeHidden();
      await expect(managementKey).toBeFocused();
      // The saved key is a word. Its value never comes back.
      await expect(part("client-key-presence")).toContainText("Saved");
      await managementKey.fill(proxy.managementKey);
      await part("editor-save").click();
      await expect(editor).toHaveCount(0, { timeout: 20_000 });
      await expect(row("claude")).toContainText("1 of 2 accounts available");
      await expect(row("codex")).toContainText("1 of 1 account available");
      await expect(part("notice")).toHaveCount(0);
      await browserArtifacts.captureScreenshot("provider-proxy-connected", appPage);
    });

    await test.step("returns to the group from the Usage menu", async () => {
      await usageControl.click();
      await usagePopover.getByRole("button", { name: "Usage options" }).click();
      // The menu opens outside the popover.
      await appPage
        .getByRole("menuitem", { name: "Provider proxy settings" })
        .click({ timeout: 30_000 });
      await expect(usagePopover).toBeHidden();
      await expect(part("region")).toBeFocused();
      await expect(part("region")).toBeInViewport();
      await expect(editor).toHaveCount(0);
      // The route forgets the part that it opened, so a reload does not open it again.
      await expect.poll(() => new URL(appPage.url()).searchParams.get("proxy")).toBeNull();
    });

    await test.step("keeps Codex on its direct sign-in, then returns it to the proxy", async () => {
      await part("edit").click();
      await editor.getByRole("switch", { name: "Use the direct sign-in Codex" }).click();
      await part("editor-save").click();
      await expect(editor).toHaveCount(0);
      await expect(row("codex")).not.toContainText("Through the provider proxy");
      await expect(row("claude")).toContainText("Through the provider proxy");
      await part("use-codex").click();
      await expect(row("codex")).toContainText("Through the provider proxy");
    });

    await test.step("gives no key back to the browser", async () => {
      const kept = await appPage.evaluate(async () => {
        const status = await fetch("/api/provider-proxy");
        return JSON.stringify([
          { ...window.localStorage },
          { ...window.sessionStorage },
          window.location.href,
          document.documentElement.outerHTML,
          await status.text(),
        ]);
      });
      // A failed `toContain` would print the key.
      expect(kept.includes(proxy.clientKey)).toBe(false);
      expect(kept.includes(proxy.managementKey)).toBe(false);
    });

    await test.step("turns the proxy off and keeps its address", async () => {
      await part("enabled").click();
      await expect(part("state")).toHaveText("Off");
      await expect(part("address-value")).toHaveText(proxy.baseURL);
      await expect(row("claude")).not.toContainText("Through the provider proxy");
    });

    await test.step("disconnects after a confirmation", async () => {
      await part("disconnect").click();
      await expect(part("disconnect-dialog")).toContainText("Disconnect the provider proxy?");
      await part("disconnect-confirm").click();
      await expect(part("connect")).toBeVisible();
      await expect(part("address-value")).toHaveCount(0);
      expect(changes.at(-1)).toBe("DELETE /api/provider-proxy");
    });
  } finally {
    await proxy.close();
  }
});

test.describe("restart when idle", () => {
  const agentName = "faulty";
  const sessionName = "Fix the coupon rounding";

  test.use({
    runtimeOptions: {
      seed: {
        mockAgents: [
          {
            fixtureAgent: agentName,
            fixturePath: fileURLToPath(
              new URL(
                "../../../internal/testutil/acpmock/testdata/driver_fault_fixture.json",
                import.meta.url
              )
            ),
          },
        ],
      },
    },
  });

  test("E2E-004: a restart waits for the running turn that the menubar names, then CompozyOS restarts", async ({
    appPage,
    browserArtifacts,
    runtime,
  }) => {
    if (!runtime.paths) throw new Error("A scheduled restart E2E requires a launch-mode runtime.");
    const workspace = await runtime.resolveWorkspace(runtime.paths.workspaceDir);
    await ensureProjectWorkspace(appPage, runtime);
    await completeOnboardingIfPrompted(sessionLifecycleSelectors(appPage));
    const { session } = await runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
      method: "POST",
      body: JSON.stringify({ agent_name: agentName, name: sessionName, workspace: workspace.id }),
    });
    await appPage.goto(runtime.url(`/agents/${agentName}/sessions/${session.id}`), {
      waitUntil: "domcontentloaded",
    });
    const sessionUI = sessionWindowSelectors(sessionWindow(appPage, session.id), appPage);
    await sessionUI.composerTextarea.fill("block until canceled");
    await sessionUI.composerTextarea.press("Enter");
    await expect(sessionUI.composerStopButton).toBeVisible();

    await appPage.goto(runtime.url("/settings/general"), { waitUntil: "domcontentloaded" });
    const settingsUI = settingsOperatorSelectors(appWindow(appPage, "settings"));
    await settingsUI.general.idleReleaseInput.selectOption(
      await nextIdleReleaseValue(settingsUI.general.idleReleaseInput)
    );
    await settingsUI.general.saveButton.click();
    await settingsUI.general.restartTrigger.click();

    const dialog = appPage.getByTestId("restart-dialog");
    await expect(dialog.getByTestId("restart-dialog-continues")).toContainText(sessionName);
    await browserArtifacts.captureScreenshot("e2e-004-restart-dialog", appPage);
    const scheduled = appPage.waitForResponse(
      response =>
        new URL(response.url()).pathname === "/api/daemon/scheduled-restarts" &&
        response.request().method() === "POST"
    );
    await dialog.getByTestId("restart-dialog-when-idle").click();
    const { scheduled_restart: schedule } = (await (await scheduled).json()) as {
      scheduled_restart: { id: string };
    };
    await expect(dialog).toHaveCount(0);

    const wait = appPage.getByTestId("os-menubar-restart-wait");
    await expect(wait).toBeFocused();
    await appPage.keyboard.press("Enter");
    await expect(appPage.getByTestId("os-menubar-restart-wait-details")).toContainText(sessionName);
    await expect(appPage.getByTestId("scheduled-restart-notice")).toHaveCount(0);
    await browserArtifacts.captureScreenshot("e2e-004-restart-waits", appPage);

    await runtime.requestJSON(
      `/api/workspaces/${encodeURIComponent(workspace.id)}/sessions/${encodeURIComponent(session.id)}/prompt/cancel`,
      { method: "POST" }
    );

    await expect
      .poll(
        async () => {
          try {
            const body = await runtime.requestJSON<{ scheduled_restart: { state: string } }>(
              `/api/daemon/scheduled-restarts/${encodeURIComponent(schedule.id)}`
            );
            return body.scheduled_restart.state;
          } catch {
            return "unavailable";
          }
        },
        { timeout: 60_000 }
      )
      .toBe("applied");
    await reloadDaemonServedPage(appPage, runtime, "/", { readyTestId: "os-desktop" });
    await expect(wait).toHaveCount(0);
  });
});
