import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

import type { Locator, Page } from "@playwright/test";

import { sessionWindow } from "../fixtures/os-navigation";
import type { BrowserRuntime, RuntimePaths } from "../fixtures/runtime";
import { runBrowserRuntimeCLIJSON } from "../fixtures/scenario-contracts";
import { sessionWindowSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";
import { completeOnboardingIfPrompted } from "../fixtures/workspace";

const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../../..");
const agentFixture = path.join(
  repoRoot,
  "internal/testutil/acpmock/testdata/browser_transcript_components_fixture.json"
);
// The TS fixture extension of the render integration suite: `get_issue` binds `issue_card`.
const renderFixtureSource = path.join(repoRoot, "internal/components/testdata/render-fixture.ts");
// The live fixture: `get_run` binds the live `run` component, which pushes progress frames.
const liveFixtureSource = path.join(repoRoot, "internal/components/testdata/live-run-fixture.ts");
const agentName = "transcript-components-agent";
const buildTimeoutMs = 300_000;

const seed = { mockAgents: [{ fixturePath: agentFixture, fixtureAgent: agentName }] };

test.use({
  runtimeOptions: { extensionsAllowUnverified: true, toolsExternalDefault: "enabled", seed },
});

function requireLaunchPaths(runtime: BrowserRuntime): RuntimePaths {
  if (!runtime.paths)
    throw new Error("transcript components E2E requires launch-mode runtime paths");
  return runtime.paths;
}

/**
 * Build and install a fixture extension named `fixture` from `extensionSource`. The source
 * imports the TypeScript SDK from `__SDK_ROOT__`; `placeholders` fills its other markers.
 */
async function installFixtureExtension(
  runtime: BrowserRuntime,
  root: string,
  extensionSource: string,
  placeholders: Readonly<Record<string, string>> = {}
) {
  const sourceDir = path.join(root, "fixture");
  let source = (await readFile(extensionSource, "utf8")).replaceAll(
    "__SDK_ROOT__",
    path.join(repoRoot, "sdk/typescript/src")
  );
  for (const [marker, value] of Object.entries(placeholders)) {
    source = source.replaceAll(marker, value);
  }
  await mkdir(sourceDir, { recursive: true });
  await writeFile(path.join(sourceDir, "index.ts"), source);
  await writeFile(
    path.join(sourceDir, "package.json"),
    JSON.stringify({
      scripts: {
        build: "bun build index.ts --target=node --format=cjs --outfile=dist/index.cjs",
        start: "node dist/index.cjs",
      },
    })
  );
  const build = await runBrowserRuntimeCLIJSON<{ generation_dir: string }>(
    runtime,
    ["extension", "build", sourceDir],
    { timeoutMs: buildTimeoutMs }
  );
  const installed = await runBrowserRuntimeCLIJSON<{ name: string }>(runtime, [
    "extension",
    "install",
    build.generation_dir,
    "--allow-unverified",
    "--yes",
  ]);
  expect(installed.name).toBe("fixture");
  await expect
    .poll(
      async () =>
        (await runtime.requestJSON<{ extension: { state: string } }>("/api/extensions/fixture"))
          .extension.state,
      { timeout: 60_000 }
    )
    .toBe("active");
}

async function counterLines(counterPath: string, line: string): Promise<number> {
  const log = await readFile(counterPath, "utf8").catch(() => "");
  return log.split("\n").filter(entry => entry === line).length;
}

function renderCount(counterPath: string): Promise<number> {
  return counterLines(counterPath, "render");
}

/** Installs the render fixture with live updates off; every render appends one line. */
function installRenderFixture(runtime: BrowserRuntime, root: string, counterPath: string) {
  return installFixtureExtension(runtime, root, renderFixtureSource, {
    __FIXTURE_VERSION__: "0.1.0",
    __COUNTER_PATH__: counterPath,
    __LIVE_ENABLED__: "false",
  });
}

/** Opens a new session of the mock agent and returns its window. */
async function openFixtureSession(appPage: Page, runtime: BrowserRuntime) {
  await completeOnboardingIfPrompted(appPage);
  const workspace = await runtime.resolveWorkspace(requireLaunchPaths(runtime).workspaceDir);
  const created = await runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
    method: "POST",
    body: JSON.stringify({ agent_name: agentName, workspace: workspace.id }),
  });
  const sessionId = created.session.id;
  await appPage.goto(runtime.url(`/agents/${agentName}/sessions/${sessionId}`));
  const window = sessionWindow(appPage, sessionId);
  await expect(window).toBeVisible({ timeout: 20_000 });
  return { window, ui: sessionWindowSelectors(window, appPage) };
}

async function barContentGaps(cell: Locator, value: string) {
  return cell.getByText(value, { exact: true }).evaluate(label => {
    const group = label.parentElement;
    if (!group) throw new Error("Missing rendered bar group.");
    const bounds = group.getBoundingClientRect();
    const contents = Array.from(group.children, child => child.getBoundingClientRect());
    return {
      left: Math.min(...contents.map(box => box.left)) - bounds.left,
      right: bounds.right - Math.max(...contents.map(box => box.right)),
    };
  });
}

test("tool cards and agent openui fences render, survive reload, and note a failed render", async ({
  appPage,
  runtime,
}) => {
  test.setTimeout(600_000);
  requireLaunchPaths(runtime);
  const root = await mkdtemp(path.join(os.tmpdir(), "compozy-transcript-components-"));
  const counterPath = path.join(root, "render.log");
  try {
    await installRenderFixture(runtime, root, counterPath);
    const { window, ui } = await openFixtureSession(appPage, runtime);

    // E2E-001 (US-001, US-002). Invariant: a completed bound tool call shows the extension's
    // card with daemon provenance, and a reload draws the persisted snapshot without a render.
    // Owner: session transcript browser rendering; canonical suite: this file.
    await ui.composerTextarea.fill("show the fixture issue");
    await ui.composerTextarea.press("Enter");
    await expect(window.getByText("Issue loaded.")).toBeVisible({ timeout: 30_000 });
    const card = window
      .getByTestId("component-block-row")
      .filter({ has: appPage.getByRole("heading", { name: "ENG-142 Fix login redirect" }) });
    await expect(card).toBeVisible({ timeout: 30_000 });
    await expect(card.locator('[data-slot="component-block-footer"]')).toContainText(
      "From Fixture"
    );
    expect(await renderCount(counterPath)).toBe(1);

    await appPage.reload({ waitUntil: "domcontentloaded" });
    await expect(card).toBeVisible({ timeout: 30_000 });
    await expect(card.locator('[data-slot="component-block-footer"]')).toContainText(
      "From Fixture"
    );
    expect(await renderCount(counterPath)).toBe(1);

    // E2E-005 (US-003). Invariant: a render past the deadline leaves the completed tool call
    // and one quiet notice, never a card.
    await ui.composerTextarea.fill("show the slow issue");
    await ui.composerTextarea.press("Enter");
    await expect(window.getByText("Slow issue loaded.")).toBeVisible({ timeout: 30_000 });
    const notice = window.locator('[data-slot="component-block-notice"]');
    await expect(notice).toHaveCount(1, { timeout: 30_000 });
    await expect(notice).toHaveAttribute("data-code", "component_render_timeout");
    await expect(notice).toContainText(
      "Couldn't show Fixture issue: the extension didn't respond in time."
    );
    await expect(window.getByTestId("component-block-row")).toHaveCount(2);

    // E2E-002 (US-004). Invariant: an agent `openui` fence renders its built-ins while it
    // streams, resolves its extension node once, and a reload replays the persisted snapshot.
    const rendersBefore = await renderCount(counterPath);
    await ui.composerTextarea.fill("show the release summary");
    await ui.composerTextarea.press("Enter");
    await expect(window.getByText("Release summary ready.")).toBeVisible({ timeout: 30_000 });
    const fence = window
      .locator('[data-slot="component-block-root"]')
      .filter({ has: appPage.getByRole("heading", { name: "Release v0.5.4" }) });
    const expectFenceRendered = async () => {
      await expect(fence).toBeVisible({ timeout: 30_000 });
      await expect(fence.getByText("Merged PRs")).toBeVisible();
      await expect(fence.getByText("Open blockers")).toBeVisible();
      const table = fence.getByRole("table").filter({
        has: appPage.getByRole("columnheader", { name: "Stage", exact: true }),
      });
      await expect(table.getByRole("columnheader", { name: "Stage" })).toBeVisible();
      await expect(table.getByRole("row", { name: "Review changes Done" })).toBeVisible();
      await expect(table.getByRole("row", { name: "Prepare release Pending" })).toBeVisible();
      await expect(window.getByText("Release summary ready.")).toBeVisible();
      await expect(fence.getByRole("heading", { name: "ENG-142 Fix login redirect" })).toBeVisible({
        timeout: 30_000,
      });
      await expect(fence.getByRole("link", { name: /Open milestone/ })).toHaveAttribute(
        "href",
        "https://linear.app/acme/milestone/v054"
      );
    };
    await expectFenceRendered();
    await expect.poll(() => renderCount(counterPath), { timeout: 30_000 }).toBe(rendersBefore + 1);

    await appPage.reload({ waitUntil: "domcontentloaded" });
    await expectFenceRendered();
    expect(await renderCount(counterPath)).toBe(rendersBefore + 1);

    const metrics = fence.getByRole("table").filter({
      has: appPage.getByRole("columnheader", { name: "Checks passed", exact: true }),
    });
    const passed = metrics.getByRole("cell", { name: "18", exact: true });
    const total = metrics.getByRole("cell", { name: "24", exact: true });
    for (const direction of ["ltr", "rtl"]) {
      await metrics.evaluate((table, dir) => table.setAttribute("dir", dir), direction);
      const left = await barContentGaps(passed, "18");
      const right = await barContentGaps(total, "24");
      expect(left.left).toBeLessThan(left.right);
      expect(right.right).toBeLessThan(right.left);
    }
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

test.describe("card actions", () => {
  // The tool policy asks first, so a card's tool action goes through the approval prompt.
  test.use({
    runtimeOptions: { extensionsAllowUnverified: true, toolsExternalDefault: "ask", seed },
  });

  test("a card runs an approved tool action and sends a confirmed message", async ({
    appPage,
    runtime,
  }) => {
    test.setTimeout(600_000);
    requireLaunchPaths(runtime);
    const root = await mkdtemp(path.join(os.tmpdir(), "compozy-transcript-actions-"));
    const counterPath = path.join(root, "render.log");
    try {
      await installRenderFixture(runtime, root, counterPath);
      const { window, ui } = await openFixtureSession(appPage, runtime);

      // E2E-003 (US-006, US-007). Invariant: a card's tool action runs only after the
      // approval prompt, and a prompt_session action sends the exact confirmed text as the
      // operator's message, labeled with the component. Owner: session transcript browser
      // actions; canonical suite: this file.
      await ui.composerTextarea.fill("show action fence");
      await ui.composerTextarea.press("Enter");
      const card = window
        .locator('[data-slot="component-block-root"]')
        .filter({ has: appPage.getByRole("heading", { name: "ENG-142 Fix login redirect" }) });
      const assign = card.getByRole("button", { name: "Assign to me" });
      await expect(assign).toBeVisible({ timeout: 30_000 });

      await assign.click();
      const approval = appPage.getByRole("dialog", { name: 'Run "Assign to me"?' });
      await expect(approval).toBeVisible({ timeout: 15_000 });
      expect(await counterLines(counterPath, "assign")).toBe(0);
      await approval.getByTestId("component-action-approve").click();
      await expect(appPage.locator("[data-sonner-toast]").filter({ hasText: "Done" })).toBeVisible({
        timeout: 30_000,
      });
      await expect(approval).toBeHidden();
      expect(await counterLines(counterPath, "assign")).toBe(1);

      const message = "Investigate and fix ENG-142: Fix login redirect";
      await card.getByRole("button", { name: "Ask agent to fix" }).click();
      const confirm = appPage.getByRole("dialog", { name: "Send this message?" });
      await expect(confirm.getByTestId("send-to-session-message")).toHaveText(message);
      await confirm.getByRole("button", { name: "Cancel" }).click();
      await expect(confirm).toBeHidden();
      await expect(
        window.getByTestId("user-message-bubble").filter({ hasText: message })
      ).toHaveCount(0);

      await card.getByRole("button", { name: "Ask agent to fix" }).click();
      await expect(confirm.getByTestId("send-to-session-message")).toHaveText(message);
      await confirm.getByTestId("send-to-session-confirm").click();
      await expect(confirm).toBeHidden({ timeout: 15_000 });
      await expect(window.getByText("I will check the login redirect.")).toBeVisible({
        timeout: 30_000,
      });
      const sent = window
        .locator('[data-testid="user-message-bubble"]')
        .filter({ hasText: message });
      await expect(sent).toHaveCount(1);
      await expect(window.getByTestId("component-message-via")).toHaveText(/via\s*Fixture issue/);
    } finally {
      await rm(root, { recursive: true, force: true });
    }
  });
});

// E2E-004 (US-008, US-008.EC-1). Invariant: a visible live card shows the extension's frames
// while they advance; when its handler misses three acknowledgement budgets, the card shows
// "Live updates paused" over its persisted snapshot. Owner: session live-component browser
// flow; canonical suite: this file. A separate test, so the live fixture gets its own runtime.
test("a live card advances, then pauses over its snapshot when the circuit breaks", async ({
  appPage,
  runtime,
}) => {
  test.setTimeout(600_000);
  requireLaunchPaths(runtime);
  const root = await mkdtemp(path.join(os.tmpdir(), "compozy-transcript-live-"));
  try {
    await installFixtureExtension(runtime, root, liveFixtureSource);
    const { window, ui } = await openFixtureSession(appPage, runtime);

    await ui.composerTextarea.fill("watch the fixture run");
    await ui.composerTextarea.press("Enter");
    await expect(window.getByText("Run started.")).toBeVisible({ timeout: 30_000 });
    const card = window
      .getByTestId("component-block-row")
      .filter({ has: appPage.getByRole("heading", { name: "Fixture run 42" }) });
    await expect(card).toBeVisible({ timeout: 30_000 });

    // The snapshot reads 0/10. Only pushed live frames reach 5/10.
    await expect(card.getByText("Live", { exact: true })).toBeVisible({ timeout: 30_000 });
    await expect(card.getByText("5/10 jobs")).toBeVisible({ timeout: 30_000 });
    const pause = card.getByRole("button", { name: "Pause updates" });
    await expect(pause).toBeVisible();

    // Each click starts one handler event that misses the 3 s budget. A click during an
    // open flight is refused as busy, so the loop clicks again until the third miss.
    const paused = card.getByText("Live updates paused");
    await expect(async () => {
      if (!(await paused.isVisible())) {
        await pause.click({ timeout: 2_000 });
        await expect(paused).toBeVisible({ timeout: 4_000 });
      }
    }).toPass({ timeout: 60_000 });

    await expect(card.getByText("0/10 jobs")).toBeVisible();
    await expect(card.getByText("5/10 jobs")).toHaveCount(0);
    await expect(pause).toHaveCount(0);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});
