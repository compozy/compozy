import { fileURLToPath } from "node:url";
import type { Page, TestInfo } from "@playwright/test";

import { sessionWindow } from "../fixtures/os-navigation";
import { boxCenter, createNamedSessionForAgent, prepareShell } from "../fixtures/os-shell-helpers";
import { osShellRuntimeOptions } from "../fixtures/os-shell-wm";
import { sessionWindowSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";

test.use({
  locale: "en-US",
  runtimeOptions: {
    seed: {
      mockAgents: [
        ...osShellRuntimeOptions.seed.mockAgents,
        {
          fixtureAgent: "faulty",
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

const displays = [
  { width: 2560, height: 1440 },
  { width: 320, height: 800 },
];
const languages = [
  { locale: "en", name: "English", title: "Language" },
  { locale: "pt-BR", name: "Português (Brasil)", title: "Idioma" },
] as const;

function languageButton(page: Page) {
  return page.locator('[data-slot="os-rail-language"]');
}

async function capture(page: Page, info: TestInfo, state: string) {
  const root = page.locator("html");
  const locale = await root.getAttribute("lang");
  const theme = await root.getAttribute("data-theme");
  const width = page.viewportSize()?.width;
  await page.evaluate(async () => {
    await document.fonts.ready;
  });
  await page.screenshot({
    animations: "disabled",
    path: info.outputPath(`language-${state}-${locale}-${theme}-${width}.png`),
  });
}

async function changeLanguage(page: Page, name: string) {
  const button = languageButton(page);
  await button.click();
  await page.getByRole("option", { name, exact: true }).click();
  await expect(page.getByTestId("os-rail-language-menu")).toHaveCount(0);
}

function railControls(page: Page, wide: boolean) {
  const foot = page.locator(
    wide ? '[data-slot="os-rail-foot"]' : '[data-slot="os-dock-tabbar-trailing"]'
  );
  return { foot, themeToggle: foot.locator("button[data-resolved-theme]") };
}

async function verifyPlacement(page: Page, wide: boolean) {
  const { foot, themeToggle } = railControls(page, wide);
  await expect(foot).toBeVisible();
  const controls = [
    languageButton(page),
    foot.getByTestId("os-menubar-profile"),
    themeToggle,
    foot.locator('[data-slot="os-rail-settings"]'),
  ];
  for (const control of controls) await expect(control).toBeInViewport();
  await controls[0]?.focus();
  for (const control of controls.slice(1)) {
    await page.keyboard.press("Tab");
    await expect(control).toBeFocused();
  }
  if (!wide) {
    const strip = page.locator('[data-slot="os-dock-tabbar"] nav');
    await strip.locator("button").last().scrollIntoViewIfNeeded();
    for (const control of controls) await expect(control).toBeInViewport();
  }
  const [language, profile, theme, settings] = await Promise.all(controls.map(boxCenter));
  if (!language || !profile || !theme || !settings) throw new Error("A rail control is missing.");
  const axis = wide ? "y" : "x";
  const pitch = profile[axis] - language[axis];
  expect(pitch).toBeGreaterThan(0);
  expect(theme[axis] - profile[axis]).toBeCloseTo(pitch);
  expect(settings[axis] - theme[axis]).toBeCloseTo(pitch);
  expect(language[wide ? "x" : "y"]).toBeCloseTo(profile[wide ? "x" : "y"]);
}

for (const display of displays) {
  test(`Language controls share preferences across windows at ${display.width}px`, async ({
    appPage: page,
    runtime,
    context,
  }, info) => {
    await prepareShell(page, runtime);
    await page.setViewportSize(display);
    await page.goto(runtime.url("/settings/appearance"), { waitUntil: "domcontentloaded" });
    const select = page.getByTestId("os-appearance-language");
    const selectedLanguage = select.locator('[data-slot="language-value"]');
    await expect(select).toBeVisible();
    await verifyPlacement(page, display.width === 2560);
    const peer = await context.newPage();
    await peer.goto(runtime.url("/settings/appearance"), { waitUntil: "domcontentloaded" });
    const peerSelect = peer.getByTestId("os-appearance-language");
    const peerSelectedLanguage = peerSelect.locator('[data-slot="language-value"]');
    await expect(peerSelect).toBeVisible();
    const mounted = await peerSelect.elementHandle();
    try {
      for (const theme of ["dark", "light"]) {
        await page.getByTestId(`os-appearance-theme-${theme}`).click();
        await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
        for (const { locale, name, title } of languages) {
          await changeLanguage(page, name);
          await expect(page.locator("html")).toHaveAttribute("lang", locale);
          await expect(languageButton(page)).toHaveAccessibleName(title);
          await expect(languageButton(page).locator('[data-slot="locale-flag"]')).toHaveAttribute(
            "data-locale",
            locale
          );
          await expect(selectedLanguage).toHaveText(name);
          await expect(peerSelectedLanguage).toHaveText(name);
          await expect(peer.locator("html")).toHaveAttribute("lang", locale);
          expect(await mounted.evaluate(node => node.isConnected)).toBe(true);
          await capture(page, info, "appearance");
          await languageButton(page).press("Enter");
          await expect(page.getByRole("option", { name, exact: true })).toHaveAttribute(
            "aria-current",
            "true"
          );
          await capture(page, info, "menu");
          await page.keyboard.press("Escape");
          await expect(languageButton(page)).toBeFocused();
        }
      }
      await page.reload({ waitUntil: "domcontentloaded" });
      await expect(selectedLanguage).toHaveText("Português (Brasil)");
      await select.click();
      await page.getByRole("option", { name: "Sistema", exact: true }).click();
      await expect(page.locator("html")).toHaveAttribute("lang", "en");
      await expect(peerSelectedLanguage).toHaveText("System");
      await languageButton(page).click();
      await expect(page.getByRole("option", { name: "System", exact: true })).toHaveAttribute(
        "aria-current",
        "true"
      );
    } finally {
      await peer.close();
    }
  });
}

for (const display of displays) {
  test(`Language changes preserve active turns, drafts and permissions at ${display.width}px`, async ({
    appPage: page,
    runtime,
  }, info) => {
    const workspace = await prepareShell(page, runtime);
    await page.setViewportSize(display);
    const active = await createNamedSessionForAgent(runtime, workspace.id, "Draft", "faulty");
    await page.goto(runtime.url(`/agents/faulty/sessions/${active.id}`), {
      waitUntil: "domcontentloaded",
    });
    const win = sessionWindow(page, active.id);
    const ui = sessionWindowSelectors(win, page);
    const prompt = "block until canceled";
    const draft = "Revisão  #42 — keep this draft";
    await ui.composerTextarea.fill(prompt);
    await ui.composerTextarea.press("Enter");
    await expect(ui.chatView).toContainText(prompt);
    await expect(ui.composerStopButton).toHaveAttribute("data-state", "stop");
    await ui.composerTextarea.fill(draft);
    await expect(ui.composerTextarea).toHaveText(draft);
    const editor = await ui.composerTextarea.elementHandle();
    const turn = async () => {
      const result = await runtime.requestJSON<{ session: { activity?: { turn_id?: string } } }>(
        `/api/workspaces/${encodeURIComponent(workspace.id)}/sessions/${active.id}`
      );
      return result.session.activity?.turn_id ?? "";
    };
    await expect.poll(turn).not.toBe("");
    const id = await turn();
    const { themeToggle } = railControls(page, display.width === 2560);
    for (const theme of ["dark", "light"]) {
      const root = page.locator("html");
      if ((await root.getAttribute("data-theme")) !== theme) await themeToggle.click();
      await expect(root).toHaveAttribute("data-theme", theme);
      await changeLanguage(page, "English");
      await capture(page, info, "draft");
      await changeLanguage(page, "Português (Brasil)");
      await expect(page.locator("html")).toHaveAttribute("lang", "pt-BR");
      expect(await editor.evaluate(node => node.isConnected && node.textContent)).toBe(draft);
      await expect(ui.composerStopButton).toHaveAttribute("data-state", "stop");
      await expect(ui.chatView).toContainText(prompt);
      expect(await turn()).toBe(id);
      await capture(page, info, "draft");
    }
    await ui.composerStopButton.click();
    await expect.poll(turn).toBe("");
    await changeLanguage(page, "English");

    const permission = await createNamedSessionForAgent(
      runtime,
      workspace.id,
      "Approval",
      "permission-hardening-agent"
    );
    await page.goto(runtime.url(`/session/${permission.id}`), { waitUntil: "domcontentloaded" });
    const permissionWin = sessionWindow(page, permission.id);
    const approval = sessionWindowSelectors(permissionWin, page);
    await approval.composerTextarea.fill("exercise permission hardening");
    await approval.composerTextarea.press("Enter");
    await expect(approval.permissionPrompt).toBeVisible();
    for (const theme of ["dark", "light"]) {
      const root = page.locator("html");
      if ((await root.getAttribute("data-theme")) !== theme) await themeToggle.click();
      await expect(root).toHaveAttribute("data-theme", theme);
      await changeLanguage(page, "English");
      await capture(page, info, "approval");
      await changeLanguage(page, "Português (Brasil)");
      await expect(approval.permissionPrompt).toBeVisible();
      await expect(approval.chatView).toContainText("Permission hardening started.");
      await expect(permissionWin.getByTestId("permission-dock-subject")).toHaveText(
        "hardening.txt"
      );
      await capture(page, info, "approval");
    }
    await approval.permissionAllowOnce.click();
    await expect(approval.permissionPrompt).toBeHidden();
  });
}
