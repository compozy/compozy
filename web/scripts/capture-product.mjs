// The demo-seed workflow supplies a fresh, synthetic home and its session catalog.
import { execFileSync } from "node:child_process";
import { mkdir, readFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { chromium, expect } from "@playwright/test";

const [, , catalog, output] = process.argv;
const { sessions } = JSON.parse(await readFile(catalog, "utf8"));
const origin = "http://127.0.0.1:47931";
// Exercise the terminal's DOM renderer on the GPU-less Actions runner.
const browser = await chromium.launch({ args: ["--disable-webgl"] });
const context = await browser.newContext({
  locale: "en-US",
  colorScheme: "dark",
  viewport: { width: 1600, height: 1000 },
  deviceScaleFactor: 1.5,
});
const page = await context.newPage();
page.setDefaultTimeout(12000);
const failures = [];

function shown(app) {
  return page.locator(`[data-slot="os-window-surface"][data-app="${app}"][data-shown]`);
}

async function visit(path, app) {
  await page.goto(new URL(path, origin).href, { waitUntil: "domcontentloaded" });
  await shown(app).first().waitFor();
  return shown(app).first();
}

function sessionByName(name) {
  // Multiple projects have a triager. Only the platform instance owns the pending proposals.
  const mainSession = {
    "Release Watch": "sess_northstar_release_watch_main",
    "Issue Triager": "sess_northstar_issue_triager_main",
  }[name];
  const record = sessions.find(row => (mainSession ? row.id === mainSession : row.name === name));
  if (!record) throw new Error(`Northstar session missing from the catalog: ${name}`);
  return record;
}

async function session(name) {
  const record = sessionByName(name);
  const win = await visit(
    `/agents/${encodeURIComponent(record.agent_name)}/sessions/${record.id}`,
    "session"
  );
  await win.getByTestId("session-actions-trigger").waitFor();
  return win;
}

const projectPicker = page.locator('[data-slot="os-menubar-workspace"]');
async function project(name, target = page) {
  const picker = target.locator('[data-slot="os-menubar-workspace"]');
  await target.getByTestId("os-desktop").waitFor();
  if ((await picker.innerText()).includes(name)) return;
  await picker.click();
  await target
    .locator('[data-testid^="os-workspace-option-"]')
    .filter({ hasText: name })
    .first()
    .click();
  await expect(picker).toContainText(name);
}

async function frame(folder, name, height = 1000, target = page, customViewport = false) {
  if (!customViewport) await target.setViewportSize({ width: 1600, height });
  await target.mouse.move(0, 0);
  await target.evaluate(async () => {
    await document.fonts.ready;
    await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
  });
  await mkdir(join(output, folder), { recursive: true });
  await target.screenshot({
    path: join(output, folder, `${name}.jpg`),
    quality: 92,
    animations: "disabled",
    caret: "hide",
    // The mock provider repeats notifications during recording. Keep the underlying app intact.
    style: folder === "qa" ? "" : "[data-sonner-toaster] { visibility: hidden !important }",
  });
}

async function capture(name, readme) {
  await frame("landing", name);
  if (readme) await frame("readme", readme, 1080);
}

async function scene(name, run) {
  try {
    await run();
  } catch (error) {
    failures.push(error);
    console.error(`${name}: ${error.message}`);
    await frame("review", name);
  }
}

const cutover = "Cut settlement reads over to ledger v2";
const clarify = "Pick the Pix QR layout for small screens";
const investigation = "Investigate the rc-2026.11.3 settlement-replay failure";

async function sessionsAndBoard() {
  await scene("hero", async () => {
    const win = await session("Release Watch");
    const digest = win.getByRole("region", { name: "While you were away" });
    // The transcript follows new messages until a reader gesture takes control (ADR-007).
    const transcript = win.getByTestId("chat-view");
    await digest.waitFor();
    await transcript.hover();
    await page.mouse.wheel(0, -120);
    await expect
      .poll(() =>
        transcript.evaluate(view => view.scrollHeight - view.scrollTop - view.clientHeight)
      )
      .toBeGreaterThan(40);
    const revealDigest = async () => {
      await digest.evaluate(element => element.scrollIntoView({ block: "start" }));
      await expect(digest).toBeInViewport({ ratio: 0.99 });
    };
    await revealDigest();
    await capture("s-hero-away", "hero");
    await win.getByTestId("session-actions-trigger").click();
    await page.getByTestId("session-companion-toggle").click();
    await win.getByTestId("always-on-companion-panel").waitFor();
    await page.setViewportSize({ width: 1600, height: 1000 });
    await revealDigest();
    await capture("s-reports");
  });
  await scene("proposals", async () => {
    const win = await session("Issue Triager");
    if (!(await win.getByTestId("always-on-companion-panel").isVisible())) {
      await win.getByTestId("session-actions-trigger").click();
      await page.getByTestId("session-companion-toggle").click();
    }
    await win.getByTestId("companion-action-proposals").scrollIntoViewIfNeeded();
    await capture("s-proposal");
  });
  await scene("session", async () => {
    const win = await session(investigation);
    await win.getByTestId("composer-context-button").waitFor();
    await capture("s-session");
    await projectPicker.click();
    await page.locator('[data-testid^="os-workspace-option-"]').first().waitFor();
    await capture("s-workspaces");
    await page.keyboard.press("Escape");
    await page.getByTestId("os-menubar-profile").click();
    await page.getByTestId("profile-switcher-all").waitFor();
    await capture("s-profiles");
    await page.keyboard.press("Escape");
  });
  await scene("subagents", async () => {
    const win = await session(cutover);
    await win.getByTestId("composer-subagents-button").click();
    await page
      .getByRole("button", { name: /^Open Draft the read cutover flag/i })
      .first()
      .waitFor();
    await capture("s-subagents", "handoff");
  });
  await scene("files", async () => {
    const win = await session("Cap settlement retries per partner window");
    await win.getByTestId("session-actions-trigger").click();
    await page.getByTestId("session-review-toggle").click();
    await win.getByTestId("changes-file-header").first().waitFor();
    await capture("s-files");
  });
  await scene("board", async () => {
    const win = await session(clarify);
    const view = win.getByRole("group", { name: "View", exact: true });
    await view.getByRole("button", { name: "Kanban" }).click();
    const board = win.getByTestId("sessions-board");
    await board.locator('[data-testid^="session-board-card-select-"]').first().waitFor();
    await win.getByTestId("sessions-board-view-options-trigger").click();
    const none = page.getByTestId("sessions-board-group-by-none");
    await none.click();
    await page.keyboard.press("Escape");
    await board.getByText(clarify, { exact: true }).first().waitFor();
    await capture("board", "board");
    await board.getByText(clarify, { exact: true }).first().click();
    await win.getByTestId("clarification-dock-question").first().waitFor();
    await capture("s-clarify");
  });
}

async function appWindows() {
  await scene("agents", async () => {
    const win = await visit("/agents", "agents");
    await win.locator('[data-testid^="agent-card-"]').first().waitFor();
    await capture("s-agents", "always-on");
  });
  await scene("heartbeat", async () => {
    await project("payments-platform");
    const win = await visit("/agents/issue-triager/check-ins", "agents");
    await win.getByRole("heading", { name: "Heartbeat" }).first().waitFor();
    await capture("s-heartbeat");
  });
  await scene("automation", async () => {
    await project("launch-hq");
    const win = await visit("/automations/jobs/job_northstar_launch_briefing", "automations");
    await win.getByText("Weekday launch briefing", { exact: true }).first().waitFor();
    await capture("s-automations", "automations");
  });
  await scene("loop", async () => {
    await project("launch-hq");
    const win = await visit("/loops/launch-readiness/editor", "loops");
    await win.getByTestId("loop-editor-node").first().waitFor();
    await win
      .getByText(/^Checking/)
      .first()
      .waitFor({ state: "hidden" });
    await capture("s-dag");
    const compact = await browser.newPage({
      viewport: { width: 1500, height: 850 },
      deviceScaleFactor: 1.6,
      locale: "en-US",
      colorScheme: "dark",
    });
    try {
      await compact.goto(origin);
      await project("launch-hq", compact);
      await compact.goto(origin + "/loops/launch-readiness/editor");
      await compact.getByTestId("loop-editor-node").first().waitFor();
      await compact
        .getByText(/^Checking/)
        .first()
        .waitFor({ state: "hidden" });
      await frame("readme", "loops", 850, compact, true);
    } finally {
      await compact.close();
    }
  });
  await scene("marketplace", async () => {
    // A full catalog refresh can outlast one turn of the mock. Record the sessions first.
    const home = dirname(catalog);
    execFileSync("bin/compozy", ["marketplace", "refresh"], {
      env: { HOME: home, PATH: process.env.PATH, COMPOZY_HOME: join(home, ".compozy") },
      stdio: "inherit",
    });
    const win = await visit("/marketplace", "marketplace");
    await win.getByTestId("marketplace-sections").waitFor();
    await expect(win.getByTestId("marketplace-refresh")).toBeEnabled();
    await win.getByTestId("marketplace-stale").waitFor({ state: "hidden" });
    await capture("s-market", "marketplace");
    const large = await browser.newPage({
      viewport: { width: 1600, height: 1000 },
      deviceScaleFactor: 2,
      locale: "en-US",
      colorScheme: "dark",
    });
    try {
      await large.goto(origin + "/marketplace");
      await large.getByTestId("marketplace-sections").waitFor();
      await expect(large.getByTestId("marketplace-refresh")).toBeEnabled();
      await large.getByTestId("marketplace-stale").waitFor({ state: "hidden" });
      await frame("marketplace", "app-marketplace", 1000, large);
    } finally {
      await large.close();
    }
  });
}

async function terminalSplit() {
  await project("checkout-web");
  const win = await session(clarify);
  const active = page.getByTestId("os-tab-bar").locator('[role="tab"][aria-selected="true"]');
  const sessionsTab = await active.getAttribute("data-testid");
  await page.locator('[data-slot="os-dock-item"][data-app="terminal"]:visible').click();
  const terminal = shown("terminal");
  const grid = terminal.locator('[role="log"]:visible').last();
  await expect(grid).toHaveAttribute("data-readonly", "false");
  await grid.click();
  await page.keyboard.type("bun evidence/replay-pix.mjs");
  await page.keyboard.press("Enter");
  await expect(grid).toContainText("Residual drift");
  await expect(grid).toHaveCSS("opacity", "1");
  await capture("s-terminal");
  const terminalTab = await active.getAttribute("data-testid");
  await page.getByTestId(sessionsTab).click({ button: "right" });
  await page.getByTestId(`os-tab-split-with-menu-${sessionsTab.slice("os-tab-".length)}`).click();
  await page.getByTestId(`os-tab-split-with-${terminalTab.slice("os-tab-".length)}`).click();
  await win.waitFor();
  await terminal.waitFor();
  await expect(grid).toContainText("Residual drift");
  await expect(grid).toHaveCSS("opacity", "1");
  await capture("s-desktops");
}

// The shell review uses the same viewport limits as the language journey.
// These frames include live notifications and are never copied to public pages.
async function shellReview() {
  const slot = name => page.locator(`[data-slot="${name}"]:visible`);
  const test = id => page.getByTestId(id);
  await projectPicker.click();
  await page.getByTestId("os-destination-all-projects").click();
  await expect(projectPicker).toContainText("All projects");
  await visit("/settings/appearance", "settings");
  for (const theme of ["dark", "light"]) {
    await test(`os-appearance-theme-${theme}`).click();
    await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
    for (const viewport of [
      { width: 2560, height: 1440 },
      { width: 320, height: 800 },
    ]) {
      const suffix = `${theme}-${viewport.width}`;
      const shot = name => frame("qa", `${name}-${suffix}`, viewport.height, page, true);
      const overlay = async (name, open, panel) => {
        await open();
        await panel.waitFor();
        await shot(name);
        await page.keyboard.press("Escape");
        await panel.waitFor({ state: "hidden" });
      };
      await page.setViewportSize(viewport);
      await shot("settings");
      await overlay(
        "about",
        async () => {
          await slot("os-menubar-logo").click();
          await test("os-menu-about").click();
        },
        test("os-about-dialog")
      );
      await overlay(
        "shortcuts",
        () => page.keyboard.press("Shift+Slash"),
        test("os-shortcuts-dialog")
      );
      await overlay(
        "desktops",
        () => slot("os-menubar-desktops").click(),
        slot("desktops-overview")
      );
      await overlay(
        "projects",
        async () => {
          await projectPicker.click();
          await page.getByRole("menuitem", { name: /^(Project|Workspace) picker/ }).click();
        },
        test("os-workspaces-overview")
      );
      await overlay("attention", () => slot("os-menubar-bell").click(), test("os-attention-bell"));
      await overlay(
        "palette",
        () => slot("os-menubar-command").click(),
        test("os-command-palette")
      );
      await overlay(
        "terminal",
        () => page.locator('[data-slot="os-dock-item"][data-app="terminal"]:visible').click(),
        test("terminal-launcher")
      );
    }
  }
}

async function automationNotices(theme) {
  await page.setViewportSize({ width: 1280, height: 800 });
  await visit("/settings/appearance", "settings");
  await page.getByTestId(`os-appearance-theme-${theme}`).click();
  await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
  await project("launch-hq");
  const win = await visit("/automations/jobs/job_northstar_launch_briefing", "automations");
  const toggle = win.getByTestId("automation-enable-switch");
  const front = page.locator('[data-sonner-toast][data-front="true"][data-mounted="true"]');
  for (const viewport of [
    { width: 1280, height: 800 },
    { width: 320, height: 800 },
    { width: 2560, height: 1440 },
  ]) {
    await page.setViewportSize(viewport);
    await expect(toggle).toBeChecked();
    await toggle.click();
    await expect(toggle).not.toBeChecked();
    await expect(front).toContainText("Turned off Weekday launch briefing.");
    await expect(front).toBeVisible();
    await expect(toggle).toBeEnabled();
    // A delayed click after the notice disappears would hide an overlap.
    const hit = await toggle.evaluate(control => {
      const box = control.getBoundingClientRect();
      return control.contains(
        document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2)
      );
    });
    expect(hit).toBe(true);
    await toggle.click();
    await expect(toggle).toBeChecked();
    await expect(front).toContainText("Turned on Weekday launch briefing.");
    await expect(front).toBeVisible();
    const name = `automation-notices-${theme}-${viewport.width}`;
    await frame("qa", name, viewport.height, page, true);
  }
}

async function sessionReview(theme) {
  const wide = { width: 2560, height: 1440 };
  const phone = { width: 320, height: 800 };
  const shot = async (name, viewport) => {
    await page.setViewportSize(viewport);
    await frame("qa", `${name}-${theme}-${viewport.width}`, viewport.height, page, true);
  };
  await page.setViewportSize(wide);
  await project("checkout-web");
  const win = await session(clarify);
  const view = win.getByRole("group", { name: "View", exact: true });
  // The board can retain a drawer from the earlier product scene.
  await view.getByRole("button", { name: "List" }).click();
  const question = win.getByTestId("clarification-dock-question").first();
  await question.waitFor();
  await win.getByTestId("session-sidebar-totals").waitFor();
  await shot("session", wide);
  await shot("session", phone);
  await win.getByTestId("session-sidebar-toggle").click();
  const sheet = page.getByRole("dialog", { name: "Sessions" });
  await sheet.getByTestId("session-sidebar-totals").waitFor();
  await shot("session-list", phone);
  await page.keyboard.press("Escape");
  await sheet.waitFor({ state: "hidden" });

  await page.setViewportSize(wide);
  await view.getByRole("button", { name: "Kanban" }).click();
  const card = win.getByTestId("sessions-board").getByText(clarify, { exact: true }).first();
  await card.waitFor();
  await shot("session-board", wide);
  await shot("session-board", phone);
  await page.setViewportSize(wide);
  await card.click();
  await question.waitFor();
}

try {
  await page.goto(origin);
  await page.getByTestId("os-desktop").waitFor();
  await sessionsAndBoard();
  await appWindows();
  await scene("terminal", terminalSplit);
  await scene("shell", shellReview);
  for (const theme of ["light", "dark"]) {
    await scene(`automation-notices-${theme}`, () => automationNotices(theme));
    await scene(`session-${theme}`, () => sessionReview(theme));
  }
} finally {
  await browser.close();
}
if (failures.length) throw new AggregateError(failures, "Some product captures need attention.");
