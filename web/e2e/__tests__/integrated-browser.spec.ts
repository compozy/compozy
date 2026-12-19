import { appWindow } from "../fixtures/os-navigation";
import { settingsOperatorSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";
import { completeOnboardingIfPrompted, ensureProjectWorkspace } from "../fixtures/workspace";

test("the Browser window opens its start screen and links to Browser settings", async ({
  appPage,
  runtime,
}) => {
  await ensureProjectWorkspace(appPage, runtime);
  await appPage.goto(runtime.url("/browser"), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(appPage);
  const browser = appWindow(appPage, "browser");
  await expect(browser).toBeVisible({ timeout: 20_000 });
  await expect(browser.getByRole("combobox", { name: "Address" })).toBeEditable();
  await expect(browser.getByRole("button", { name: "Journal" })).toBeVisible();
  await browser.getByRole("button", { name: "Browser settings" }).click();

  const settings = appWindow(appPage, "settings");
  const { shell } = settingsOperatorSelectors(settings);
  await expect(shell.sectionActive("browser")).toBeVisible({ timeout: 20_000 });
  await shell.sectionLink("general").click();
  await expect(shell.sectionActive("general")).toBeVisible();
  await shell.sectionLink("browser").click();
  await expect.poll(() => new URL(appPage.url()).pathname).toBe("/settings/browser");
  await expect(shell.sectionActive("browser")).toBeVisible();
  await expect(settings.getByText("Chromium", { exact: true })).toBeVisible();
});

test.describe("Browser start and Journal", () => {
  test("returns to the address field from the Journal", async ({ appPage, runtime }) => {
    await ensureProjectWorkspace(appPage, runtime);
    await appPage.goto(runtime.url("/browser"), { waitUntil: "domcontentloaded" });
    await completeOnboardingIfPrompted(appPage);
    const browser = appWindow(appPage, "browser");
    await browser.getByRole("button", { name: "Journal", exact: true }).click();
    const search = appPage.getByPlaceholder("Search the journal");
    await search.fill("checkout");
    await appPage.getByRole("button", { name: "Clear filters", exact: true }).first().click();
    await expect(search).toHaveValue("");
    await browser
      .getByRole("navigation", { name: "Window path" })
      .getByRole("button", { name: "Browser", exact: true })
      .click();
    await expect(appPage.getByPlaceholder("Search or enter an address")).toBeEditable();
  });
});
