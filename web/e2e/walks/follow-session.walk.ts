import { readdir, rm } from "node:fs/promises";
import path from "node:path";

import type { Locator, Page } from "@playwright/test";

import {
  browserAgentRuntimeOptions,
  browserPageOnScreen,
  browserRowPage,
  browserStripTab,
  clickBrowserRow,
  sessionBrowser,
  startBrowserAgent,
  startBrowserTestSite,
  toolOutput,
  type BrowserTestSite,
} from "../fixtures/browser-agent";
import { appWindow, sessionWindow, windowID } from "../fixtures/os-navigation";
import { createNamedSessionForAgent } from "../fixtures/os-shell-helpers";
import {
  nodeWindowIds,
  showTab,
  splitWindowBeside,
  tabForWindow,
  windowManagerSnapshot,
} from "../fixtures/os-shell-wm";
import type { BrowserRuntime } from "../fixtures/runtime";
import { sessionWindowSelectors } from "../fixtures/selectors";
import { completeOnboardingIfPrompted } from "../fixtures/workspace";
import { browserSubagentRuntimeOptions, startDelegatingAgent } from "./browser-subagent";
import {
  readerAgent,
  readerMockAgent,
  readPagesDone,
  readPagesText,
  setReaderPages,
} from "./follow-session-steps";
import {
  browserButton,
  browserTab,
  openBrowserTabs,
  openOperatorTab,
  openWalkProject,
  startDaemon,
  stopDaemon,
} from "./session-browser";
import { expect, test } from "./walk";

const blue = "#1d4ed8";
const draft = "Why is the total wrong?";
// The daemon returns the last 50 closed pages of one Browser.
const reopenLimit = 50;
// Without its stream the client reads the tab list again each 30 seconds, so a stopped daemon can
// stay unknown to the button for that time.
const listRecovery = 45_000;
const actionLimit = 60_000;

let site: BrowserTestSite;
let closers: (() => Promise<void>)[] = [];

test.beforeEach(async ({ appPage }) => {
  closers = [];
  site = await startBrowserTestSite();
  await appPage.setViewportSize({ width: 1440, height: 900 });
  // Without a limit, one action that cannot occur uses all the time of its test.
  appPage.setDefaultTimeout(actionLimit);
});
test.afterEach(async () => {
  await Promise.all(closers.map(close => close()));
  await site.close();
});

/** The letters of a one-line text that are on screen, without the letters under its ellipsis. */
function visibleLetters(element: Element): number {
  let box: Element = element;
  while (getComputedStyle(box).textOverflow !== "ellipsis" && box.parentElement) {
    box = box.parentElement;
  }
  const pen = document.createElement("canvas").getContext("2d");
  const text = document.createTreeWalker(element, NodeFilter.SHOW_TEXT).nextNode();
  if (!pen || !text) throw new Error("The title has no text to measure.");
  pen.font = getComputedStyle(element).font;
  const cut = box.scrollWidth > box.clientWidth ? pen.measureText("…").width : 0;
  const end = box.getBoundingClientRect().right - cut;
  const range = document.createRange();
  range.selectNodeContents(text);
  const { length } = range.toString();
  for (let index = 0; index < length; index += 1) {
    range.setStart(text, index);
    range.setEnd(text, index + 1);
    if (range.getBoundingClientRect().right > end + 0.5) return index;
  }
  return length;
}

const address = (browser: Locator) => browser.getByRole("combobox", { name: "Address" });

async function openSession(page: Page, runtime: BrowserRuntime, agent: string, id: string) {
  await page.goto(runtime.url(`/agents/${agent}/sessions/${id}`), {
    waitUntil: "domcontentloaded",
  });
  const window = sessionWindow(page, id);
  await expect(window).toBeVisible();
  return window;
}

test.describe("Session header", () => {
  const parentAgent = "browser-walk-lead";
  const workers = ["browser-walk-reviewer", "browser-walk-auditor"];
  test.use({
    runtimeOptions: browserSubagentRuntimeOptions({ parents: [parentAgent], workers }),
  });

  test("header", async ({ appPage, runtime, walk }) => {
    const workspaceId = await openWalkProject(appPage, runtime);
    const parent = await startDelegatingAgent(
      appPage,
      runtime,
      workspaceId,
      parentAgent,
      "Check the checkout"
    );
    closers.push(parent.close);
    const button = browserButton(parent.window);
    const reviewer = await parent.delegate(workers[0]!, "Checkout reviewer");
    const auditor = await parent.delegate(workers[1]!, "Price auditor");
    // The first page also starts Chromium, so its time is not a time of the header.
    const cart = await reviewer.open(site.url("/cart"));
    await expect(button).toHaveAccessibleName(/^Browser, 1 tab/);
    const before = Object.keys((await windowManagerSnapshot(runtime, workspaceId)).windows);

    const [, prices] = await Promise.all([
      reviewer.open(site.url("/receipt")),
      auditor.open(site.url("/prices")),
    ]);
    await walk.observe(
      "2 three pages",
      "The Browser button shows 3 in one second after the last page opens.",
      appPage,
      () => expect(button).toHaveAccessibleName(/^Browser, 3 tabs/, { timeout: 1_000 })
    );
    await walk.observe(
      "2 no window change",
      "The pages open no window, and the conversation stays on the screen.",
      appPage,
      async () => {
        const { windows } = await windowManagerSnapshot(runtime, workspaceId);
        expect(Object.keys(windows)).toEqual(before);
        await expect(parent.window).toBeVisible();
      }
    );

    // Each call waits for a text that does not come, so the two agents use a page together.
    const wait = { text: "This text does not come", timeout_ms: 12_000 };
    const work = Promise.all([
      reviewer.call("wait", { tab_id: cart, ...wait }),
      auditor.call("wait", { tab_id: prices, ...wait }),
    ]);
    await walk.observe(
      "3 names",
      "The button names the two subagents that browse.",
      parent.window,
      () =>
        expect(button).toHaveAccessibleName(
          /^Browser, 3 tabs, (?:Checkout reviewer and Price auditor|Price auditor and Checkout reviewer) are browsing$/
        )
    );
    await work;
    await Promise.all([reviewer.finish(), auditor.finish()]);
    await walk.observe(
      "3 mark leaves",
      "The mark goes away when the subagents stop.",
      parent.window,
      () => expect(button).toHaveAccessibleName("Browser, 3 tabs")
    );

    const disconnected = appPage.getByText("Disconnected", { exact: true });
    await stopDaemon(runtime);
    await walk.observe(
      "5 daemon stopped",
      "The button shows a dash and not the old number.",
      appPage,
      async () => {
        await expect(disconnected.first()).toBeVisible();
        await expect(button).toHaveAccessibleName("Browser, Tabs could not load", {
          timeout: listRecovery,
        });
        await expect(button).toHaveText("–");
      }
    );
    await startDaemon(runtime);
    await walk.observe(
      "5 daemon started",
      "The button shows the correct number after the client connects again.",
      appPage,
      async () => {
        // The old number is no proof while the client is disconnected.
        await expect(disconnected).toHaveCount(0, { timeout: listRecovery });
        await expect(button).toHaveAccessibleName(/^Browser, 3 tabs/);
      }
    );
  });
});

test.describe("Browser steps", () => {
  const holder = "browser-shopper";
  const holderOptions = browserAgentRuntimeOptions(holder);
  test.use({
    runtimeOptions: {
      ...holderOptions,
      seed: { mockAgents: [...holderOptions.seed.mockAgents, readerMockAgent] },
    },
  });

  test("steps", async ({ appPage, runtime, walk }) => {
    const workspaceId = await openWalkProject(appPage, runtime);
    const shopper = await startBrowserAgent(appPage, runtime, workspaceId, holder, {
      name: "Check the checkout",
    });
    closers.push(shopper.close);
    const cart = await shopper.open(site.url("/cart"));
    const reportPath = "/checkout-price-comparison-report";
    const report = "checkoutpricecomparisonreport";
    const host = new URL(site.url("/")).host;
    await setReaderPages({
      tabId: cart,
      url: site.url(reportPath),
      privateUrl: site.url("/secret"),
    });

    const { session } = await runtime.requestJSON<{ session: { id: string } }>("/api/sessions", {
      method: "POST",
      body: JSON.stringify({
        agent_name: readerAgent,
        workspace: workspaceId,
        name: "Compare the prices",
        parent_session_id: shopper.sessionId,
      }),
    });
    const reader = await openSession(appPage, runtime, readerAgent, session.id);
    const { composerTextarea } = sessionWindowSelectors(reader, appPage);
    await composerTextarea.fill(readPagesText);
    await composerTextarea.press("Enter");
    await expect(reader.getByText(readPagesDone)).toBeVisible();

    const browser = sessionBrowser(appPage, workspaceId, shopper.sessionId);
    const steps = reader.locator('[data-slot="browser-step"]');
    const opened = steps.filter({ hasText: "Opened" }).filter({ hasText: report });
    const secret = steps.filter({ hasText: "Opened" }).filter({ hasText: "secret" });
    // A line that does not name its page says "Took screenshot". The next steps can still use it.
    const captured = steps.filter({ hasText: /Captured|Took screenshot/ });
    const image = captured.getByRole("button", { name: /^Open the image of/ });
    /** The answer of the agent folds the steps before it. A new page folds them again. */
    const unfoldSteps = async () => {
      const group = reader.getByTestId("work-summary-row");
      await expect(group).toBeVisible();
      if ((await group.getAttribute("data-open")) !== "true") {
        await group.getByRole("button").first().click();
      }
      await expect(steps).not.toHaveCount(0);
    };
    const observeSteps = (step: string) =>
      walk.observe(step, "Each of the four Browser calls gives its page.", reader, async () => {
        try {
          await expect(steps).toHaveCount(4);
        } catch (error) {
          // The stored calls show if the daemon or the client lost the page of a step.
          const stored = await runtime.requestJSON<unknown>(
            `/api/workspaces/${workspaceId}/sessions/${session.id}/transcript`
          );
          throw new Error(`Stored conversation: ${JSON.stringify(stored)}`, { cause: error });
        }
      });
    await unfoldSteps();
    if (!(await observeSteps("7 steps of a live turn"))) {
      // The stored conversation can have the pages that the live one does not have.
      await appPage.reload({ waitUntil: "domcontentloaded" });
      await unfoldSteps();
      await observeSteps("7 steps after a reload");
    }

    await walk.observe(
      "7 open",
      'An open says "Opened" and gives the page and its host.',
      reader,
      () => expect(opened).toContainText(host)
    );
    await walk.observe(
      "7 read and capture",
      "The conversation has one line that names the read page and one that names the captured page.",
      reader,
      async () => {
        await expect(steps.filter({ hasText: "Read" })).toHaveCount(1);
        await expect(steps.filter({ hasText: "Read" })).toContainText(/Read\s*cart/);
        await expect(captured).toHaveCount(1);
        await expect(captured).toContainText(/Captured\s*cart/);
        await expect(captured).toContainText(host);
      }
    );

    await walk.observe("12 page image", "The capture opens its full image.", appPage, async () => {
      await image.click();
      const full = appPage.getByRole("dialog").getByRole("img");
      await expect(full).toBeVisible();
      expect((await full.boundingBox())?.width).toBeGreaterThan(400);
    });
    await appPage.keyboard.press("Escape");
    await expect(appPage.getByRole("dialog")).toHaveCount(0);

    const reportTab = (await openBrowserTabs(runtime, workspaceId)).find(
      tab => tab.url === site.url(reportPath)
    );
    const secretTab = (await openBrowserTabs(runtime, workspaceId)).find(
      tab => tab.browser_profile === "incognito"
    );
    if (!reportTab || !secretTab) throw new Error("The agent has no open page of its own.");
    await opened.getByRole("button", { name: "Show tab" }).click();
    await walk.observe(
      "8 show tab",
      "The session Browser opens beside the conversation on the page of the step.",
      appPage,
      async () => {
        await expect(address(browser)).toHaveValue(site.url(reportPath));
        await expect(reader).toBeVisible();
        const tab = tabForWindow(
          await windowManagerSnapshot(runtime, workspaceId),
          await windowID(reader)
        );
        expect(tab && nodeWindowIds(tab.root)).toEqual([
          await windowID(reader),
          await windowID(browser),
        ]);
      }
    );

    const closeTab = async (tabId: string) => {
      const tab = browserStripTab(browser, tabId);
      await tab.hover();
      await tab.getByRole("button", { name: "Close tab" }).click();
      await expect(tab).toHaveCount(0);
    };
    await closeTab(reportTab.tab_id);
    await opened.getByRole("button", { name: "Reopen" }).click();
    await walk.observe("9 reopen", "The closed page returns with the same tab ID.", appPage, () =>
      expect(browserStripTab(browser, reportTab.tab_id).getByRole("tab")).toHaveAttribute(
        "aria-selected",
        "true"
      )
    );

    await expect(secret.getByRole("button", { name: "Show tab" })).toBeVisible();
    await closeTab(secretTab.tab_id);
    await walk.observe(
      "11 private page",
      "The step of a closed private page has no link.",
      reader,
      () =>
        expect(
          secret.getByRole("button", { name: /^(?:Show tab|Reopen|Open in new tab)$/ })
        ).toHaveCount(0)
    );

    await closeTab(reportTab.tab_id);
    for (let index = 0; index < reopenLimit; index += 1) {
      const tabId = await shopper.open(site.url("/later"));
      toolOutput(await shopper.call("close", { tab_id: tabId }));
    }
    await appPage.reload({ waitUntil: "domcontentloaded" });
    await unfoldSteps();
    await opened.getByRole("button", { name: "Open in new tab" }).click();
    await walk.observe(
      "10 open in new tab",
      "The address of a page that cannot return opens in a new tab of the session Browser.",
      appPage,
      async () => {
        await expect(address(browser)).toHaveValue(site.url(reportPath));
        await expect(browserStripTab(browser, reportTab.tab_id)).toHaveCount(0);
        const again = (await openBrowserTabs(runtime, workspaceId)).find(
          tab => tab.url === site.url(reportPath)
        );
        expect(again?.home_session_id).toBe(shopper.sessionId);
      }
    );

    const { paths } = runtime;
    if (!paths) throw new Error("A Browser walk requires a launch-mode runtime.");
    const stored = (
      await Promise.all(
        [paths.homeDir, paths.workspaceDir].map(async root =>
          (await readdir(root, { recursive: true })).map(name => path.join(root, name))
        )
      )
    )
      .flat()
      .filter(name => name.includes(path.join("artifacts", "browser", cart)))
      .filter(name => path.basename(name).startsWith("bart_"));
    expect(stored).not.toEqual([]);
    await Promise.all(stored.map(name => rm(name)));
    await appPage.reload({ waitUntil: "domcontentloaded" });
    await unfoldSteps();
    await walk.observe(
      "12 image expired",
      "The step says that its image expired after the artifact is gone.",
      reader,
      () => expect(captured).toContainText("This image expired.")
    );

    await appPage.setViewportSize({ width: 390, height: 844 });
    await openSession(appPage, runtime, readerAgent, session.id);
    await unfoldSteps();
    await walk.observe(
      "13 narrow window",
      "At 390 px the title shows 10 letters or more, and the host is absent or has more than one letter.",
      appPage,
      async () => {
        const title = opened.getByText(report, { exact: true }).first();
        await expect(title).toBeVisible();
        expect(await title.evaluate(visibleLetters)).toBeGreaterThanOrEqual(10);
        const place = opened.getByText(host, { exact: true });
        if (await place.isVisible()) {
          expect((await place.boundingBox())?.width).toBeGreaterThanOrEqual(56);
        }
      }
    );
  });
});

test.describe("Page content in a message", () => {
  const shopper = "browser-shopper";
  const reviewer = "browser-reviewer";
  test.use({ runtimeOptions: browserAgentRuntimeOptions(shopper, reviewer) });

  async function openMore(page: Page, browser: Locator) {
    await browser.getByRole("button", { name: "More", exact: true }).click();
    await expect(page.getByRole("menuitem").first()).toBeVisible();
    return page.getByRole("menuitem", { name: "Add screenshot to conversation" });
  }

  /** The action is absent from an open menu of the page on the screen. */
  async function expectNoScreenshotAction(page: Page, browser: Locator) {
    await expect(await openMore(page, browser)).toHaveCount(0);
  }

  test("message", async ({ appPage, runtime, walk }) => {
    const workspaceId = await openWalkProject(appPage, runtime);
    const session = await createNamedSessionForAgent(
      runtime,
      workspaceId,
      "Review the checkout",
      shopper
    );
    site.serve("/cart", browserRowPage(blue, "<p>Shipping costs 12 euro</p>"));
    await openOperatorTab(runtime, workspaceId, {
      url: site.url("/cart"),
      session_id: session.id,
    });
    const conversation = await openSession(appPage, runtime, shopper, session.id);
    const browser = sessionBrowser(appPage, workspaceId, session.id);
    const { composerTextarea, composerAttachmentTile, composerSendButton } = sessionWindowSelectors(
      conversation,
      appPage
    );
    const prompts: string[] = [];
    appPage.on("request", request => {
      const { pathname } = new URL(request.url());
      if (request.method() === "POST" && pathname.endsWith("/prompt")) prompts.push(pathname);
    });

    await composerTextarea.fill(draft);
    await browserButton(conversation).click();
    await expect(address(browser)).toHaveValue(site.url("/cart"));
    await (await openMore(appPage, browser)).click();
    await walk.observe(
      "15 image and address",
      "The draft stays, the image and the address follow it, and nothing was sent.",
      appPage,
      async () => {
        await expect(composerAttachmentTile).toHaveAttribute("data-state", "ready");
        await expect(composerTextarea).toHaveText(/^Why is the total wrong\?.*\/cart\s*$/s);
        expect(prompts).toEqual([]);
      }
    );

    await clickBrowserRow(await browserPageOnScreen(browser, blue), 0, { clickCount: 3 });
    await clickBrowserRow(await browserPageOnScreen(browser, blue), 0, { button: "right" });
    await appPage.getByRole("menuitem", { name: "Add to conversation" }).click();
    await walk.observe(
      "16 quote",
      "The composer has a quote of the selected text with the page address after the draft.",
      appPage,
      () =>
        expect(composerTextarea).toHaveText(
          /^Why is the total wrong\?.*\/cart.*Shipping costs 12 euro.*\/cart\s*$/s
        )
    );

    // The daemon accepts ten files. The page image is the first one.
    await conversation.getByLabel("Choose attachments").setInputFiles(
      Array.from({ length: 9 }, (_, index) => ({
        name: `note-${index + 1}.txt`,
        mimeType: "text/plain",
        buffer: Buffer.from(`Note ${index + 1}`),
      }))
    );
    await expect(composerAttachmentTile).toHaveCount(10);
    await (await openMore(appPage, browser)).click();
    await expect(composerAttachmentTile).toHaveCount(11);
    await composerSendButton.click();
    await walk.observe(
      "17 attachment limit",
      "The composer refuses the message with its limit, and it keeps the draft.",
      appPage,
      async () => {
        await expect(appPage.getByText(/attachments exceed max count 10/).first()).toBeVisible();
        await expect(composerTextarea).toContainText(draft);
      }
    );
  });

  test("workspace browser", async ({ appPage, runtime, walk }) => {
    const workspaceId = await openWalkProject(appPage, runtime);
    const session = await createNamedSessionForAgent(
      runtime,
      workspaceId,
      "Review the checkout",
      shopper
    );
    const conversation = await openSession(appPage, runtime, shopper, session.id);
    const sessionWindowId = await windowID(conversation);
    const tabId = await openOperatorTab(runtime, workspaceId, { url: site.url("/orders") });
    await appPage.goto(runtime.url(`/browser/${tabId}`), { waitUntil: "domcontentloaded" });
    await completeOnboardingIfPrompted(appPage);
    const browser = appWindow(appPage, "browser");
    await expect(address(browser)).toHaveValue(site.url("/orders"));
    await walk.observe(
      "19 browser alone",
      "The menu of a workspace Browser that is alone has no screenshot action.",
      appPage,
      () => expectNoScreenshotAction(appPage, browser)
    );
    await appPage.keyboard.press("Escape");

    await splitWindowBeside(
      runtime,
      workspaceId,
      await windowID(browser),
      sessionWindowId,
      "right"
    );
    await showTab(appPage, runtime, workspaceId, sessionWindowId);
    await expect(conversation).toBeVisible();
    await expect(browser).toBeVisible();
    const { composerTextarea, composerAttachmentTile } = sessionWindowSelectors(
      conversation,
      appPage
    );
    await composerTextarea.fill(draft);
    await (await openMore(appPage, browser)).click();
    await walk.observe(
      "18 browser beside a session",
      "The image and the address go to the session beside the workspace Browser.",
      appPage,
      async () => {
        await expect(composerAttachmentTile).toHaveAttribute("data-state", "ready");
        await expect(composerTextarea).toHaveText(/^Why is the total wrong\?.*\/orders\s*$/s);
      }
    );
  });

  test("protected pages", async ({ appPage, runtime, walk }) => {
    const workspaceId = await openWalkProject(appPage, runtime);
    const session = await createNamedSessionForAgent(
      runtime,
      workspaceId,
      "Review the checkout",
      shopper
    );
    const agent = await startBrowserAgent(appPage, runtime, workspaceId, reviewer, {
      name: "Checkout reviewer",
      parentSessionId: session.id,
    });
    closers.push(agent.close);
    site.serve("/login", '<h1>login</h1><input aria-label="Password" type="password">');
    const privateTab = await openOperatorTab(runtime, workspaceId, {
      url: site.url("/secret"),
      session_id: session.id,
      ephemeral: true,
    });
    const loginTab = await agent.open(site.url("/login"));
    const conversation = await openSession(appPage, runtime, shopper, session.id);
    const browser = sessionBrowser(appPage, workspaceId, session.id);
    await browserButton(conversation).click();
    await browserStripTab(browser, privateTab).getByRole("tab").click();
    await expect(address(browser)).toHaveValue(site.url("/secret"));
    await walk.observe(
      "20 private page",
      "The menu of a private page has no screenshot action.",
      appPage,
      () => expectNoScreenshotAction(appPage, browser)
    );
    await appPage.keyboard.press("Escape");

    await browserStripTab(browser, loginTab).getByRole("tab").click();
    await expect(address(browser)).toHaveValue(site.url("/login"));
    await walk.observe(
      "20 page before a vault value",
      "The same page has the action before it receives a vault value.",
      appPage,
      async () => expect(await openMore(appPage, browser)).toBeVisible()
    );
    await appPage.keyboard.press("Escape");
    const ref = "vault:browser/checkout";
    await runtime.requestJSON("/api/vault/secrets", {
      method: "PUT",
      body: JSON.stringify({ ref, kind: "password", secret_value: "walk-value" }),
    });
    await runtime.requestJSON(`/api/workspaces/${workspaceId}/browser-vault-policies`, {
      method: "PUT",
      body: JSON.stringify({ ref, allowed_origins: [new URL(site.url("/")).origin] }),
    });
    toolOutput(
      await agent.call("act", {
        tab_id: loginTab,
        action: "fill",
        selector: "input",
        secret_ref: ref,
      })
    );
    expect((await browserTab(runtime, workspaceId, loginTab)).vault_tainted).toBe(true);
    await walk.observe(
      "20 page with a vault value",
      "The menu of a page that received a vault value has no screenshot action.",
      appPage,
      async () => {
        // The Browser reads the change of the page from its stream.
        await expect(async () => {
          await appPage.keyboard.press("Escape");
          await expectNoScreenshotAction(appPage, browser);
        }).toPass({ timeout: 20_000 });
      }
    );
  });
});
