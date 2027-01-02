import { randomUUID } from "node:crypto";
import { mkdir, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import path from "node:path";

import { attachPicture, chooseTheme, mapInStyle } from "../fixtures/fleet-map";
import {
  appWindow,
  ensureAppWindow,
  openAppWindow,
  sessionWindow,
  setGlobalScope,
} from "../fixtures/os-navigation";
import type { BrowserRuntime } from "../fixtures/runtime";
import { sessionLifecycleSelectors, sessionWindowSelectors } from "../fixtures/selectors";
import type { Locator, Page } from "@playwright/test";

import { expect, test } from "../fixtures/test";
import { ensureProjectWorkspace, completeOnboardingIfPrompted } from "../fixtures/workspace";
import { humanizeAgentSlug } from "@compozy/client-core/identity";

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
const linkedGoalFixture = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "..",
  "fixtures",
  "linked-goal.fixture.json"
);
const mockAgentProvider = "acpmock";
const reasoningCatalogModel = "qa-browser-model-alt";
const reasoningCatalogModelLabel = "QA Browser Model Alt";

test.use({ viewport: { width: 1440, height: 900 } });

test.beforeEach(async ({ appPage, runtime }) => {
  await ensureProjectWorkspace(appPage, runtime);
});

test.describe("seeded agent detail", () => {
  test.use({
    runtimeOptions: {
      seed: {
        mockAgents: [
          {
            fixturePath: browserLifecycleFixture,
            fixtureAgent: "browser-lifecycle-agent",
            agentName: "agent-detail-primary",
          },
          {
            fixturePath: browserLifecycleFixture,
            fixtureAgent: "browser-lifecycle-agent",
            agentName: "agent-detail-secondary",
            category_path: ["Engineering"],
          },
        ],
      },
    },
  });

  test("operator inspects, duplicates, edits, creates, and deletes agents", async ({
    appPage,
    runtime,
  }) => {
    await test.step("operator opens an agent detail page and changes the session command picker selection", async () => {
      const ui = sessionLifecycleSelectors(appPage);

      await completeOnboardingIfPrompted(ui);
      const agentsWin = await openAppWindow(appPage, "Agents", "agents");
      const fleet = sessionLifecycleSelectors(agentsWin);
      await expect.poll(() => new URL(appPage.url()).pathname).toBe("/agents");

      await expect(fleet.agentRow("agent-detail-primary")).toBeVisible();
      await expect(fleet.agentRow("agent-detail-secondary")).toBeVisible();
      await fleet.agentRow("agent-detail-primary").click();
      await expect.poll(() => new URL(appPage.url()).pathname).toBe("/agents/agent-detail-primary");

      await expect(appPage.getByTestId("agent-detail-page")).toBeVisible();
      await expect(appPage.getByTestId("agent-detail-header-name")).toHaveText(
        "Agent Detail Primary"
      );
      await expect(appPage.getByTestId("agent-profile-kind")).toHaveText("On-demand");
      await expect(appPage.getByTestId("agent-setup-check-ins")).toHaveCount(0);

      await appPage.getByTestId("agent-setup-tools").click();
      await expect.poll(() => new URL(appPage.url()).searchParams.get("panel")).toBe("tools");
      await expect(appPage.getByTestId("agent-profile-panel")).toBeVisible();
      await expect(appPage.getByTestId("agent-mcp-empty")).toBeVisible();
      await appPage.keyboard.press("Escape");
      await expect(appPage.getByTestId("agent-profile-panel")).toHaveCount(0);

      await fleet.agentPageNewSession.click();
      const trigger = appPage.getByTestId("session-create-agent-select");
      await expect(trigger).toBeVisible();
      await trigger.click();

      const secondary = appPage.getByTestId("agent-command-item-agent-detail-secondary");
      await expect(secondary).toBeVisible();
      await secondary.click();
      await expect(trigger).toContainText(humanizeAgentSlug("agent-detail-secondary"));

      await trigger.click();
      await expect(secondary).toHaveAttribute("data-checked", "true");

      await appPage.keyboard.press("Escape");
      await appPage.keyboard.press("Escape");
      await expect(appPage.getByTestId("session-create-dialog")).toHaveCount(0);
    });

    await test.step("operator duplicates an agent from the overflow menu", async () => {
      await appPage.goto(runtime.url("/agents"), { waitUntil: "domcontentloaded" });
      const ui = sessionLifecycleSelectors(appPage);
      await completeOnboardingIfPrompted(ui);
      const agentsWin = await ensureAppWindow(appPage, "Agents", "agents");
      const fleet = sessionLifecycleSelectors(agentsWin);
      await fleet.agentRow("agent-detail-primary").click();

      await appPage.getByTestId("agent-page-overflow").click();
      await appPage.getByTestId("agent-page-duplicate").click();
      await expect(appPage.getByTestId("agent-create-dialog")).toBeVisible();
      await expect(appPage.getByTestId("agent-create-name")).toHaveValue("");
      await expect(appPage.getByText("MCP servers are not copied.")).toHaveCount(0);

      await appPage.keyboard.press("Escape");
      await expect(appPage.getByTestId("agent-create-dialog")).toHaveCount(0);
    });

    await test.step("operator renames an agent in place and the slug stays", async () => {
      await appPage.goto(runtime.url("/agents"), { waitUntil: "domcontentloaded" });
      const ui = sessionLifecycleSelectors(appPage);
      await completeOnboardingIfPrompted(ui);
      const agentsWin = await ensureAppWindow(appPage, "Agents", "agents");
      const fleet = sessionLifecycleSelectors(agentsWin);
      await fleet.agentRow("agent-detail-primary").click();
      await expect(appPage.getByTestId("agent-detail-page")).toBeVisible();

      await appPage.getByRole("button", { name: /^Edit name:/ }).click();
      const saveResponse = appPage.waitForResponse(
        response =>
          response.request().method() === "PUT" &&
          response.url().includes("/api/agents/agent-detail-primary")
      );
      await appPage.getByRole("textbox", { name: "Name" }).fill("Primary Captain");
      await appPage.keyboard.press("Enter");
      expect((await saveResponse).ok()).toBe(true);
      await expect(appPage.getByTestId("agent-detail-header-name")).toHaveText("Primary Captain");
      await expect.poll(() => new URL(appPage.url()).pathname).toBe("/agents/agent-detail-primary");
    });

    await test.step("an old settings link lands on the home's own control", async () => {
      await appPage.goto(runtime.url("/agents/agent-detail-primary/settings?section=runtime"), {
        waitUntil: "domcontentloaded",
      });
      await completeOnboardingIfPrompted(sessionLifecycleSelectors(appPage));
      await expect(appPage.getByTestId("agent-profile-panel")).toHaveCount(0);
      await expect(appPage.getByTestId("agent-setup-model-select")).toBeVisible();
    });

    await test.step("operator creates an agent with a persisted model and reasoning default", async () => {
      if (!runtime.paths) {
        throw new Error("agent create browser test requires launch-mode runtime paths");
      }

      const workspace = await runtime.resolveWorkspace(runtime.paths.workspaceDir);
      await appPage.goto(runtime.url("/agents"), { waitUntil: "domcontentloaded" });
      await completeOnboardingIfPrompted(sessionLifecycleSelectors(appPage));

      await appPage.getByTestId("agents-topbar-create").click();
      await expect(appPage.getByTestId("agent-create-dialog")).toBeVisible();
      await appPage.getByTestId("agent-create-name").fill("reasoning-default-agent");
      await expect(appPage.getByTestId("agent-create-runtime")).toBeVisible();

      const runtimeTrigger = appPage.getByTestId("agent-create-runtime-select");
      await runtimeTrigger.click();
      await expect(appPage.getByTestId("runtime-selector-popup")).toBeVisible();
      await appPage
        .locator(`[data-provider="${mockAgentProvider}"][data-model="${reasoningCatalogModel}"]`)
        .click();

      const reasoningStrip = appPage.getByTestId("runtime-selector-reasoning");
      await expect(reasoningStrip).toHaveAttribute("data-reasoning-mode", "levels");
      const reasoningSlider = reasoningStrip.getByRole("slider");
      await reasoningSlider.press("End");
      await expect(reasoningSlider).toHaveAttribute("aria-valuetext", "High");
      await appPage.keyboard.press("Escape");
      await expect(runtimeTrigger).toContainText(reasoningCatalogModelLabel);
      await expect(runtimeTrigger).toContainText("High");

      await appPage
        .getByTestId("agent-create-prompt")
        .locator('[contenteditable="true"]')
        .fill("Keep runtime selection truthful.");

      const createRequestPromise = appPage.waitForRequest(
        request => request.method() === "POST" && new URL(request.url()).pathname === "/api/agents"
      );
      const createResponsePromise = appPage.waitForResponse(
        response =>
          response.request().method() === "POST" &&
          new URL(response.url()).pathname === "/api/agents"
      );
      await appPage.getByTestId("submit-agent-create").click();

      const createRequest = await createRequestPromise;
      const createResponse = await createResponsePromise;
      expect(new URL(createRequest.url()).searchParams.get("profile")).toBe("default");
      expect(createRequest.postDataJSON()).toMatchObject({
        scope: "workspace",
        agent: {
          name: "reasoning-default-agent",
          provider: mockAgentProvider,
          model: reasoningCatalogModel,
          reasoning_effort: "high",
          prompt: "Keep runtime selection truthful.",
        },
      });
      expect(createResponse.ok()).toBe(true);

      const created = (await createResponse.json()) as {
        agent: { name: string; provider: string; model?: string; reasoning_effort?: string };
      };
      expect(created.agent).toMatchObject({
        name: "reasoning-default-agent",
        provider: mockAgentProvider,
        model: reasoningCatalogModel,
        reasoning_effort: "high",
      });
      await expect
        .poll(() => new URL(appPage.url()).pathname)
        .toBe("/agents/reasoning-default-agent");

      const rehydrated = await runtime.requestJSON<{
        agent: { name: string; provider: string; model?: string; reasoning_effort?: string };
      }>(`/api/agents/reasoning-default-agent?workspace=${encodeURIComponent(workspace.id)}`);
      expect(rehydrated.agent).toMatchObject({
        name: "reasoning-default-agent",
        provider: mockAgentProvider,
        model: reasoningCatalogModel,
        reasoning_effort: "high",
      });
    });

    await test.step("operator deletes an agent from the overflow with typed confirm", async () => {
      await appPage.goto(runtime.url("/agents"), { waitUntil: "domcontentloaded" });
      const ui = sessionLifecycleSelectors(appPage);
      await completeOnboardingIfPrompted(ui);
      const agentsWin = await ensureAppWindow(appPage, "Agents", "agents");
      const fleet = sessionLifecycleSelectors(agentsWin);
      await fleet.agentRow("agent-detail-secondary").click();
      await appPage.getByTestId("agent-page-overflow").click();
      await appPage.getByTestId("agent-page-delete").click();
      await expect(appPage.getByTestId("agent-delete-dialog")).toBeVisible();
      await expect(appPage.getByTestId("agent-delete-confirm")).toBeDisabled();
      await appPage.getByTestId("agent-delete-confirm-typing").fill("agent-detail-secondary");
      await expect(appPage.getByTestId("agent-delete-confirm")).toBeEnabled();
      await appPage.getByTestId("agent-delete-confirm").click();
      await expect.poll(() => new URL(appPage.url()).pathname).toBe("/agents");
      await expect(fleet.agentRow("agent-detail-secondary")).toHaveCount(0);
    });
  });
});

const OWL_WIZARD = {
  avatar: "character",
  character: "animals/owl",
  body: { id: "outfits/wizard" },
};

/** Opens the chooser of an always-on agent and picks a head and a body. The caller closes it. */
async function pickOwlWizard(
  page: Page,
  onPart: (chooser: Locator, part: "head" | "body") => Promise<void> = async () => {}
) {
  await page.getByTestId("agent-create-avatar").click();
  const chooser = page.getByTestId("agent-look-chooser");
  const pick = (step: string, name: string) =>
    chooser
      .getByRole("region", { name: step, exact: true })
      .getByRole("button", { name, exact: true });
  await pick("Style", "Animals").click();
  await pick("Character", "Owl").click();
  await expect(pick("Character", "Owl")).toHaveAttribute("aria-pressed", "true");
  await onPart(chooser, "head");
  await chooser.getByRole("tab", { name: /^Body/ }).click();
  await pick("Group", "Outfits").click();
  await pick("Body", "Wizard").click();
  await expect(pick("Body", "Wizard")).toHaveAttribute("aria-pressed", "true");
  await onPart(chooser, "body");
  await expect(chooser.getByText("Owl · Wizard")).toBeVisible();
}

/**
 * Creates an always-on agent through the create screen, unstarted. The options set its permission
 * level and its look.
 */
async function createAlwaysOnAgent(
  appPage: Page,
  runtime: { url: (path: string) => string },
  name: string,
  {
    level,
    look,
  }: {
    level?: "approve-all" | "approve-edits";
    look?: { pick: () => Promise<void>; saved: object };
  } = {}
) {
  await appPage.goto(runtime.url("/agents"), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(sessionLifecycleSelectors(appPage));
  await appPage.getByTestId("agents-topbar-create").click();
  await expect(appPage.getByTestId("agent-create-dialog")).toBeVisible();
  await appPage.getByTestId("agent-create-name").fill(name);
  const runtimeTrigger = appPage.getByTestId("agent-create-runtime-select");
  await runtimeTrigger.click();
  const runtimePopup = appPage.getByTestId("runtime-selector-popup");
  await expect(runtimePopup).toBeVisible();
  // A model that was chosen before is in Recent and in its provider section.
  // A search leaves out Recent, so the exact ID selects a single provider row.
  await runtimePopup.getByTestId("runtime-selector-search").fill(reasoningCatalogModel);
  const modelRow = runtimePopup.locator(
    `[data-provider="${mockAgentProvider}"][data-model="${reasoningCatalogModel}"]`
  );
  await expect(modelRow).toHaveCount(1);
  await modelRow.click();
  await appPage.keyboard.press("Escape");
  await expect(runtimeTrigger).toContainText(reasoningCatalogModelLabel);
  await appPage
    .getByTestId("agent-create-prompt")
    .locator('[contenteditable="true"]')
    .fill("Watch the repository and report what needs attention.");

  // A runtime available in both scopes survives switching to Always-on's global scope.
  const alwaysOn = appPage.getByTestId("agent-create-kind-always-on");
  await expect(alwaysOn).toContainText("Always-on");
  await expect(appPage.getByTestId("agent-create-kind-on-demand")).toContainText("On-demand");
  await alwaysOn.click();
  await expect(runtimeTrigger).toContainText(reasoningCatalogModelLabel);
  if (look) {
    await look.pick();
    await appPage.getByTestId("agent-look-done").click();
    await expect(appPage.getByTestId("agent-look-chooser")).toHaveCount(0);
  }
  await appPage.getByTestId("agent-create-where").click();
  await appPage.getByText("Decide later", { exact: true }).click();
  await expect(appPage.getByTestId("agent-create-where")).toContainText("Decide later");

  await appPage.getByRole("button", { name: "Advanced", exact: true }).click();
  const auto = appPage.getByTestId("agent-create-permissions-auto");
  await expect(auto).toContainText("Auto-review");
  await expect(auto).toHaveAttribute("aria-checked", "true");
  if (level) {
    const choice = appPage.getByTestId(`agent-create-permissions-${level}`);
    await expect(choice).toContainText(level === "approve-all" ? "Full access" : "Accept edits");
    await choice.click();
  }

  const createRequest = appPage.waitForRequest(
    request => request.method() === "POST" && new URL(request.url()).pathname === "/api/agents"
  );
  const createResponse = appPage.waitForResponse(
    response =>
      response.request().method() === "POST" && new URL(response.url()).pathname === "/api/agents"
  );
  await appPage.getByTestId("submit-agent-create").click();
  expect((await createRequest).postDataJSON()).toMatchObject({
    scope: "global",
    agent: {
      name,
      kind: "always_on",
      provider: mockAgentProvider,
      model: reasoningCatalogModel,
      permissions: level ?? "auto",
      ...(look ? { appearance: look.saved } : {}),
    },
  });
  const response = await createResponse;
  expect(response.ok(), await response.text()).toBe(true);
  await expect.poll(() => new URL(appPage.url()).pathname).toBe(`/agents/${name}`);
}

interface CompanionInstance {
  id: string;
  main_session_id: string;
}

async function startCompanionInstance(page: Page, runtime: BrowserRuntime, agent: string) {
  await ensureProjectWorkspace(page, runtime);
  const workspace =
    runtime.seeded.workspace ??
    (runtime.paths && (await runtime.resolveWorkspace(runtime.paths.workspaceDir)));
  if (!workspace) throw new Error("The companion needs a workspace.");
  const { instance } = await runtime.requestJSON<{ instance: CompanionInstance }>(
    "/api/agent-instances",
    { method: "POST", body: JSON.stringify({ agent, workspace: workspace.id }) }
  );
  return instance;
}

async function openCompanion(
  page: Page,
  runtime: BrowserRuntime,
  agent: string,
  instance: CompanionInstance
) {
  const id = instance.main_session_id;
  await page.goto(runtime.url(`/agents/${agent}/sessions/${id}`), {
    waitUntil: "domcontentloaded",
  });
  await sessionWindow(page, id).getByTestId("session-actions-trigger").click();
  await page.getByTestId("session-companion-toggle").click();
  const panel = page.getByTestId("always-on-companion-panel");
  await expect(panel).toBeVisible();
  return panel;
}

// Seed past activity only. The browser reads the history and changes rules through the daemon.
async function seedReviewerHistory(runtime: BrowserRuntime, instance: CompanionInstance) {
  if (runtime.mode !== "launch" || !runtime.paths)
    throw new Error("Reviewer history requires an isolated browser home.");
  const { DatabaseSync } = await import("node:sqlite");
  const db = new DatabaseSync(path.join(runtime.paths.homeDir, "compozy.db"));
  try {
    db.prepare(`INSERT INTO action_decisions
      (id, session_id, instance_id, tool_id, input_digest, verdict, decided_by, risk, reason, model, summary, created_at)
      VALUES (?, ?, ?, 'compozy__terminal_exec', ?, 'run', 'reviewer', 'medium', ?, ?, ?, ?)`).run(
      "adec_publish_branch",
      instance.main_session_id,
      instance.id,
      "publish-branch",
      "You asked to publish this branch.",
      reasoningCatalogModel,
      JSON.stringify({ subject: "command:git push", text: "git push" }),
      Date.now() * 1000
    );
  } finally {
    db.close();
  }
}

test.describe("always-on agent Goal", () => {
  const agent = "release-writer";
  test.use({
    runtimeOptions: {
      seed: {
        mockAgents: [
          {
            fixturePath: linkedGoalFixture,
            fixtureAgent: "linked-goal-agent",
            agentName: agent,
            kind: "always_on",
          },
        ],
      },
    },
  });

  test("always-on parity E2E-004: a person starts a Goal in the main chat, talks, pauses and resumes it", async ({
    appPage,
    runtime,
  }) => {
    if (runtime.mode !== "launch" || !runtime.paths)
      throw new Error("The Goal needs an isolated workspace for its judge model.");
    const configDir = path.join(runtime.paths.workspaceDir, ".compozy");
    await mkdir(configDir, { recursive: true });
    await writeFile(
      path.join(configDir, "config.toml"),
      `[loops.defaults.delivery.runtime_defaults.judge]\nmodel = "${reasoningCatalogModel}"\n`,
      "utf8"
    );
    const instance = await startCompanionInstance(appPage, runtime, agent);
    const mainId = instance.main_session_id;
    await appPage.goto(runtime.url(`/agents/${agent}/sessions/${mainId}`), {
      waitUntil: "domcontentloaded",
    });
    const win = sessionWindow(appPage, mainId);
    const ui = sessionWindowSelectors(win);
    const goal = win.getByTestId("session-goal-strip");

    await ui.composerTextarea.fill("/goal Write the release notes");
    await ui.composerTextarea.press("Enter");
    await expect(goal).toHaveAttribute("data-state", "active", { timeout: 20_000 });
    await expect(goal).toContainText("Write the release notes");
    await expect(goal.getByTestId("goal-control-state")).toHaveText("Working");
    await expect(goal.getByTestId("goal-open-conversation")).toBeVisible();

    // The Goal holds its own turn open, so an answer here proves that the main chat is free.
    await ui.composerTextarea.fill("Can we talk while the Goal works?");
    await ui.composerTextarea.press("Enter");
    await expect(ui.chatView).toContainText("Yes. The Goal works in its own conversation.", {
      timeout: 20_000,
    });
    await expect(goal).toHaveAttribute("data-state", "active");

    await goal.getByTestId("goal-control-pause").click();
    await expect(goal).toHaveAttribute("data-state", "paused", { timeout: 20_000 });
    await expect(goal.getByTestId("goal-control-state")).toHaveText("Paused");

    await goal.getByTestId("goal-control-resume").click();
    await expect(goal).toHaveAttribute("data-state", "active", { timeout: 20_000 });
    await expect(goal.getByTestId("goal-control-pause")).toBeEnabled();
  });
});

test.describe("always-on agent vocabulary", () => {
  // The seed registers the acpmock provider and its catalog models for the create screen.
  test.use({
    runtimeOptions: {
      seed: {
        mockAgents: [
          {
            fixturePath: browserLifecycleFixture,
            fixtureAgent: "browser-lifecycle-agent",
            agentName: "always-on-vocabulary-seed",
          },
        ],
      },
    },
  });

  test("autonomy E2E-003: switch an existing agent to Auto-review and require approval for a reviewed command", async ({
    appPage,
    runtime,
  }) => {
    const agent = "branch-reviewer";
    await createAlwaysOnAgent(appPage, runtime, agent, { level: "approve-edits" });
    await expect(appPage.getByTestId("agent-setup-permissions")).toContainText("Accept edits");
    await appPage.getByTestId("agent-setup-permissions").click();
    await expect(appPage.getByTestId("agent-permissions-level-approve-edits")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    const save = appPage.waitForResponse(
      response =>
        response.request().method() === "PUT" &&
        new URL(response.url()).pathname === `/api/agents/${agent}`
    );
    await appPage.getByRole("button", { name: "Use Auto-review" }).click();
    const saved = await save;
    expect(saved.ok(), await saved.text()).toBe(true);
    await appPage.reload({ waitUntil: "domcontentloaded" });
    await expect(appPage.getByTestId("agent-permissions-level-auto")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    await expect(appPage.getByRole("button", { name: "Use Auto-review" })).toHaveCount(0);

    const instance = await startCompanionInstance(appPage, runtime, agent);
    await seedReviewerHistory(runtime, instance);
    const panel = await openCompanion(appPage, runtime, agent, instance);
    await panel.getByRole("button", { name: "Without a question" }).click();
    const row = panel
      .getByRole("listitem")
      .filter({ has: appPage.getByText("git push", { exact: true }) });
    await expect(row.getByText("Reviewer", { exact: true })).toBeVisible();
    await expect(row.getByText("You asked to publish this branch.")).toBeVisible();
    await expect(row.locator("time")).toBeVisible();
    const rule = row.getByRole("button", { name: "Rule for git push" });
    const subjects = async () =>
      (
        await runtime.requestJSON<{ subjects: string[] }>(
          `/api/agent-instances/${instance.id}/always-ask`
        )
      ).subjects;
    expect(await subjects()).toEqual([]);
    await rule.click();
    await appPage.getByRole("menuitem", { name: "Always ask for git push" }).click();
    await expect.poll(subjects).toEqual(["command:git push"]);
    await rule.click();
    await appPage.getByRole("menuitem", { name: "Stop asking always" }).click();
    await expect.poll(subjects).toEqual([]);
  });

  test("autonomy E2E-004: snooze and complete a follow-up, then disable automatic follow-ups", async ({
    appPage,
    runtime,
  }) => {
    const agent = "account-coordinator";
    await createAlwaysOnAgent(appPage, runtime, agent);
    const instance = await startCompanionInstance(appPage, runtime, agent);
    const panel = await openCompanion(appPage, runtime, agent, instance);
    const section = panel.getByTestId("companion-follow-ups");
    const options = section.getByRole("button", { name: "Follow-up options" });
    const title = "Send Ana the revised contract";
    await options.click();
    await appPage.getByRole("menuitem", { name: "Add", exact: true }).click();
    const dialog = appPage.getByRole("dialog", { name: "Add follow-up" });
    await dialog.getByRole("textbox", { name: "Title" }).fill(title);
    await dialog.getByRole("button", { name: "Add", exact: true }).click();
    const row = section.getByRole("article", { name: title });
    await expect(row).toBeVisible();
    const list = async (state: string) =>
      (
        await runtime.requestJSON<{
          follow_ups: { id: string; title: string; state: string; snoozed_until?: string }[];
        }>(`/api/agent-instances/${instance.id}/follow-ups?state=${state}`)
      ).follow_ups;
    const item = (await list("open")).find(entry => entry.title === title);
    if (!item) throw new Error("The new follow-up is missing.");
    expect(item).toMatchObject({ title, state: "open" });
    await row.getByRole("button", { name: `Snooze ${title}` }).click();
    await appPage.getByRole("menuitem", { name: "In 1 hour" }).click();
    await expect(row).toContainText("Snoozed until");
    const snoozed = (await list("snoozed")).find(entry => entry.id === item.id);
    expect(snoozed).toMatchObject({ id: item.id, title, state: "snoozed" });
    expect(Date.parse(snoozed?.snoozed_until ?? "")).toBeGreaterThan(Date.now());
    await row.getByRole("button", { name: "Done", exact: true }).click();
    await expect(row).toHaveCount(0);
    await options.click();
    const enabled = appPage.getByRole("switch", { name: "Follow-ups on" });
    await expect(enabled).toBeChecked();
    await enabled.click();
    await expect(section).toContainText("Automatic follow-ups are off.");
    const { instances } = await runtime.requestJSON<{
      instances: { id: string; follow_ups_enabled: boolean }[];
    }>("/api/agent-instances?all_workspaces=true");
    expect(instances.find(entry => entry.id === instance.id)?.follow_ups_enabled).toBe(false);
    expect(await list("done")).toContainEqual(
      expect.objectContaining({ id: item.id, title, state: "done" })
    );
  });

  test("E2E-001: an always-on agent created at Full access reads Always-on and Full access", async ({
    appPage,
    runtime,
  }) => {
    await createAlwaysOnAgent(appPage, runtime, "watch-captain", { level: "approve-all" });
    await expect(appPage.getByTestId("agent-profile-kind")).toHaveText("Always-on");
    await expect(appPage.getByTestId("agent-setup-permissions")).toContainText("Full access");
    await expect(appPage.getByText(/Stays on/)).toHaveCount(0);

    await test.step("List and Kanban keep a second root for the same agent", async () => {
      await ensureProjectWorkspace(appPage, runtime);
      const workspace =
        runtime.seeded.workspace ??
        (runtime.paths && (await runtime.resolveWorkspace(runtime.paths.workspaceDir)));
      if (!workspace) throw new Error("The session catalog needs a workspace.");
      const agent = "watch-captain";
      const { instance } = await runtime.requestJSON<{ instance: { main_session_id: string } }>(
        "/api/agent-instances",
        { method: "POST", body: JSON.stringify({ agent, workspace: workspace.id }) }
      );
      const { session } = await runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
        method: "POST",
        body: JSON.stringify({ agent_name: agent, workspace: workspace.id }),
      });
      expect(instance.main_session_id).toBeTruthy();
      expect(session.id).not.toBe(instance.main_session_id);
      await appPage.goto(runtime.url("/sessions"), { waitUntil: "domcontentloaded" });
      const win = appWindow(appPage, "session");
      const view = win.getByRole("group", { name: "View" });
      await view.getByRole("button", { name: "List" }).click();
      const row = (id: string) => win.locator(`[data-testid$="-session-${id}"]`);
      // Always-on mains are first-class rows and cards (always-on-unified US-001, US-003).
      // The second root and the main each render once.
      await expect(row(session.id)).toBeVisible();
      await expect(row(instance.main_session_id)).toHaveCount(1);
      await view.getByRole("button", { name: "Kanban" }).click();
      await expect(win.getByTestId(`session-board-card-${session.id}`)).toBeVisible();
      await expect(win.getByTestId(`session-board-card-${instance.main_session_id}`)).toHaveCount(
        1
      );
    });
  });

  // The head goes to each list and to the map. The body goes only to the map and the chooser.
  test("agent-reach E2E-004: an always-on agent keeps its chosen head and body in the list and on the map", async ({
    appPage,
    runtime,
  }, testInfo) => {
    test.setTimeout(180_000);
    const agent = "night-owl";
    await chooseTheme(appPage, runtime, "dark");
    await createAlwaysOnAgent(appPage, runtime, agent, {
      look: {
        pick: () =>
          pickOwlWizard(appPage, (chooser, part) =>
            attachPicture(chooser, testInfo, `chooser-${part}-dark`)
          ),
        saved: OWL_WIZARD,
      },
    });
    await ensureProjectWorkspace(appPage, runtime);
    const workspace =
      runtime.seeded.workspace ??
      (runtime.paths && (await runtime.resolveWorkspace(runtime.paths.workspaceDir)));
    if (!workspace) throw new Error("The map needs a workspace.");
    const { instance } = await runtime.requestJSON<{ instance: { main_session_id: string } }>(
      "/api/agent-instances",
      { method: "POST", body: JSON.stringify({ agent, workspace: workspace.id }) }
    );

    for (const theme of ["dark", "light"] as const) {
      await chooseTheme(appPage, runtime, theme);
      await appPage.goto(runtime.url("/agents"), { waitUntil: "domcontentloaded" });
      const fleet = appPage.getByTestId("agent-fleet-page");
      const entry = fleet
        .locator(`[data-testid="agent-card-${agent}"], [data-testid="agent-row-${agent}"]`)
        .first();
      await expect(entry.locator('[data-slot="agent-avatar"] .avatar-character')).toBeVisible();
      await attachPicture(fleet, testInfo, `agent-list-${theme}`);

      await appPage.goto(runtime.url("/sessions"), { waitUntil: "domcontentloaded" });
      const win = appWindow(appPage, "session");
      const view = win.getByRole("group", { name: "View" });
      await view.getByRole("button", { name: "List" }).click();
      await expect(
        win
          .getByTestId(`always-on-avatar-cell-${instance.main_session_id}`)
          .locator(".avatar-character")
      ).toBeVisible();
      await attachPicture(win, testInfo, `session-list-${theme}`);
      await view.getByRole("button", { name: "Map" }).click();
      const map = await mapInStyle(appPage, "offices");
      const seat = map
        .locator(".fv-seat")
        .filter({ has: appPage.getByRole("button", { name: /Always-on agent\./ }) });
      await expect(seat).toHaveCount(1);
      await expect(seat.locator(".fv-character .avatar-character")).toBeVisible();
      await attachPicture(win, testInfo, `agent-on-map-${theme}`);
    }

    await test.step("The chooser in the light theme", async () => {
      await appPage.goto(runtime.url("/agents"), { waitUntil: "domcontentloaded" });
      await appPage.getByTestId("agents-topbar-create").click();
      await appPage.getByTestId("agent-create-kind-always-on").click();
      await appPage.getByTestId("agent-create-avatar").click();
      const chooser = appPage.getByTestId("agent-look-chooser");
      await expect(chooser.getByRole("tab", { name: /^Body/ })).toBeVisible();
      await attachPicture(chooser, testInfo, "chooser-head-light");
    });
  });

  // always-on-placement E2E-001 (#2471 US-001, US-003, US-007): the Drawer tucks the project's
  // agents behind one header toggle that stays open across a reload, and the Always-on shelf lists
  // the agents alone.
  test("always-on placement: the Drawer holds the agents and the shelf lists them alone", async ({
    appPage,
    runtime,
  }) => {
    await createAlwaysOnAgent(appPage, runtime, "drawer-captain");
    await createAlwaysOnAgent(appPage, runtime, "drawer-scout");
    await ensureProjectWorkspace(appPage, runtime);
    const workspace =
      runtime.seeded.workspace ??
      (runtime.paths && (await runtime.resolveWorkspace(runtime.paths.workspaceDir)));
    if (!workspace) throw new Error("The session catalog needs a workspace.");
    const mains: string[] = [];
    const own: string[] = [];
    for (const agent of ["drawer-captain", "drawer-scout"]) {
      const { instance } = await runtime.requestJSON<{ instance: { main_session_id: string } }>(
        "/api/agent-instances",
        { method: "POST", body: JSON.stringify({ agent, workspace: workspace.id }) }
      );
      mains.push(instance.main_session_id);
      const { session } = await runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
        method: "POST",
        body: JSON.stringify({ agent_name: agent, workspace: workspace.id }),
      });
      own.push(session.id);
    }

    await appPage.goto(runtime.url("/sessions"), { waitUntil: "domcontentloaded" });
    const win = appWindow(appPage, "session");
    await win.getByRole("group", { name: "View" }).getByRole("button", { name: "List" }).click();
    const row = (id: string) => win.locator(`[data-testid$="-session-${id}"]`);
    for (const id of [...own, ...mains]) await expect(row(id)).toBeVisible();

    await test.step("View options → Drawer tucks the agents behind the header toggle", async () => {
      await win.locator('[data-testid$="-view-options-trigger"]').first().click();
      await appPage.getByRole("menuitemradio", { name: "Drawer" }).click();
      await appPage.keyboard.press("Escape");
      const drawer = win.getByRole("button", { name: /^Always-on agents, 2, collapsed/ });
      await expect(drawer).toBeVisible();
      for (const id of own) await expect(row(id)).toBeVisible();
      for (const id of mains) await expect(row(id)).toHaveCount(0);

      await drawer.click();
      const open = win.getByRole("button", { name: /^Always-on agents, 2, expanded/ });
      await expect(open).toHaveAttribute("aria-expanded", "true");
      const block = win.locator(`[id="${await open.getAttribute("aria-controls")}"]`);
      for (const id of mains)
        await expect(block.locator(`[data-testid$="-session-${id}"]`)).toBeVisible();
    });

    await test.step("the window keeps Drawer and the open drawer across a reload", async () => {
      await appPage.reload({ waitUntil: "domcontentloaded" });
      await completeOnboardingIfPrompted(sessionLifecycleSelectors(appPage));
      const open = win.getByRole("button", { name: /^Always-on agents, 2, expanded/ });
      await expect(open).toBeVisible();
      for (const id of mains) await expect(row(id)).toBeVisible();
    });

    await test.step("the Always-on shelf lists only the agents", async () => {
      const shelf = win.locator('[data-testid$="-always-on-shelf"]').first();
      await expect(shelf).toHaveAccessibleName(/^Always-on agents, 2/);
      await shelf.click();
      await expect(shelf).toHaveAttribute("aria-pressed", "true");
      // The shelf lists the agents through the list's own body, as Archived does.
      for (const id of mains) await expect(row(id)).toBeVisible();
      for (const id of own) await expect(row(id)).toHaveCount(0);
      await shelf.click();
      for (const id of own) await expect(row(id)).toBeVisible();
    });
  });

  // always-on-pinned-grouping E2E-001 (US-002, US-004): under All projects the Always-on shelf
  // groups its agents as the list does, and lists them flat with location lines under Group by None.
  test("always-on shelf: agents group under their projects and carry location lines ungrouped", async ({
    appPage,
    runtime,
  }) => {
    if (!runtime.paths?.homeDir) throw new Error("A second project needs a launch-mode runtime.");
    await createAlwaysOnAgent(appPage, runtime, "shelf-north");
    await createAlwaysOnAgent(appPage, runtime, "shelf-south");
    const first =
      runtime.seeded.workspace ?? (await runtime.resolveWorkspace(runtime.paths.workspaceDir));
    // A project outside the runtime home: directories below it are internal state.
    const secondDir = `${runtime.paths.homeDir}-shelf-south-${randomUUID()}`;
    await mkdir(secondDir, { recursive: true });
    const second = await runtime.resolveWorkspace(secondDir);
    const placed: { workspace: { id: string; name: string }; main: string }[] = [];
    for (const [agent, workspace] of [
      ["shelf-north", first],
      ["shelf-south", second],
    ] as const) {
      const { instance } = await runtime.requestJSON<{ instance: { main_session_id: string } }>(
        "/api/agent-instances",
        { method: "POST", body: JSON.stringify({ agent, workspace: workspace.id }) }
      );
      placed.push({ workspace, main: instance.main_session_id });
    }

    await appPage.reload({ waitUntil: "domcontentloaded" });
    await completeOnboardingIfPrompted(sessionLifecycleSelectors(appPage));
    await setGlobalScope(appPage, true);
    try {
      await appPage.getByRole("menuitem", { name: "Session", exact: true }).click();
      await appPage.getByTestId("os-menubar-command-shell.sessions.toggle").click();
      const modal = appPage.getByTestId("os-sessions-modal");
      await expect(modal).toBeVisible();
      const row = (id: string) => modal.getByTestId(`os-sessions-modal-session-${id}`);
      const groupBy = async (by: "project" | "none") => {
        await modal.getByTestId("os-sessions-modal-view-options-trigger").click();
        await appPage.getByTestId(`os-sessions-modal-group-by-${by}`).click();
        await appPage.keyboard.press("Escape");
      };

      const shelf = modal.getByTestId("os-sessions-modal-always-on-shelf");
      await shelf.click();
      await expect(shelf).toHaveAttribute("aria-pressed", "true");

      await test.step("Group by Project lists each agent under its project header", async () => {
        await groupBy("project");
        for (const { workspace, main } of placed) {
          const group = modal.locator(`section[data-group-key="project:${workspace.id}"]`);
          await expect(group.getByTestId(`os-sessions-modal-session-${main}`)).toBeVisible();
          await expect(modal.getByTestId(`session-row-location-${main}`)).toHaveCount(0);
        }
      });

      await test.step("Group by None lists the agents flat, each with its location line", async () => {
        await groupBy("none");
        await expect(modal.locator("section[data-group-key]")).toHaveCount(0);
        for (const { workspace, main } of placed) {
          await expect(row(main)).toBeVisible();
          await expect(modal.getByTestId(`session-row-location-${main}`)).toContainText(
            workspace.name
          );
        }
      });
    } finally {
      // The Sessions dialog covers the menubar, so a reload closes it and any open menu first.
      await appPage.reload({ waitUntil: "domcontentloaded" });
      await completeOnboardingIfPrompted(sessionLifecycleSelectors(appPage));
      await expect(appPage.getByTestId("os-global-scope-toggle")).toHaveAttribute(
        "aria-pressed",
        "true"
      );
      // Narrow again so the persisted breadth returns to its default for the tests that follow.
      await setGlobalScope(appPage, false);
    }
  });

  test("E2E-002: the setup rows and pages use one noun, and old slugs still open them", async ({
    appPage,
    runtime,
  }) => {
    await createAlwaysOnAgent(appPage, runtime, "watch-setup");
    await expect(appPage.getByText("Setup", { exact: true })).toBeVisible();
    const setupRows = [
      ["agent-setup-behavior", /^Instructions/],
      ["agent-setup-model", /^Model/],
      ["agent-setup-check-ins", /^Heartbeat/],
      ["agent-setup-memory", /^Memory/],
      ["agent-setup-tools", /^Tools/],
      ["agent-setup-permissions", /^Permissions/],
    ] as const;
    for (const [testId, title] of setupRows) {
      await expect(appPage.getByTestId(testId)).toHaveText(title);
    }

    await appPage.getByTestId("agent-setup-check-ins").click();
    await expect.poll(() => new URL(appPage.url()).pathname).toBe("/agents/watch-setup/check-ins");
    const agentsWindow = appWindow(appPage, "agents");
    const content = agentsWindow.locator('[data-slot="page-content"]');
    await expect(appPage.getByRole("heading", { level: 1, name: "Heartbeat" })).toBeVisible();
    await expect(content.getByRole("heading", { level: 2, name: "Heartbeat" })).toBeVisible();

    await appPage.goto(runtime.url("/agents/watch-setup/what-it-does"), {
      waitUntil: "domcontentloaded",
    });
    await completeOnboardingIfPrompted(sessionLifecycleSelectors(appPage));
    await expect(appPage.getByRole("heading", { level: 1, name: "Instructions" })).toBeVisible();
    await expect(content.getByRole("heading", { level: 2, name: "Instructions" })).toBeVisible();
  });

  // #1653: an operator action that would take a dirty editor away asks first. Back held by the
  // question stays on the editor's route after Keep editing; Cmd+W asks, keeps the window on Keep
  // editing and closes it on Discard.
  test("E2E-003: a dirty Instructions page asks before Back or Cmd+W takes it away", async ({
    appPage,
    runtime,
  }) => {
    await createAlwaysOnAgent(appPage, runtime, "watch-unsaved");
    await appPage.getByTestId("agent-setup-behavior").click();
    const editorPath = "/agents/watch-unsaved/what-it-does";
    await expect.poll(() => new URL(appPage.url()).pathname).toBe(editorPath);
    const agentsWindow = appWindow(appPage, "agents");
    const never = "Never deploy on Fridays";
    await agentsWindow.getByRole("textbox", { name: "Add something it must never do" }).fill(never);
    await appPage.keyboard.press("Enter");
    const edit = agentsWindow.getByText(never, { exact: true });
    await expect(edit).toBeVisible();
    const dialog = appPage.getByTestId("unsaved-guard-dialog");
    const keepEditing = appPage.getByTestId("unsaved-guard-keep-editing");

    await appPage.goBack({ waitUntil: "commit" });
    await expect(dialog).toBeVisible();
    await keepEditing.click();
    await expect(dialog).toBeHidden();
    await expect.poll(() => new URL(appPage.url()).pathname).toBe(editorPath);
    await expect(edit).toBeVisible();

    await appPage.getByRole("heading", { level: 1, name: "Instructions" }).click();
    await appPage.keyboard.press("ControlOrMeta+W");
    await expect(dialog).toBeVisible();
    await expect(dialog).toContainText("Your edits to Instructions will be lost.");
    await keepEditing.click();
    await expect(dialog).toBeHidden();
    await expect(edit).toBeVisible();

    await appPage.keyboard.press("ControlOrMeta+W");
    await expect(dialog).toBeVisible();
    await appPage.getByTestId("unsaved-guard-discard").click();
    await expect(dialog).toBeHidden();
    await expect(agentsWindow).toHaveCount(0);
  });
});

test.describe("fleet scan journey", () => {
  test.use({
    runtimeOptions: {
      seed: {
        mockAgents: [
          {
            fixturePath: browserLifecycleFixture,
            fixtureAgent: "browser-lifecycle-agent",
            agentName: "fleet-release",
            category_path: ["Engineering", "Release"],
          },
          {
            fixturePath: browserLifecycleFixture,
            fixtureAgent: "browser-lifecycle-agent",
            agentName: "fleet-ops",
            category_path: ["Operations"],
          },
        ],
      },
    },
  });

  test("operator lands on /agents, searches, filters by maker, clears, and opens an agent", async ({
    appPage,
  }) => {
    const ui = sessionLifecycleSelectors(appPage);
    await completeOnboardingIfPrompted(ui);
    const agentsWin = await openAppWindow(appPage, "Agents", "agents");
    const fleet = sessionLifecycleSelectors(agentsWin);
    await expect.poll(() => new URL(appPage.url()).pathname).toBe("/agents");

    await expect(fleet.agentRow("fleet-release")).toBeVisible();
    await expect(fleet.agentRow("fleet-ops")).toBeVisible();

    await expect(appPage.getByTestId("agents-section-on-demand")).toBeVisible();
    await appPage.getByTestId("listing-view-rows").click();
    await expect.poll(() => new URL(appPage.url()).searchParams.get("view")).toBe("rows");
    await expect(fleet.agentRow("fleet-release")).toBeVisible();
    await appPage.getByTestId("listing-view-cards").click();
    await expect.poll(() => new URL(appPage.url()).searchParams.get("view")).toBeNull();

    await appPage.getByTestId("agent-fleet-search").fill("release");
    await expect.poll(() => new URL(appPage.url()).searchParams.get("q")).toBe("release");
    await expect(fleet.agentRow("fleet-release")).toBeVisible();
    await expect(fleet.agentRow("fleet-ops")).toHaveCount(0);

    const search = appPage.getByTestId("agent-fleet-search");
    await appPage.getByTestId("agent-fleet-filters-add").click();
    await appPage.getByRole("option", { name: "Made by" }).click();
    await appPage.getByRole("option", { name: "An extension" }).click();
    await expect.poll(() => new URL(appPage.url()).searchParams.get("owner")).toBe("extension");

    await search.fill("ops");
    await expect(search).toHaveValue("ops");
    await expect.poll(() => new URL(appPage.url()).searchParams.get("q")).toBe("ops");
    await expect(appPage.getByTestId("agent-fleet-filtered-empty")).toBeVisible();
    await appPage.getByTestId("agent-fleet-clear-filters").click();
    await expect.poll(() => new URL(appPage.url()).search).toBe("");
    await expect(fleet.agentRow("fleet-ops")).toBeVisible();

    await fleet.agentRow("fleet-release").click();
    await expect.poll(() => new URL(appPage.url()).pathname).toBe("/agents/fleet-release");
  });
});

test.describe("empty-fleet first-contact journey", () => {
  test("operator sees first-run empty copy and can open New agent", async ({
    appPage,
    runtime,
  }) => {
    await appPage.route("**/api/agents**", async route => {
      const url = new URL(route.request().url());
      if (url.pathname === "/api/agents/catalog") {
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({
            agents: [],
            facets: { active: 0, categories: [], idle: 0, total: 0 },
            page: {
              has_more: false,
              limit: Number(url.searchParams.get("limit") ?? "50"),
              total: 0,
            },
            sessions_available: true,
          }),
        });
        return;
      }
      if (url.pathname !== "/api/agents") {
        await route.fallback();
        return;
      }
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ agents: [] }),
      });
    });
    await appPage.goto(runtime.url("/agents"), { waitUntil: "domcontentloaded" });
    const ui = sessionLifecycleSelectors(appPage);
    await completeOnboardingIfPrompted(ui);
    await expect.poll(() => new URL(appPage.url()).pathname).toBe("/agents");

    await expect(appPage.getByTestId("agent-fleet-empty")).toBeVisible();
    await expect(appPage.getByText("No agents yet")).toBeVisible();
    await expect(
      appPage.getByText(
        "An agent is an assistant with its own instructions and model. Create one to start working with it."
      )
    ).toBeVisible();
    await expect(appPage.getByTestId("agents-topbar-create")).toHaveCount(0);
    await appPage.getByTestId("agent-fleet-empty-create").click();
    await expect(appPage.getByTestId("agent-create-dialog")).toBeVisible();
  });
});
