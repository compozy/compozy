import { mkdir, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import path from "node:path";

import type { Locator, Page } from "@playwright/test";

import type {
  AutomationDiscardedEvent,
  AutomationJob,
  AutomationRun,
  AutomationTrigger,
} from "@/systems/automation";
import type { LoopDefinition } from "@/systems/loops";
import { openAppWindow } from "../fixtures/os-navigation";
import { automationOperatorSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";
import { completeOnboardingIfPrompted, ensureProjectWorkspace } from "../fixtures/workspace";
import { humanizeAgentSlug } from "@compozy/client-core/identity";

// Suite: Automations editor (S3) — the one dialog creates a job or a trigger.
// Journeys: E2E-001 create steps (schedule), E2E-004 create steps (event), E2E-005 (Loop entry)
// and the check, the filter and the discarded event of always-on E2E-002.

const fixture = "../../../internal/testutil/acpmock/testdata/automation_task_fixture.json";
const fixturePath = fileURLToPath(new URL(fixture, import.meta.url));
const agentName = "browser-automation-runner";

test.use({
  runtimeOptions: {
    seed: {
      mockAgents: [{ fixturePath, fixtureAgent: "automation-runner", agentName }],
    },
  },
});

/** Opens the editor from the first-run empty state, or from New automation when rows exist. */
async function openEditor(win: Locator, start: "schedule" | "event"): Promise<void> {
  const emptyStart = win.getByTestId(`automations-empty-start-${start}`);
  if (await emptyStart.isVisible()) {
    await emptyStart.click();
    return;
  }
  await win.getByTestId("automations-create").click();
}

function editor(page: Page): Locator {
  return page.getByTestId("automation-editor-dialog");
}

async function pickAgent(page: Page, dialog: Locator): Promise<void> {
  await dialog.getByTestId("automation-agent-input").click();
  await page.getByTestId(`agent-command-item-${agentName}`).click();
}

test("operator creates a scheduled automation from the one editor", async ({
  appPage,
  runtime,
}) => {
  test.setTimeout(120_000);
  await ensureProjectWorkspace(appPage, runtime);
  await completeOnboardingIfPrompted(automationOperatorSelectors(appPage));

  const win = await openAppWindow(appPage, "Automations", "automations");
  await openEditor(win, "schedule");

  const dialog = editor(appPage);
  await expect(dialog).toBeVisible();
  await expect(dialog.getByText("New automation")).toBeVisible();
  await expect(dialog.getByTestId("automation-start-schedule")).toHaveAttribute(
    "aria-checked",
    "true"
  );

  await dialog.getByTestId("automation-name-input").fill("morning-digest");
  await dialog.getByRole("button", { name: "Weekdays 9am" }).click();
  await expect(dialog.getByTestId("automation-schedule-readout")).toContainText(
    "Every weekday at 09:00 UTC"
  );
  await expect(dialog.getByTestId("automation-editor-status")).toHaveText("Needs a fix");

  await pickAgent(appPage, dialog);
  await dialog.getByTestId("automation-prompt-input").fill("Summarize yesterday.");

  const sentence = dialog.getByTestId("automation-editor-sentence");
  await expect(sentence).toContainText(
    `Every weekday at 09:00 UTC, ask ${humanizeAgentSlug(agentName)}`
  );
  await expect(dialog.getByTestId("automation-editor-status")).toHaveText("Ready");
  await expect(dialog.getByTestId("automation-destination")).toContainText("Creates in");

  await dialog.getByTestId("automation-form-submit").click();

  await expect(appPage.getByText("Created morning-digest.")).toBeVisible();
  await expect(dialog).toBeHidden();

  const jobs = await runtime.requestJSON<{ jobs: AutomationJob[] }>("/api/automation/jobs");
  const job = jobs.jobs.find(item => item.name === "morning-digest");
  expect(job).toMatchObject({
    agent_name: agentName,
    enabled: true,
    schedule: expect.objectContaining({ mode: "cron", expr: "0 9 * * 1-5" }),
    scope: "workspace",
  });
  await expect(appPage).toHaveURL(new RegExp(`/automations/jobs/${job?.id ?? "missing"}`));
});

test("operator creates an event automation with a condition from the one editor", async ({
  appPage,
  runtime,
}) => {
  test.setTimeout(120_000);
  await ensureProjectWorkspace(appPage, runtime);
  await completeOnboardingIfPrompted(automationOperatorSelectors(appPage));

  const win = await openAppWindow(appPage, "Automations", "automations");
  await openEditor(win, "event");

  const dialog = editor(appPage);
  await expect(dialog).toBeVisible();
  await dialog.getByTestId("automation-start-event").click();
  await dialog.getByTestId("automation-event-session.stopped").click();
  await expect(dialog.getByTestId("automation-does-task")).toHaveCount(0);

  await dialog.getByTestId("automation-name-input").fill("summarize-failures");
  await dialog.getByTestId("automation-rule-add").click();
  await dialog.getByTestId("automation-rule-field-0").selectOption("data.stop_reason");
  await expect(dialog.getByTestId("automation-editor-status")).toHaveText("Needs a fix");
  await dialog.getByTestId("automation-rule-value-0").fill("error");

  await pickAgent(appPage, dialog);
  await dialog.getByTestId("automation-prompt-input").fill("Explain why the session failed.");
  await expect(dialog.getByTestId("automation-editor-sentence")).toContainText(
    "When a session stops in"
  );
  await expect(dialog.getByTestId("automation-editor-status")).toHaveText("Ready");

  await dialog.getByTestId("automation-form-submit").click();

  await expect(appPage.getByText("Created summarize-failures.")).toBeVisible();
  await expect(dialog).toBeHidden();

  const triggers = await runtime.requestJSON<{ triggers: AutomationTrigger[] }>(
    "/api/automation/triggers"
  );
  const trigger = triggers.triggers.find(item => item.name === "summarize-failures");
  expect(trigger).toMatchObject({
    agent_name: agentName,
    event: "session.stopped",
    filter_rules: [{ field: "data.stop_reason", op: "equals", value: ["error"] }],
    scope: "workspace",
  });
  await expect(appPage).toHaveURL(new RegExp(`/automations/triggers/${trigger?.id ?? "missing"}`));
});

test("always-on E2E-002 operator adds a check and a filter, tests them and runs a discarded event", async ({
  appPage,
  runtime,
}) => {
  test.setTimeout(180_000);
  const projectDir = runtime.paths?.workspaceDir;
  if (!projectDir) throw new Error("Expected a project folder for the file check journey.");
  const settings = await runtime.requestJSON<{
    config: Record<string, unknown>;
    revision: string;
  }>("/api/settings/automation");
  await runtime.requestJSON("/api/settings/automation", {
    method: "PATCH",
    body: JSON.stringify({
      expected_revision: settings.revision,
      config: { ...settings.config, prechecks_min_interval: "10s" },
    }),
  });
  const prices = path.join(projectDir, "prices");
  await mkdir(prices, { recursive: true });
  await writeFile(path.join(prices, "january.csv"), "sku,price\n1,10\n");
  await ensureProjectWorkspace(appPage, runtime);
  await completeOnboardingIfPrompted(automationOperatorSelectors(appPage));

  const win = await openAppWindow(appPage, "Automations", "automations");
  await openEditor(win, "schedule");
  const dialog = editor(appPage);
  await expect(dialog).toBeVisible();

  // A schedule that reads the files first. Only a saved check can be tested.
  await dialog.getByTestId("automation-name-input").fill("price-report");
  await dialog.getByTestId("automation-check-file").click();
  await expect(dialog.getByTestId("automation-editor-status")).toHaveText("Needs a fix");
  await dialog.getByTestId("automation-check-path").fill("prices/*.csv");
  await expect(dialog.getByTestId("automation-check-test")).toBeDisabled();
  await pickAgent(appPage, dialog);
  await dialog.getByTestId("automation-prompt-input").fill("Review payload deploy for main");
  await expect(dialog.getByTestId("automation-editor-status")).toHaveText("Ready");
  await dialog.getByTestId("automation-form-submit").click();
  await expect(appPage.getByText("Created price-report.")).toBeVisible();
  await expect(dialog).toBeHidden();

  const check = appPage.getByTestId("automation-rule-check");
  await expect(check).toContainText("prices/*.csv");
  // A second test still says "first check", because a test saves nothing.
  for (const label of ["first test", "second test"]) {
    const answer = appPage.waitForResponse(response =>
      new URL(response.url()).pathname.endsWith("/precheck/test")
    );
    await check.getByTestId("automation-check-test").click();
    expect(await (await answer).json(), label).toMatchObject({ result: "baseline" });
    await expect(check.getByTestId("automation-check-test-result"), label).toContainText(
      "This is the first check."
    );
  }
  const { jobs } = await runtime.requestJSON<{ jobs: AutomationJob[] }>("/api/automation/jobs");
  const job = jobs.find(item => item.name === "price-report");
  expect(job?.precheck).toMatchObject({ kind: "file", with: { path: "prices/*.csv" } });
  const jobRuns = await runtime.requestJSON<{ runs: AutomationRun[] }>(
    `/api/automation/jobs/${job?.id ?? "missing"}/runs`
  );
  expect(jobRuns.runs).toEqual([]);

  // A trigger on the same files that keeps only the removed ones.
  await appPage.goto(runtime.url("/automations?create=1&start=event"), {
    waitUntil: "domcontentloaded",
  });
  await expect(dialog).toBeVisible();
  await dialog.getByTestId("automation-name-input").fill("removed-prices");
  await dialog.getByTestId("automation-ready-trigger-file.changed").click();
  await dialog.getByTestId("automation-trigger-path").fill("prices/*.csv");
  const sample = dialog.getByTestId("automation-filter-sample-result");
  await expect(sample).toHaveText("Would start");
  await dialog.getByTestId("automation-rule-add").click();
  await dialog.getByTestId("automation-rule-field-0").selectOption("change");
  await dialog.getByTestId("automation-rule-operator-0").selectOption("equals");
  await dialog.getByTestId("automation-rule-value-0").selectOption("deleted");
  await expect(sample).toHaveText("Would not start");
  await pickAgent(appPage, dialog);
  await dialog.getByTestId("automation-prompt-input").fill("Review payload deploy for main");
  await expect(dialog.getByTestId("automation-editor-status")).toHaveText("Ready");
  await dialog.getByTestId("automation-form-submit").click();
  await expect(appPage.getByText("Created removed-prices.")).toBeVisible();

  const { triggers } = await runtime.requestJSON<{ triggers: AutomationTrigger[] }>(
    "/api/automation/triggers"
  );
  const trigger = triggers.find(item => item.name === "removed-prices");
  expect(trigger).toMatchObject({
    template_id: "file.changed",
    template_config: { path: "prices/*.csv", every: "1m" },
    filter_rules: [{ field: "change", op: "equals", value: ["deleted"] }],
  });
  const triggerPath = `/api/automation/triggers/${trigger?.id ?? "missing"}`;
  await runtime.requestJSON(`${triggerPath}?profile=default`, {
    method: "PATCH",
    body: JSON.stringify({ template_config: { path: "prices/*.csv", every: "1s" } }),
  });

  // The first look saves how things are now, so a new file counts only after it.
  let written = 0;
  const discarded = async () => {
    const payload = await runtime.requestJSON<{ events: AutomationDiscardedEvent[] }>(
      `${triggerPath}/discarded`
    );
    if (payload.events.length === 0) {
      written += 1;
      await writeFile(path.join(prices, `new-${written}.csv`), "sku,price\n");
    }
    return payload.events;
  };
  await expect
    .poll(async () => (await discarded()).length, { intervals: [3_000], timeout: 75_000 })
    .toBeGreaterThan(0);
  const event = (await discarded()).at(-1);
  if (!event) throw new Error("Expected a discarded event.");

  await appPage.goto(runtime.url(`/automations/triggers/${trigger?.id ?? "missing"}`), {
    waitUntil: "domcontentloaded",
  });
  const row = appPage.getByTestId(`automation-discarded-${event.id}`);
  await expect(row).toContainText("Did not match:");
  await row.getByTestId(`automation-discarded-run-${event.id}`).click();
  await expect(row.getByTestId(`automation-discarded-open-${event.id}`)).toBeVisible({
    timeout: 30_000,
  });
  await expect(row.getByTestId(`automation-discarded-run-${event.id}`)).toHaveCount(0);
  // A second request gives the same run.
  const replay = (await discarded()).find(item => item.id === event.id);
  const again = await runtime.requestJSON<{ run: AutomationRun }>(
    `/api/automation/discarded/${event.id}/run?profile=default`,
    { method: "POST" }
  );
  expect(again.run.id).toBe(replay?.replay_run_id);
});

const eventLoopName = "automate-on-event-e2e";

/** A one-node Loop whose start allowlist permits event automations. */
const eventLoopDefinition: LoopDefinition = {
  apiVersion: "compozy.loop/v1",
  kind: "Loop",
  meta: {
    name: eventLoopName,
    description: "A Loop an event automation can start.",
    catalog: { category: "Testing" },
  },
  concurrency: "allow",
  contract: {
    goal: "Record that an event started the Loop.",
    definition_of_done: "The transform completes.",
    stop_when: "nodes.finish.status == 'succeeded'",
    iteration_cap: 1,
    no_progress: { window: 2 },
    budget: { tokens: 0, wall_clock_sec: 0, on_exceeded: "halt" },
    terminal_states: ["done", "failed", "blocked", "exhausted", "stalled"],
  },
  graph: {
    nodes: [
      {
        id: "finish",
        class: "action",
        kind: "transform",
        params: { map: { done: { value: true } } },
      },
    ],
    edges: [],
  } as LoopDefinition["graph"],
  start: [{ kind: "http" }, { kind: "trigger" }],
};

test("E2E-005 operator automates a Loop from its page and finds it through the Start panel", async ({
  appPage,
  runtime,
}) => {
  test.setTimeout(120_000);
  await ensureProjectWorkspace(appPage, runtime);
  await completeOnboardingIfPrompted(automationOperatorSelectors(appPage));
  const workspaces = await runtime.requestJSON<{ workspaces: Array<{ id: string }> }>(
    "/api/workspaces"
  );
  const workspaceID = workspaces.workspaces[0]?.id;
  if (!workspaceID) throw new Error("Expected an active workspace for the Loop entry journey.");
  await runtime.requestJSON(`/api/workspaces/${encodeURIComponent(workspaceID)}/loops`, {
    method: "POST",
    body: JSON.stringify({ definition: eventLoopDefinition }),
  });

  const loopPath = `/loops/${encodeURIComponent(eventLoopName)}`;
  await appPage.goto(runtime.url(loopPath), { waitUntil: "domcontentloaded" });
  await expect(appPage.getByTestId("loop-start-bindings")).toContainText("Manual only");

  await appPage.getByTestId("loop-automate-action").click();
  await appPage.getByTestId("loop-automate-event").click();

  const dialog = editor(appPage);
  await expect(dialog).toBeVisible();
  await expect(dialog.getByTestId("automation-start-event")).toHaveAttribute(
    "aria-checked",
    "true"
  );
  await expect(dialog.getByTestId("automation-does-loop")).toHaveAttribute("aria-checked", "true");
  await expect(dialog.getByTestId("automation-does-agent")).toBeDisabled();
  await expect(dialog.getByTestId("loop-target-select")).toContainText(eventLoopName);

  await dialog.getByTestId("automation-name-input").fill("loop-on-stop");
  await expect(dialog.getByTestId("automation-editor-sentence")).toContainText(
    `start the Loop ${eventLoopName}`
  );
  await expect(dialog.getByTestId("automation-editor-status")).toHaveText("Ready");
  await dialog.getByTestId("automation-form-submit").click();

  await expect(appPage.getByText("Created loop-on-stop.")).toBeVisible();
  await expect(dialog).toBeHidden();
  const triggers = await runtime.requestJSON<{ triggers: AutomationTrigger[] }>(
    "/api/automation/triggers"
  );
  const trigger = triggers.triggers.find(item => item.name === "loop-on-stop");
  expect(trigger).toMatchObject({
    target_kind: "loop",
    loop_target: expect.objectContaining({ loop_name: eventLoopName }),
  });

  await appPage.goto(runtime.url(loopPath), { waitUntil: "domcontentloaded" });
  const bindings = appPage.getByTestId("loop-start-bindings");
  // The rail card folds by default (LoopRailSection: the gist carries the answer);
  // the link to the filtered listing sits inside it.
  const bindingsCard = bindings.getByRole("button", { name: /^Automations\s*1 automation$/ });
  await expect(bindingsCard).toBeVisible();
  await bindingsCard.click();
  const openAutomations = bindings.getByTestId("loop-bindings-open-automations");
  await expect(openAutomations).toHaveText(/1 automation/);
  await openAutomations.click();

  await expect(appPage).toHaveURL(new RegExp(`/automations\\?loop=${eventLoopName}`));
  const rows = appPage.locator('[data-testid^="automation-row-"]');
  await expect(rows).toHaveCount(1);
  await expect(
    appPage.getByTestId(`automation-row-trigger-${trigger?.id ?? "missing"}`)
  ).toBeVisible();
});

// F1 (QA walk): a full page load of a create link opens the editor, keeps `create=1`
// unquoted, and the params leave the URL only when the dialog closes.
test("a cold-loaded create link opens the editor and clears on close", async ({
  appPage,
  runtime,
}) => {
  test.setTimeout(120_000);
  await ensureProjectWorkspace(appPage, runtime);
  await completeOnboardingIfPrompted(automationOperatorSelectors(appPage));

  await appPage.goto(runtime.url("/automations?create=1&start=event"), {
    waitUntil: "domcontentloaded",
  });

  const dialog = editor(appPage);
  await expect(dialog).toBeVisible();
  await expect(dialog.getByTestId("automation-start-event")).toHaveAttribute(
    "aria-checked",
    "true"
  );
  expect(new URL(appPage.url()).search).not.toContain("%22");

  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
  await expect(appPage).toHaveURL(/\/automations(?:\?(?!.*create=).*)?$/);
});

test("S10: a retired job.task automation stays listed, disabled, and preserved with replacement guidance", async ({
  appPage,
  runtime,
}) => {
  test.setTimeout(120_000);
  await ensureProjectWorkspace(appPage, runtime);
  await completeOnboardingIfPrompted(automationOperatorSelectors(appPage));

  const retiredJob = {
    profile_id: "00000000000000000000000000",
    profile_name: "default",
    id: "job-retired-task",
    name: "dependency-review",
    agent_name: "",
    prompt: "",
    schedule: { mode: "cron", expr: "0 8 * * 1" },
    scheduler: { job_id: "job-retired-task", registered: false },
    next_run: null,
    scope: "global",
    source: "config",
    target_kind: "retired_target",
    enabled: false,
    retry: { strategy: "none", max_retries: 0, base_delay: "" },
    fire_limit: { max: 12, window: "1h" },
    task: {
      title: "Review dependency updates",
      owner: { kind: "pool", ref: "reviewers" },
    },
    created_at: "2026-09-29T10:00:00Z",
    updated_at: "2026-10-01T12:00:00Z",
  };

  await appPage.route("**/api/automation/jobs**", async route => {
    const url = new URL(route.request().url());
    if (url.pathname === "/api/automation/jobs") {
      await route.fulfill({
        json: {
          jobs: [retiredJob],
          page: { has_more: false, limit: 50, total: 1 },
        },
      });
      return;
    }
    if (url.pathname === `/api/automation/jobs/${retiredJob.id}`) {
      await route.fulfill({ json: { job: retiredJob } });
      return;
    }
    if (url.pathname === `/api/automation/jobs/${retiredJob.id}/runs`) {
      await route.fulfill({
        json: { runs: [], page: { has_more: false, limit: 20, total: 0 } },
      });
      return;
    }
    await route.continue();
  });

  const win = await openAppWindow(appPage, "Automations", "automations");
  const row = win.getByTestId(`automation-row-job-${retiredJob.id}`);
  await expect(row).toBeVisible();
  await expect(row.getByTestId("automation-retired-badge")).toHaveText("Retired");
  await expect(win.getByTestId(`automation-switch-${retiredJob.id}`)).toHaveCount(0);
  await expect(row.getByTestId(`automation-sentence-${retiredJob.id}`)).toContainText(
    /agent or Loop/i
  );

  await row.getByRole("link", { name: `Open ${retiredJob.name}`, exact: true }).click();
  await expect(win.getByTestId("automation-detail-panel")).toBeVisible();
  await expect(win.getByTestId("automation-enable-switch")).toHaveCount(0);
  await expect(win.getByTestId("automation-run-now-btn")).toHaveCount(0);
  await expect(win.getByTestId("automation-pause-line")).toContainText(/agent or Loop/i);
  await expect(win.getByTestId("automation-lockbar")).toContainText(/retired task target/i);
  await expect(win.getByTestId("automation-detail-panel")).toContainText("Retired task target");
});
