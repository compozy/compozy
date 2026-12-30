// Suite: Usage for direct sign-ins in the OS shell (E2E-004)
// Invariant: without a provider proxy, a person reads what is left in the menu bar, opens a
// sign-in, refreshes it, opens the Usage window, allows credential access, tries a failed reading
// again, turns one provider off, and turns Usage off.
// Boundary IN: a real daemon and browser. Codex usage comes from the fake `codex` app-server on
// PATH (internal/providerusage/testdata/codex: Session 23% used, Weekly 72% used, 120 credits).
// Antigravity needs only a fake `agy` on PATH and a system keyring that refuses the connection.
// Nothing in the browser is mocked.
// Boundary OUT: CLI parity, owned by internal/cli/client_provider_models_test.go and
// internal/api/testutil/model_catalog_parity_test.go.
import { execFile } from "node:child_process";
import { chmodSync, copyFileSync, mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

import type { Locator, Page } from "@playwright/test";

import { appWindow } from "../fixtures/os-navigation";
import type { BrowserRuntime } from "../fixtures/runtime";
import { expect, test } from "../fixtures/test";
import { ensureProjectWorkspace } from "../fixtures/workspace";

const execFileAsync = promisify(execFile);

const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..", "..", "..");
const FAKE_CODEX = path.join(REPO_ROOT, "internal/providerusage/testdata/codex");

/** A PATH entry holding the fake `codex`, and a file-store Codex home it reads. */
function codexFixture(): { binDir: string; codexHome: string } {
  const root = mkdtempSync(path.join(os.tmpdir(), "compozy-e2e-provider-usage-"));
  const binDir = path.join(root, "bin");
  const codexHome = path.join(root, "codex-home");
  mkdirSync(binDir, { recursive: true });
  mkdirSync(codexHome, { recursive: true });
  copyFileSync(FAKE_CODEX, path.join(binDir, "codex"));
  chmodSync(path.join(binDir, "codex"), 0o755);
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

/**
 * Screenshots of a surface in both themes, narrow and wide. CI uploads every
 * `provider-usage-*.png` of this suite. The account and its numbers are fixtures.
 */
async function captureSurface(page: Page, surface: Locator, name: string) {
  const initial = page.viewportSize() ?? { width: 1280, height: 720 };
  for (const width of [390, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    for (const theme of ["light", "dark"] as const) {
      await setTheme(page, theme);
      await expect(surface).toBeVisible();
      await page.evaluate(() => document.fonts.ready);
      await page.screenshot({
        animations: "disabled",
        path: test.info().outputPath(`provider-usage-${name}-${width}-${theme}.png`),
      });
    }
  }
  await page.setViewportSize(initial);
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

    await expect(control).toHaveAccessibleName("Usage, Codex, Weekly 28% left");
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

    // Leave the Refresh button, so Esc closes the popover and not its tooltip.
    await trigger.hover();
    await appPage.keyboard.press("Escape");
    await expect(popover).toBeHidden();
    await expect(control).toBeFocused();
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
    await expect(usageControl(appPage)).toHaveAccessibleName("Usage, Codex, Weekly 28% left");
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
