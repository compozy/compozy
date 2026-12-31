// Suite: Usage in the OS shell, with a provider proxy (E2E-002) and without one (E2E-004)
// Invariant: with a provider proxy, a person filters its accounts, opens one, pins it, sees the
// reset windows and hides the names, and the direct sign-ins return when the proxy is off. Without
// a provider proxy, a person reads what is left in the menu bar, opens a
// sign-in, refreshes it, opens the Usage window, allows credential access, tries a failed reading
// again, turns one provider off, and turns Usage off.
// Boundary IN: a real daemon and browser. Codex usage comes from the fake `codex` app-server on
// PATH (internal/providerusage/testdata/codex: Session 23% used, Weekly 72% used, 120 credits),
// with reset times that are still to come.
// The proxy is a local HTTP server with invented accounts (fixtures/provider-proxy-server.ts).
// Antigravity needs only a fake `agy` on PATH and a system keyring that refuses the connection.
// Nothing in the browser is mocked.
// Boundary OUT: CLI parity, owned by internal/cli/client_provider_models_test.go and
// internal/api/testutil/model_catalog_parity_test.go.
import { execFile } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

import type { Locator, Page } from "@playwright/test";

import { appWindow } from "../fixtures/os-navigation";
import {
  startProviderProxyServer,
  type ProviderProxyTestAccount,
} from "../fixtures/provider-proxy-server";
import type { BrowserRuntime } from "../fixtures/runtime";
import { requestBrowserRuntimeOperatorJSON } from "../fixtures/scenario-contracts";
import { expect, test } from "../fixtures/test";
import { ensureProjectWorkspace } from "../fixtures/workspace";

const execFileAsync = promisify(execFile);

const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..", "..", "..");
const FAKE_CODEX = path.join(REPO_ROOT, "internal/providerusage/testdata/codex");

const HOUR = 3_600_000;

/** The reset is 72 hours after the start of the file, and the tests take minutes. */
const CODEX_TRAY_NAME = /^Usage, Codex, Weekly 28% left, resets in (?:2d 23h|3d)$/;

/** The fake `codex` with its two fixed reset times moved to 3 hours and 3 days from now. */
function codexWithLiveResets(now: number): string {
  let source = readFileSync(FAKE_CODEX, "utf8");
  for (const [minutes, offset] of [
    [300, 3 * HOUR],
    [10_080, 72 * HOUR],
  ] as const) {
    const fixed = new RegExp(`('windowDurationMins': ${minutes}, 'resetsAt': )\\d+`);
    if (!fixed.test(source)) throw new Error(`the fake codex has no ${minutes}-minute window`);
    source = source.replace(fixed, `$1${Math.floor((now + offset) / 1000)}`);
  }
  return source;
}

/** A PATH entry holding the fake `codex`, and a file-store Codex home it reads. */
function codexFixture(): { binDir: string; codexHome: string } {
  const root = mkdtempSync(path.join(os.tmpdir(), "compozy-e2e-provider-usage-"));
  const binDir = path.join(root, "bin");
  const codexHome = path.join(root, "codex-home");
  mkdirSync(binDir, { recursive: true });
  mkdirSync(codexHome, { recursive: true });
  writeFileSync(path.join(binDir, "codex"), codexWithLiveResets(Date.now()), { mode: 0o755 });
  writeFileSync(
    path.join(codexHome, "auth.json"),
    JSON.stringify({ tokens: { access_token: "e2e-codex-fixture", account_id: "acct_e2e" } })
  );
  return { binDir, codexHome };
}

/** A PATH entry holding a fake `agy`, and a system keyring address that refuses connections. */
function agyFixture(): { binDir: string; keyringAddress: string } {
  const root = mkdtempSync(path.join(os.tmpdir(), "compozy-e2e-provider-usage-agy-"));
  const binDir = path.join(root, "bin");
  mkdirSync(binDir, { recursive: true });
  // The usage reader needs the CLI to be installed; it never runs it.
  writeFileSync(path.join(binDir, "agy"), "#!/bin/sh\nexit 0\n", { mode: 0o755 });
  // A regular file, not a missing one: a missing socket reads as "signed out", not as a failure.
  const socket = path.join(root, "keyring");
  writeFileSync(socket, "");
  return { binDir, keyringAddress: `unix:path=${socket}` };
}

const codex = codexFixture();
const agy = agyFixture();

const codexEnv = {
  ...process.env,
  PATH: [codex.binDir, process.env.PATH ?? ""].join(path.delimiter),
  CODEX_HOME: codex.codexHome,
};

test.use({ runtimeOptions: { env: codexEnv } });

function usageControl(page: Page) {
  return page.locator('[data-slot="os-menubar-usage"] button');
}

function usagePopover(page: Page) {
  return page.getByTestId("os-usage-popover");
}

/** One sign-in of the popover or the window. The first button of a row with numbers opens it. */
function usageRow(surface: Locator, provider: string) {
  const row = surface.locator(`[data-slot="provider-usage-row"][data-provider="${provider}"]`);
  return {
    row,
    trigger: row.getByRole("button").first(),
    detail: row.locator('[data-slot="provider-usage-detail"]'),
  };
}

/** Changes the theme as another tab does, so an open popover stays open. */
async function setTheme(page: Page, theme: "dark" | "light") {
  await page.evaluate(newValue => {
    const key = "compozy.theme";
    window.localStorage.setItem(key, newValue);
    window.dispatchEvent(
      new StorageEvent("storage", { key, newValue, storageArea: window.localStorage })
    );
  }, theme);
  await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
}

/** Hides or shows the account names as another tab does, so what is open stays open. */
async function setNamesHidden(page: Page, namesHidden: boolean) {
  await page.evaluate(async hidden => {
    const response = await fetch("/api/provider-usage?profile=default");
    if (!response.ok) throw new Error(`the usage read failed with ${response.status}`);
    const { profile_id: profile } = (await response.json()) as { profile_id?: string };
    if (!profile) throw new Error("the usage read has no profile ID");
    const key = "compozy:provider-usage:preferences:v1";
    const saved = JSON.parse(window.localStorage.getItem(key) ?? "null") ?? { version: 0 };
    const byProfile = saved.context?.byProfile ?? {};
    const newValue = JSON.stringify({
      ...saved,
      context: {
        byProfile: { ...byProfile, [profile]: { ...byProfile[profile], namesHidden: hidden } },
      },
    });
    window.localStorage.setItem(key, newValue);
    window.dispatchEvent(
      new StorageEvent("storage", { key, newValue, storageArea: window.localStorage })
    );
  }, namesHidden);
}

function notices(page: Page) {
  return page.locator("[data-sonner-toast]");
}

/** Whether the page has an address of the fixtures. A failure reports this answer, not the text. */
async function showsFixtureAddress(page: Page): Promise<boolean> {
  return (await page.getByText(/@(?:example\.test|studio\.example)/).count()) > 0;
}

/**
 * Screenshots of a surface in both themes, narrow and wide, without account addresses or passing
 * notices. CI uploads every `provider-usage-*.png` of this suite. The numbers are fixtures.
 */
async function captureSurface(page: Page, surface: Locator, name: string) {
  const initial = page.viewportSize() ?? { width: 1280, height: 720 };
  await setNamesHidden(page, true);
  for (const width of [390, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    for (const theme of ["light", "dark"] as const) {
      await setTheme(page, theme);
      await expect(surface).toBeVisible();
      await page.evaluate(() => document.fonts.ready);
      await expect
        .poll(() => showsFixtureAddress(page), { message: "an account address is on the page" })
        .toBe(false);
      // A notice leaves after 10 seconds.
      await expect(notices(page)).toHaveCount(0, { timeout: 15_000 });
      await page.screenshot({
        animations: "disabled",
        path: test.info().outputPath(`provider-usage-${name}-${width}-${theme}.png`),
      });
    }
  }
  await page.setViewportSize(initial);
  await setNamesHidden(page, false);
}

async function openShell(page: Page, runtime: BrowserRuntime) {
  await ensureProjectWorkspace(page, runtime);
  await expect(usageControl(page)).toBeVisible({ timeout: 30_000 });
}

async function runCLI(runtime: BrowserRuntime, args: string[]) {
  if (!runtime.paths) throw new Error(`CLI ${args.join(" ")} needs launch-mode runtime paths`);
  // An agent session's identity variables would make the CLI act as that agent.
  const ambient = Object.fromEntries(
    Object.entries(process.env).filter(([name]) => !/^COMPOZY_(SESSION|AGENT)/.test(name))
  );
  return await execFileAsync(runtime.paths.cliShim, args, {
    env: {
      ...ambient,
      COMPOZY_E2E_CLI_BIN: runtime.paths.cliShim,
      COMPOZY_HOME: runtime.paths.homeDir,
      HOME: runtime.paths.operatorHomeDir,
    },
  });
}

/** Two of these three accounts that can work do so now; the last one lost its sign-in. */
function proxyAccounts(now: number): ProviderProxyTestAccount[] {
  const iso = (offset: number) => new Date(now + offset).toISOString();
  const seconds = (offset: number) => Math.floor((now + offset) / 1000);
  const claudeUsage = (session: number, weekly: number) => ({
    five_hour: { utilization: session, resets_at: iso(2 * HOUR) },
    seven_day: { utilization: weekly, resets_at: iso(72 * HOUR) },
  });
  const codexUsage = {
    plan_type: "pro",
    rate_limit: {
      primary_window: {
        used_percent: 12,
        limit_window_seconds: 18_000,
        reset_at: seconds(3 * HOUR),
      },
      secondary_window: {
        used_percent: 45,
        limit_window_seconds: 604_800,
        reset_at: seconds(96 * HOUR),
      },
    },
  };
  return [
    {
      provider: "claude",
      email: "mira@studio.example",
      plan: "max_20x",
      usage: claudeUsage(34, 61),
    },
    {
      provider: "claude",
      email: "theo@studio.example",
      plan: "pro",
      waitsUntil: new Date(now + 2 * HOUR),
      usage: claudeUsage(100, 48),
    },
    { provider: "codex", email: "ravi@studio.example", plan: "pro", usage: codexUsage },
    {
      provider: "codex",
      email: "june@studio.example",
      plan: "plus",
      requiresSignIn: true,
      usage: codexUsage,
    },
  ];
}

/** The row of one account, by the name on screen. */
function accountRow(surface: Locator, name: string) {
  return surface.locator('[data-slot="provider-usage-row"]').filter({ hasText: name });
}

test("filters, opens, pins and hides the accounts of the proxy, then returns to direct sign-ins (E2E-002)", async ({
  appPage,
  runtime,
}) => {
  const proxy = await startProviderProxyServer(proxyAccounts(Date.now()));
  try {
    await openShell(appPage, runtime);
    const control = usageControl(appPage);
    const popover = usagePopover(appPage);
    const usageWindow = appWindow(appPage, "usage");
    const mira = accountRow(popover, "mira@studio.example");
    const theo = accountRow(popover, "theo@studio.example");
    const ravi = accountRow(popover, "ravi@studio.example");
    const june = accountRow(popover, "june@studio.example");
    await expect(control).toHaveAccessibleName(CODEX_TRAY_NAME);

    await test.step("counts the accounts of a new proxy without a reload", async () => {
      await requestBrowserRuntimeOperatorJSON(runtime, "/api/provider-proxy", {
        method: "PUT",
        body: JSON.stringify({
          base_url: proxy.baseURL,
          client_key: proxy.clientKey,
          management_key: proxy.managementKey,
        }),
      });
      await expect(control).toHaveAccessibleName("Usage, 2 of 3 accounts available", {
        timeout: 30_000,
      });
      await expect(control).toContainText("2/3");
    });

    await test.step("shows each account under its provider", async () => {
      await control.click();
      await expect(popover.getByRole("region", { name: "Claude Code", exact: true })).toContainText(
        "1 of 2 available"
      );
      // An account that lost its sign-in does not count.
      await expect(popover.getByRole("region", { name: "Codex", exact: true })).toContainText(
        "1 of 1 available"
      );
      // The reset is 72 hours after the start. The clock of the page can be one tick behind.
      await expect(mira.getByRole("button").first()).toHaveAccessibleName(
        /^mira@studio\.example, Claude Code, Max 20x, Weekly 39% left, resets in (?:2d 23h|3d)$/
      );
      await expect(theo).toContainText(/Back in /);
      await expect(june).toContainText("Sign in again in the proxy");
      await expect(accountRow(popover, "fixture@example.test")).toHaveCount(0);
      await expect(popover.getByRole("link", { name: "Open proxy" })).toHaveAttribute(
        "href",
        `${proxy.baseURL}/management.html`
      );
      await captureSurface(appPage, popover, "proxy-popover");
    });

    await test.step("filters by provider and by name", async () => {
      await popover.getByRole("tab", { name: /Codex/ }).click();
      await expect(ravi).toBeVisible();
      await expect(mira).toHaveCount(0);
      await popover.getByRole("tab", { name: /All/ }).click();
      await popover.getByRole("button", { name: "Search accounts" }).click();
      await popover.getByRole("textbox", { name: "Search accounts" }).fill("theo");
      await expect(theo).toBeVisible();
      await expect(mira).toHaveCount(0);
      await expect(ravi).toHaveCount(0);
      await popover.getByRole("button", { name: "Close search" }).click();
      await expect(mira).toBeVisible();
    });

    await test.step("opens an account and pins it to the menu bar", async () => {
      await mira.getByRole("button").first().click();
      const detail = mira.locator('[data-slot="provider-usage-detail"]');
      await expect(detail.getByRole("progressbar", { name: "5 hours" })).toHaveAttribute(
        "aria-valuetext",
        "66% left"
      );
      await expect(detail.getByRole("progressbar", { name: "Weekly" })).toHaveAttribute(
        "aria-valuetext",
        "39% left"
      );
      await detail.getByRole("button", { name: "Pin to menu bar" }).click();
      await expect(detail.getByRole("button", { name: "Unpin" })).toBeVisible();
      await expect(control).toHaveAccessibleName(
        /^Usage, mira@studio\.example, Weekly 39% left, resets in (?:2d 23h|3d)$/
      );
      await captureSurface(appPage, popover, "proxy-account-open");
    });

    await test.step("shows the reset windows of every account", async () => {
      await popover.getByRole("button", { name: "Show reset windows" }).click();
      const windows = popover.getByRole("list", { name: "Reset windows" });
      for (const name of ["mira", "theo", "ravi", "june"]) {
        await expect(
          windows.getByRole("button", { name: `${name}@studio.example`, exact: true })
        ).toBeVisible();
      }
      await captureSurface(appPage, popover, "proxy-reset-windows");
      await popover.getByRole("button", { name: "Show accounts" }).click();
      await expect(mira).toBeVisible();
    });

    await test.step("hides the names in the window and in the menu bar", async () => {
      await popover.getByRole("button", { name: "Open Usage" }).click();
      await expect(accountRow(usageWindow, "mira@studio.example")).toBeVisible();
      await usageWindow.getByRole("button", { name: "Usage options" }).click();
      // The menu opens outside the window.
      const hideNames = appPage.getByRole("menuitemcheckbox", { name: "Hide account names" });
      await hideNames.click();
      await expect(usageWindow).not.toContainText("@studio.example");
      await expect(accountRow(usageWindow, "Claude Code 1")).toBeVisible();
      await expect(control).toHaveAccessibleName(
        /^Usage, Claude Code 1, Weekly 39% left, resets in (?:2d 23h|3d)$/
      );
      await hideNames.click();
      await expect(accountRow(usageWindow, "mira@studio.example")).toBeVisible();
      await appPage.keyboard.press("Escape");
      await expect(hideNames).toBeHidden();
      await captureSurface(appPage, usageWindow, "proxy-window");
    });

    await test.step("returns to the direct sign-ins when the proxy is off", async () => {
      await requestBrowserRuntimeOperatorJSON(runtime, "/api/provider-proxy", { method: "DELETE" });
      await expect(accountRow(usageWindow, "fixture@example.test")).toBeVisible({
        timeout: 30_000,
      });
      await expect(usageWindow).not.toContainText("@studio.example");
      await expect(usageWindow.getByRole("link", { name: "Open proxy" })).toHaveCount(0);
      // The pinned account is gone, so the item shows the lowest limit again.
      await expect(control).toHaveAccessibleName(CODEX_TRAY_NAME);
    });
  } finally {
    await proxy.close();
  }
});

test("reads the menu bar, opens and refreshes a sign-in, and opens the Usage window (E2E-004)", async ({
  appPage,
  runtime,
}) => {
  await openShell(appPage, runtime);
  const control = usageControl(appPage);
  const popover = usagePopover(appPage);

  await test.step("reads what is left of Codex right before the bell", async () => {
    const tray = appPage.locator('[data-slot="os-menubar-tray"] [data-slot^="os-menubar-"]');
    const slots = await tray.evaluateAll(nodes =>
      nodes.map(node => node.getAttribute("data-slot"))
    );
    // The pager and All desktops lead the tray; the usage item sits right before the bell.
    expect(slots.indexOf("os-menubar-desktops")).toBeLessThan(slots.indexOf("os-menubar-usage"));
    expect(slots.indexOf("os-menubar-usage")).toBe(slots.indexOf("os-menubar-bell") - 1);

    await expect(control).toHaveAccessibleName(CODEX_TRAY_NAME);
    await control.hover();
    await expect(appPage.getByText("Lowest limit of each provider")).toBeVisible();
  });

  await test.step("opens Codex, refreshes, and returns focus on Esc", async () => {
    await control.click();
    await expect(popover).toBeVisible();
    await expect(control).toHaveAttribute("aria-expanded", "true");
    const { trigger, detail } = usageRow(popover, "codex");
    await expect(trigger).toHaveAccessibleName(/^fixture@example\.test, Codex, .*Weekly 28% left/);
    await trigger.click();
    await expect(detail.getByRole("progressbar", { name: "5 hours" })).toBeVisible();
    await expect(detail.getByRole("progressbar", { name: "Weekly" })).toBeVisible();
    await expect(detail).toContainText("77%");
    await expect(detail).toContainText("120 credits left");
    await captureSurface(appPage, popover, "popover");

    const refresh = popover.locator("header").getByRole("button", { name: "Refresh", exact: true });
    await refresh.click();
    await expect(refresh).toBeEnabled();
    await expect(detail.getByRole("progressbar", { name: "Weekly" })).toBeVisible();
    // The other providers have no sign-in here, and an explicit refresh says so.
    const notice = notices(appPage).filter({ hasText: /still needs? attention/ });
    await expect(notice).toBeVisible({ timeout: 30_000 });

    // Leave the Refresh button, so Esc closes the popover and not its tooltip.
    await trigger.hover();
    await appPage.keyboard.press("Escape");
    await expect(popover).toBeHidden();
    await expect(control).toBeFocused();

    // Only now: a press outside the popover closes it.
    await notice.getByRole("button", { name: "Close toast" }).click();
    await expect(notices(appPage)).toHaveCount(0);
  });

  await test.step("opens the Usage window with Codex closed until it is opened", async () => {
    await control.click();
    await popover.getByRole("button", { name: "Open Usage" }).click();

    await expect(popover).toBeHidden();
    const usageWindow = appWindow(appPage, "usage");
    await expect(usageWindow).toBeVisible();
    await expect(usageWindow.getByRole("region", { name: "Usage" })).toBeVisible();
    const { trigger } = usageRow(usageWindow, "codex");
    await expect(trigger).toHaveAttribute("aria-expanded", "false");
    await expect(usageWindow).not.toContainText("120 credits");
    await trigger.click();
    await expect(trigger).toHaveAttribute("aria-expanded", "true");
    await expect(usageWindow).toContainText("120 credits left");
    await captureSurface(appPage, usageWindow, "window");
  });
});

test.describe("credential access", () => {
  // Elsewhere the reader would open the real Keychain or Credential Manager of the machine.
  test.skip(process.platform !== "linux", "needs a system keyring that the test can replace");
  test.use({
    runtimeOptions: {
      env: {
        ...codexEnv,
        PATH: [agy.binDir, codexEnv.PATH].join(path.delimiter),
        DBUS_SESSION_BUS_ADDRESS: agy.keyringAddress,
      },
    },
  });

  test("allows credential access, then tries the failed reading again (E2E-004)", async ({
    appPage,
    runtime,
  }) => {
    await openShell(appPage, runtime);
    await usageControl(appPage).click();
    const { row } = usageRow(usagePopover(appPage), "agy");
    await expect(row).toContainText("Needs credential access");
    await captureSurface(appPage, row, "needs-access");

    await row.getByRole("button", { name: /^Allow, / }).click();
    const reason = "Antigravity cannot read the system keyring.";
    await expect(row).toContainText(reason, { timeout: 30_000 });
    await expect(row).toHaveAttribute("data-status", "error");
    await captureSurface(appPage, row, "failed");

    const tryAgain = row.getByRole("button", { name: /^Try again, / });
    const answered = appPage.waitForResponse(
      response =>
        response.request().method() === "POST" && response.url().includes("/api/provider-usage")
    );
    await tryAgain.click();
    expect((await answered).ok()).toBe(true);
    await expect(row).toContainText(reason);
    await expect(tryAgain).toBeEnabled();
    // The failed sign-in leaves the others as they were.
    await expect(usageControl(appPage)).toHaveAccessibleName(CODEX_TRAY_NAME);
  });
});

test("drops the control when provider usage is turned off (E2E-004)", async ({
  appPage,
  runtime,
}) => {
  await openShell(appPage, runtime);

  // The daemon applies the section live even with unrelated restart-required
  // edits (the onboarding provider save) already on disk.
  const set = await runCLI(runtime, [
    "config",
    "set",
    "provider_usage.enabled",
    "false",
    "-o",
    "json",
  ]);
  expect(JSON.parse(set.stdout)).toMatchObject({ lifecycle: "live", applied: true });
  await expect
    .poll(
      async () =>
        (await runtime.requestJSON<{ enabled: boolean }>("/api/provider-usage?profile=default"))
          .enabled,
      { timeout: 30_000 }
    )
    .toBe(false);

  await expect(appPage.locator('[data-slot="os-menubar-usage"]')).toHaveCount(0, {
    timeout: 30_000,
  });
});

test("turns Codex off from Settings and its row leaves the popover (E2E-004)", async ({
  appPage,
  runtime,
}, testInfo) => {
  await openShell(appPage, runtime);
  await usageControl(appPage).click();
  await expect(usageRow(usagePopover(appPage), "codex").row).toBeVisible();
  await usagePopover(appPage).getByRole("button", { name: "Usage options" }).click();
  // The menu opens outside the popover.
  await appPage.getByRole("menuitem", { name: "Usage settings" }).click();

  const settings = appWindow(appPage, "settings");
  await expect(settings).toBeVisible();
  const privacy = settings.getByTestId("settings-provider-usage-privacy");
  await privacy.screenshot({ path: testInfo.outputPath("antigravity-credential-access.png") });
  const codexSwitch = settings.getByTestId("settings-provider-usage-provider-codex");
  await expect(codexSwitch).toBeChecked();
  await codexSwitch.click();
  await settings.getByTestId("settings-page-provider-usage-save").click();
  await expect(settings.getByTestId("settings-page-provider-usage-save-message")).toContainText(
    /applied/i
  );

  // Every other builtin provider is still a target (unsupported or signed
  // out), so the control stays; Codex is gone from it.
  await usageControl(appPage).click();
  await expect(usagePopover(appPage)).toBeVisible();
  await expect(usageRow(usagePopover(appPage), "codex").row).toHaveCount(0, { timeout: 30_000 });
});
