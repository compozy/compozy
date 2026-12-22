import type { Locator, Page } from "@playwright/test";

import {
  browserPageOnScreen,
  browserRowPage,
  browserStripTab,
  clickBrowserRow,
  sessionBrowser,
  startBrowserTestSite,
  toolOutput,
  type BrowserAgent,
  type BrowserTestSite,
} from "../fixtures/browser-agent";
import {
  appWindow,
  closeAppWindow,
  focusUserScope,
  sessionWindow,
  setGlobalScope,
  switchWorkspace,
} from "../fixtures/os-navigation";
import { addSecondWorkspace, openPeerPage } from "../fixtures/os-shell-helpers";
import type { BrowserRuntime } from "../fixtures/runtime";
import { completeOnboardingIfPrompted } from "../fixtures/workspace";
import {
  browserSubagentRuntimeOptions,
  startDelegatingAgent,
  type DelegatingAgent,
} from "./browser-subagent";
import {
  browserButton,
  browserTab,
  openOperatorTab,
  openWalkProject,
  startDaemon,
  stopDaemon,
} from "./session-browser";
import { expect, test } from "./walk";

const lead = "browser-walk-lead";
const peerLead = "browser-walk-peer";
const userLead = "browser-walk-user";
const reviewer = "browser-walk-reviewer";
const auditor = "browser-walk-auditor";
const teal = "#0f766e";
const compareReason = "It compares the staging checkout";
const auditReason = "It reads the price list";
/** The reason in Needs you and in a notification. The text of the agent is on the card and the page. */
const needsYouReason = "Sign in to the browser";
const actionLimit = 60_000;

let site: BrowserTestSite;
let secondSite: BrowserTestSite;
let agents: DelegatingAgent[] = [];

test.use({
  runtimeOptions: browserSubagentRuntimeOptions({
    parents: [lead, peerLead, userLead],
    workers: [reviewer, auditor],
  }),
});
test.beforeEach(async ({ appPage }) => {
  agents = [];
  [site, secondSite] = await Promise.all([startBrowserTestSite(), startBrowserTestSite()]);
  // The challenge of the fixture: the operator selects the only row.
  for (const entry of [site, secondSite]) {
    entry.serve("/login", browserRowPage(teal, '<a href="/welcome">Sign in</a>'));
  }
  await appPage.setViewportSize({ width: 1440, height: 900 });
  // Without a limit, one action that cannot occur uses all the time of its test.
  appPage.setDefaultTimeout(actionLimit);
});
test.afterEach(async () => {
  await Promise.all(agents.map(agent => agent.close()));
  await Promise.all([site.close(), secondSite.close()]);
});

interface LoginOutcome {
  request_id: string;
  outcome: string;
  close_reason?: string;
}

const host = (entry: BrowserTestSite) => new URL(entry.url("/")).host;
const address = (browser: Locator) => browser.getByRole("combobox", { name: "Address" });
const signInCard = (window: Locator, agent: string, entry: BrowserTestSite) =>
  window.getByRole("region", { name: `${agent} needs you to sign in to ${host(entry)}` });
const signInNotice = (window: Locator, agent: string) =>
  window.getByRole("region", { name: new RegExp(`^${agent} asked you to sign in`) });
const doneButton = (browser: Locator) => browser.getByRole("button", { name: "Done signing in" });
const needsYouRow = (needsYou: Locator, sessionId: string) =>
  needsYou.getByTestId(`os-attention-session-${sessionId}`);
const toastOf = (page: Page, name: string) =>
  page.getByTestId("os-attention-toast-needs-you").filter({ hasText: name });

async function startLead(
  page: Page,
  runtime: BrowserRuntime,
  workspaceId: string,
  agentName: string,
  name: string
) {
  const agent = await startDelegatingAgent(page, runtime, workspaceId, agentName, name);
  agents.push(agent);
  return agent;
}

/** An agent's request. `outcomes` has each answer that the agent received. */
function requestSignIn(
  agent: Pick<BrowserAgent, "call">,
  tabId: string,
  reason: string,
  timeoutSeconds?: number
) {
  const outcomes: LoginOutcome[] = [];
  const answer = agent
    .call("request_login", { tab_id: tabId, reason, timeout_seconds: timeoutSeconds })
    .then(result => {
      const outcome = toolOutput<LoginOutcome>(result);
      outcomes.push(outcome);
      return outcome;
    });
  // An observation reads the failure. Without this, it also stops the walk early.
  answer.catch(() => undefined);
  return { answer, outcomes };
}

const requestOf = (
  runtime: BrowserRuntime,
  workspaceId: string,
  tabId: string,
  requestId: string
) =>
  runtime.requestJSON<{ status: string }>(
    `/api/workspaces/${workspaceId}/browsers/${tabId}/login-requests/${requestId}`
  );

async function pendingRequest(
  runtime: BrowserRuntime,
  workspaceId: string,
  tabId: string
): Promise<string> {
  let requestId: string | undefined;
  await expect
    .poll(async () => {
      requestId = (await browserTab(runtime, workspaceId, tabId)).control.login_req_id;
      return requestId;
    })
    .toBeTruthy();
  if (!requestId) throw new Error("The page has no sign-in request.");
  return requestId;
}

async function openNeedsYou(page: Page): Promise<Locator> {
  const popover = page.getByTestId("os-bell-popover");
  if (!(await popover.isVisible())) await page.locator('[data-slot="os-menubar-bell"]').click();
  await expect(popover).toBeVisible();
  return popover;
}

async function closeNeedsYou(page: Page) {
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("os-bell-popover")).toHaveCount(0);
}

async function showSession(page: Page, runtime: BrowserRuntime, agent: string, id: string) {
  await page.goto(runtime.url(`/agents/${agent}/sessions/${id}`), {
    waitUntil: "domcontentloaded",
  });
  const window = sessionWindow(page, id);
  // A window that still loads has no card, so an absent card would prove nothing.
  await expect(window.getByText("browser agent ready")).toBeVisible();
  return window;
}

test("two subagents", async ({ appPage, runtime, walk }) => {
  const workspaceId = await openWalkProject(appPage, runtime);
  const parent = await startLead(appPage, runtime, workspaceId, lead, "Check the checkout");
  const checkout = await parent.delegate(reviewer, "Checkout reviewer");
  const prices = await parent.delegate(auditor, "Price auditor");
  const checkoutTab = await checkout.open(site.url("/login"));
  const pricesTab = await prices.open(secondSite.url("/login"));
  const first = requestSignIn(checkout, checkoutTab, compareReason);
  const second = requestSignIn(prices, pricesTab, auditReason);
  const firstCard = signInCard(parent.window, "Checkout reviewer", site);
  const secondCard = signInCard(parent.window, "Price auditor", secondSite);
  const browser = sessionBrowser(appPage, workspaceId, parent.sessionId);

  await walk.observe(
    "Resolve 2 parent session",
    "The conversation has one card for each request with its subagent, host, reason and time.",
    parent.window,
    async () => {
      await expect(firstCard).toContainText(`${compareReason}. Expires in 15 min.`);
      await expect(secondCard).toContainText(`${auditReason}. Expires in 15 min.`);
    }
  );
  await walk.observe(
    "Subagent 3 header",
    "The Browser button gives the names of the two subagents.",
    parent.window,
    () =>
      expect(browserButton(parent.window)).toHaveAccessibleName(
        /^Browser, 2 tabs, (?:Checkout reviewer and Price auditor|Price auditor and Checkout reviewer) need you to sign in$/
      )
  );
  const needsYou = await openNeedsYou(appPage);
  await walk.observe(
    "Resolve 2 Needs you",
    "Needs you has one row for each subagent with its name and the reason of the request.",
    appPage,
    async () => {
      for (const { name, sessionId } of [checkout, prices]) {
        await expect(needsYouRow(needsYou, sessionId)).toContainText(name);
        await expect(needsYouRow(needsYou, sessionId)).toContainText(needsYouReason);
      }
    }
  );
  await closeNeedsYou(appPage);

  await firstCard.getByRole("button", { name: "Open tab" }).click();
  await walk.observe(
    "Resolve 3 open tab",
    "The session Browser opens beside the conversation on the page of the first request.",
    appPage,
    async () => {
      await expect(address(browser)).toHaveValue(site.url("/login"));
      await expect(doneButton(browser)).toBeVisible();
      await expect(parent.window).toBeVisible();
    }
  );

  // The daemon returns control after 30 seconds without the operator. A sign-in must not.
  await appPage.waitForTimeout(35_000);
  await walk.observe(
    "Resolve 4 control",
    "The operator keeps the control of the sign-in after human_control_timeout.",
    appPage,
    async () => {
      const { control } = await browserTab(runtime, workspaceId, checkoutTab);
      expect(control.owner).toMatch(/^human:/);
      await expect(doneButton(browser)).toBeEnabled();
      expect(first.outcomes).toEqual([]);
    }
  );

  await clickBrowserRow(await browserPageOnScreen(browser, teal), 0);
  await expect(address(browser)).toHaveValue(site.url("/welcome"));
  await doneButton(browser).click();
  await walk.observe(
    "Resolve 5 done",
    "Only the first request leaves the conversation, with no notice.",
    appPage,
    async () => {
      await expect(firstCard).toHaveCount(0);
      await expect(signInNotice(parent.window, "Checkout reviewer")).toHaveCount(0);
      await expect(secondCard).toBeVisible();
    }
  );
  await walk.observe(
    "Resolve 6 completed",
    "Only the first subagent receives completed.",
    parent.window,
    async () => {
      expect((await first.answer).outcome).toBe("completed");
      expect(second.outcomes).toEqual([]);
    }
  );

  const resolvePath = /\/login-requests\/[^/]+\/resolve(?:\?.*)?$/;
  const failure = "The answer did not reach the daemon.";
  await appPage.route(resolvePath, route =>
    route.fulfill({ status: 500, json: { error: failure } })
  );
  await secondCard.getByRole("button", { name: "Decline" }).click();
  await walk.observe(
    "Subagent 7 failed decline",
    "The card returns with an error message when the daemon answers 500.",
    appPage,
    async () => {
      await expect(appPage.locator("[data-sonner-toast]").first()).toBeVisible();
      await expect(secondCard).toBeVisible();
      expect(second.outcomes).toEqual([]);
    }
  );
  await appPage.unroute(resolvePath);
  await secondCard.getByRole("button", { name: "Decline" }).click();
  await walk.observe(
    "Resolve 7 declined",
    "The card leaves at once, and the second subagent receives canceled one time.",
    parent.window,
    async () => {
      await expect(secondCard).toHaveCount(0);
      expect((await second.answer).outcome).toBe("canceled");
      expect(second.outcomes).toHaveLength(1);
    }
  );
  await openNeedsYou(appPage);
  await walk.observe(
    "Resolve 7 surfaces",
    "Both requests have left the conversation and Needs you.",
    appPage,
    async () => {
      await expect(needsYou).not.toContainText("Checkout reviewer");
      await expect(needsYou).not.toContainText("Price auditor");
      await expect(parent.window.locator('[data-slot="session-sign-in-list"]')).toHaveCount(0);
    }
  );
});

test("parent out of view", async ({ appPage, runtime, walk }) => {
  const workspaceId = await openWalkProject(appPage, runtime);
  const parent = await startLead(appPage, runtime, workspaceId, lead, "Check the checkout");
  const checkout = await parent.delegate(reviewer, "Checkout reviewer");
  const prices = await parent.delegate(auditor, "Price auditor");
  const checkoutTab = await checkout.open(site.url("/login"));
  const pricesTab = await prices.open(secondSite.url("/login"));
  await appPage.goto(runtime.url("/settings/browser"), { waitUntil: "domcontentloaded" });
  await expect(appWindow(appPage, "settings")).toBeVisible();
  await expect(parent.window).toBeHidden();

  // A notification stays for 5.5 seconds, so the two requests arrive together. The newer one covers
  // the other. The pointer of the operator shows the two and keeps them on the screen.
  const first = requestSignIn(checkout, checkoutTab, compareReason);
  const second = requestSignIn(prices, pricesTab, auditReason);
  const toast = toastOf(appPage, "Checkout reviewer");
  await walk.observe(
    "Resolve 8 notifications",
    "Each subagent of the parent has its own notification with its name and its reason.",
    appPage,
    async () => {
      await expect(toast).toBeVisible();
      await expect(toastOf(appPage, "Price auditor")).toBeVisible();
      await appPage.locator('[data-sonner-toast][data-front="true"]').hover({ timeout: 3_000 });
      await expect(toast).toContainText(needsYouReason);
      await expect(toastOf(appPage, "Price auditor")).toContainText(needsYouReason);
    }
  );

  const card = signInCard(parent.window, "Checkout reviewer", site);
  const opened = await walk.observe(
    "Resolve 8 parent conversation",
    "The notification opens the parent conversation with the request of the subagent.",
    appPage,
    async () => {
      await toast.getByRole("button").first().click({ timeout: 3_000 });
      await expect(card).toBeVisible();
    }
  );
  // The step above has the failure of the notification. The other steps do not need to stop.
  if (!opened) await showSession(appPage, runtime, lead, parent.sessionId);
  await card.getByRole("button", { name: "Open tab" }).click();
  const browser = sessionBrowser(appPage, workspaceId, parent.sessionId);
  await walk.observe("Resolve 8 page", "The request opens the page of its subagent.", appPage, () =>
    expect(address(browser)).toHaveValue(site.url("/login"))
  );
  await doneButton(browser).click();
  expect((await first.answer).outcome).toBe("completed");
  await walk.observe(
    "Resolve 8 answered",
    "The answer ends only the request of its subagent. The other request stays.",
    appPage,
    async () => {
      await expect(card).toHaveCount(0);
      await expect(signInCard(parent.window, "Price auditor", secondSite)).toBeVisible();
      expect(second.outcomes).toEqual([]);
    }
  );
});

test("workspace page", async ({ appPage, runtime, walk }) => {
  const workspaceId = await openWalkProject(appPage, runtime);
  const parent = await startLead(appPage, runtime, workspaceId, lead, "Check the checkout");
  const checkout = await parent.delegate(reviewer, "Checkout reviewer");
  const tabId = await openOperatorTab(runtime, workspaceId, { url: site.url("/login") });
  const request = requestSignIn(checkout, tabId, compareReason);
  const requestId = await pendingRequest(runtime, workspaceId, tabId);
  await signInCard(parent.window, "Checkout reviewer", site)
    .getByRole("button", { name: "Open tab" })
    .click();
  const browser = appWindow(appPage, "browser");
  await walk.observe(
    "Resolve 9 workspace Browser",
    "The page opens in the workspace Browser and does not move to the Browser of the session.",
    appPage,
    async () => {
      await expect(address(browser)).toHaveValue(site.url("/login"));
      await expect(sessionBrowser(appPage, workspaceId, parent.sessionId)).toHaveCount(0);
      expect((await browserTab(runtime, workspaceId, tabId)).home_session_id).toBe("");
    }
  );

  const stripTab = browserStripTab(browser, tabId);
  await stripTab.hover();
  await stripTab.getByRole("button", { name: "Close tab" }).click();
  await walk.observe(
    "Resolve 10 closed tab",
    "The subagent receives one tab_closed result with the reason closed_by_user.",
    appPage,
    async () => {
      expect(await request.answer).toMatchObject({
        outcome: "tab_closed",
        close_reason: "closed_by_user",
      });
      expect(request.outcomes).toHaveLength(1);
    }
  );
  const window = await showSession(appPage, runtime, lead, parent.sessionId);
  const notice = signInNotice(window, "Checkout reviewer");

  await runtime.requestJSON(`/api/workspaces/${workspaceId}/browsers/${tabId}/reopen`, {
    method: "POST",
    body: "{}",
  });
  await walk.observe(
    "Resolve 11 old request",
    "The old request stays resolved after the page returns.",
    appPage,
    async () => {
      expect((await requestOf(runtime, workspaceId, tabId, requestId)).status).toBe("tab_closed");
      await expect(signInCard(window, "Checkout reviewer", site)).toHaveCount(0);
    }
  );

  // The request has its own limit, so the daemon ends it. The product default is 15 minutes.
  const late = requestSignIn(checkout, tabId, compareReason, 10);
  await expect(signInCard(window, "Checkout reviewer", site)).toBeVisible();
  await walk.observe(
    "Resolve 11 expired",
    "The subagent receives timed_out when its request expires.",
    appPage,
    async () => {
      expect((await late.answer).outcome).toBe("timed_out");
    }
  );
  await walk.observe(
    "Subagent 9 expired notice",
    "The conversation has one notice for the expired request.",
    window,
    async () => {
      await expect(notice).toHaveCount(1);
      await expect(notice).toContainText(
        "The request expired. Checkout reviewer continued without this page."
      );
    }
  );
  await notice.getByRole("button", { name: "Dismiss" }).click();
  await expect(notice).toHaveCount(0);

  const closing = requestSignIn(checkout, tabId, compareReason);
  await expect(signInCard(window, "Checkout reviewer", site)).toBeVisible();
  await runtime.requestJSON(`/api/workspaces/${workspaceId}/browsers/${tabId}`, {
    method: "DELETE",
  });
  expect((await closing.answer).outcome).toBe("tab_closed");
  await walk.observe(
    "Subagent 9 closed notice",
    "The conversation has one notice for the request of the closed page.",
    window,
    async () => {
      await expect(notice).toHaveCount(1);
      await expect(notice).toContainText(
        "The tab closed. Checkout reviewer continued without this page."
      );
    }
  );
});

test("second window", async ({ appPage, browser: chromium, runtime, walk }) => {
  const workspaceId = await openWalkProject(appPage, runtime);
  const parent = await startLead(appPage, runtime, workspaceId, lead, "Check the checkout");
  const checkout = await parent.delegate(reviewer, "Checkout reviewer");
  const tabId = await checkout.open(site.url("/login"));
  const request = requestSignIn(checkout, tabId, compareReason);
  await expect(signInCard(parent.window, "Checkout reviewer", site)).toBeVisible();

  const peer = await openPeerPage(chromium, runtime);
  peer.setDefaultTimeout(actionLimit);
  try {
    const peerWindow = await showSession(peer, runtime, lead, parent.sessionId);
    const peerCard = signInCard(peerWindow, "Checkout reviewer", site);
    await peerCard.getByRole("button", { name: "Decline" }).click();
    expect((await request.answer).outcome).toBe("canceled");
    await walk.observe(
      "Subagent 8 window that answers",
      "The card leaves the window of the answer with no notice.",
      peer,
      async () => {
        await expect(peerCard).toHaveCount(0);
        await expect(signInNotice(peerWindow, "Checkout reviewer")).toHaveCount(0);
      }
    );
    const notice = signInNotice(parent.window, "Checkout reviewer");
    await walk.observe(
      "Subagent 8 other window",
      "The first window keeps a notice of the answer.",
      parent.window,
      () =>
        expect(notice).toContainText(
          "You declined the request from another window. Checkout reviewer continued without this page."
        )
    );
    await notice.getByRole("button", { name: "Dismiss" }).click();
    await walk.observe(
      "Subagent 8 dismiss",
      "The notice leaves only after Dismiss.",
      parent.window,
      () => expect(notice).toHaveCount(0)
    );
  } finally {
    await peer.context().close();
  }
});

test("single request", async ({ appPage, runtime, walk }) => {
  const workspaceId = await openWalkProject(appPage, runtime);
  const session = "Check the checkout";
  const agent = await startLead(appPage, runtime, workspaceId, lead, session);
  const tabId = await agent.open(site.url("/login"));
  const request = requestSignIn(agent, tabId, compareReason);
  const requestId = await pendingRequest(runtime, workspaceId, tabId);
  const cards = agent.window.locator('[data-slot="session-sign-in-list"]').getByRole("region");
  const browser = sessionBrowser(appPage, workspaceId, agent.sessionId);

  const needsYou = await openNeedsYou(appPage);
  await walk.observe(
    "Single 1 reason",
    "Needs you gives the name of the session and the reason of the request.",
    appPage,
    async () => {
      await expect(needsYouRow(needsYou, agent.sessionId)).toContainText(session);
      await expect(needsYouRow(needsYou, agent.sessionId)).toContainText(needsYouReason);
    }
  );
  await closeNeedsYou(appPage);
  const again = await agent.call("request_login", { tab_id: tabId, reason: auditReason });
  await walk.observe(
    "Single 2 pending",
    "A second request on the same page fails with browser_login_request_pending.",
    agent.window,
    async () => {
      expect(again.isError).toBe(true);
      expect(JSON.stringify(again)).toContain("browser_login_request_pending");
      await expect(cards).toHaveCount(1);
    }
  );

  await cards.getByRole("button", { name: "Open tab" }).click();
  const banner = browser.getByRole("status").filter({ has: appPage.getByText(/sign in/i) });
  await walk.observe(
    "Single 7 card and page",
    "The card has the host, the reason and the time. The page has the session, the host and the reason.",
    appPage,
    async () => {
      await expect(cards).toContainText(host(site));
      await expect(cards).toContainText(`${compareReason}. Expires in 15 min.`);
      for (const text of [session, host(site), compareReason]) {
        await expect(banner).toContainText(text);
      }
    }
  );

  await browserButton(agent.window).click();
  await expect(browser).toHaveCount(0);
  await expect(cards).toHaveCount(1);
  await browserButton(agent.window).click();
  await clickBrowserRow(await browserPageOnScreen(browser, teal), 0);
  await expect(address(browser)).toHaveValue(site.url("/welcome"));
  // The second click of the pair arrives before the answer of the daemon.
  await doneButton(browser).dblclick();
  await walk.observe(
    "Single 4, 8 and 9 one answer",
    "The same request completes after the window closed. Two clicks give one completed outcome.",
    appPage,
    async () => {
      expect(await request.answer).toMatchObject({ request_id: requestId, outcome: "completed" });
      expect(request.outcomes).toHaveLength(1);
      await expect(cards).toHaveCount(0);
      await expect(
        appPage.locator("[data-sonner-toast]").filter({ hasText: /request/i })
      ).toHaveCount(0);
    }
  );
  await walk.observe(
    "Single 4 control",
    "The page is not in the control of the operator after the answer.",
    appPage,
    () =>
      expect
        .poll(async () => (await browserTab(runtime, workspaceId, tabId)).control.owner)
        .not.toMatch(/^human:/)
  );

  const declined = requestSignIn(agent, tabId, compareReason);
  await cards.getByRole("button", { name: "Decline" }).click();
  await walk.observe(
    "Single 5 decline",
    "The agent receives canceled one time.",
    agent.window,
    async () => {
      expect((await declined.answer).outcome).toBe("canceled");
      await expect(cards).toHaveCount(0);
    }
  );

  // The daemon stops during this request, so its agent process cannot receive the answer.
  requestSignIn(agent, tabId, compareReason);
  const interrupted = await pendingRequest(runtime, workspaceId, tabId);
  await expect(cards).toHaveCount(1);
  await stopDaemon(runtime);
  await startDaemon(runtime);
  await walk.observe(
    "Single 5 restart",
    "A restart ends the request as interrupted.",
    appPage,
    () =>
      expect
        .poll(async () => (await requestOf(runtime, workspaceId, tabId, interrupted)).status)
        .toBe("interrupted")
  );
  const restarted = await showSession(appPage, runtime, lead, agent.sessionId);
  await openNeedsYou(appPage);
  await walk.observe(
    "Single 6 stale requests",
    "No active request stays in the conversation, on the page or in Needs you.",
    appPage,
    async () => {
      await expect(signInCard(restarted, session, site)).toHaveCount(0);
      // The strip proves that the page is in view, so an absent request means that it ended.
      await expect(browserStripTab(browser, tabId)).toBeVisible();
      await expect(banner).toHaveCount(0);
      const { control } = await browserTab(runtime, workspaceId, tabId);
      expect(control.login_req_id ?? "").toBe("");
      await expect(needsYou).toBeVisible();
      await expect(needsYouRow(needsYou, agent.sessionId)).toHaveCount(0);
    }
  );
});

test("all projects", async ({ appPage, browser: chromium, runtime, walk }) => {
  const workspaceId = await openWalkProject(appPage, runtime);
  const { workspaces } = await runtime.requestJSON<{ workspaces: { id: string; name: string }[] }>(
    "/api/workspaces"
  );
  const project = workspaces.find(entry => entry.id === workspaceId);
  if (!project) throw new Error("The project of the walk is not in the list of projects.");
  const wrong = await addSecondWorkspace(runtime, workspaceId);
  const agent = await startLead(appPage, runtime, workspaceId, lead, "Check the checkout");
  const tabId = await openOperatorTab(runtime, workspaceId, { url: site.url("/login") });
  const request = requestSignIn(agent, tabId, compareReason);
  await pendingRequest(runtime, workspaceId, tabId);
  const userRequests: string[] = [];
  const recordUserRequests = (page: Page) =>
    page.on("request", request => {
      const pathname = decodeURIComponent(new URL(request.url()).pathname);
      if (pathname.includes(`/workspaces/@user/browsers/${tabId}`)) userRequests.push(pathname);
    });
  recordUserRequests(appPage);

  // The project shows the page first, so the page of the application knows its tab.
  await appPage.goto(runtime.url(`/browser/${tabId}`), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(appPage);
  const browser = appWindow(appPage, "browser");
  await expect(address(browser)).toHaveValue(site.url("/login"));
  await focusUserScope(appPage);
  await setGlobalScope(appPage, true);
  const allProjects = appPage.getByTestId("os-global-scope-toggle");
  await appPage.evaluate(pathname => {
    window.history.pushState({}, "", pathname);
    window.dispatchEvent(new PopStateEvent("popstate", { state: {} }));
  }, `/browser/${tabId}`);
  await walk.observe(
    "Single 11 known tab",
    "A tab that the application knows opens in its own project.",
    appPage,
    async () => {
      await expect(address(browser)).toHaveValue(site.url("/login"));
      await expect(allProjects).toHaveAttribute("aria-pressed", "true");
      expect(userRequests).toEqual([]);
    }
  );

  // A window of this tab knows its project, so the walk closes it. A new context has no cache. The
  // clients of one operator share their windows, so the first client leaves: it knows the tab and
  // gives its project to the new window.
  await closeAppWindow(appPage, browser);
  await appPage.goto("about:blank");
  const fresh = await openPeerPage(chromium, runtime);
  fresh.setDefaultTimeout(actionLimit);
  recordUserRequests(fresh);
  await focusUserScope(fresh);
  await setGlobalScope(fresh, true);
  await fresh.goto(runtime.url(`/browser/${tabId}`), { waitUntil: "domcontentloaded" });
  const question = fresh.getByText("Select the project or User that owns this tab");
  await walk.observe(
    "Single 12 unknown tab",
    "Browser asks for the project and sends no request for the tab to User.",
    fresh,
    async () => {
      await expect(question).toBeVisible();
      expect(userRequests).toEqual([]);
    }
  );
  const picker = appWindow(fresh, "browser").getByTestId("workspace-switcher");
  await picker.click();
  await fresh.getByTestId(`workspace-command-item-${wrong.id}`).click();
  await walk.observe(
    "Single 13 other project",
    "Browser keeps the question open and does not say that the tab closed.",
    fresh,
    async () => {
      await expect(
        fresh.getByText("This tab was not found here. Choose another project or User.")
      ).toBeVisible();
      await expect(question).toBeVisible();
      await expect(picker).toHaveAccessibleName(`Project: ${wrong.name}`);
    }
  );
  await picker.click();
  await fresh.getByTestId(`workspace-command-item-${project.id}`).click();
  const owned = appWindow(fresh, "browser");
  await walk.observe(
    "Single 14 correct project",
    "The sign-in request appears, and All projects stays selected.",
    fresh,
    async () => {
      await expect(address(owned)).toHaveValue(site.url("/login"));
      await expect(doneButton(owned)).toBeVisible();
      await expect(fresh.getByTestId("os-global-scope-toggle")).toHaveAttribute(
        "aria-pressed",
        "true"
      );
    }
  );
  await doneButton(owned).click();
  expect((await request.answer).outcome).toBe("completed");
  await fresh.context().close();
});

test("projects and user", async ({ appPage, runtime, walk }) => {
  const firstId = await openWalkProject(appPage, runtime);
  const second = await addSecondWorkspace(runtime, firstId);
  const owners = [
    { workspaceId: firstId, agent: lead, name: "Check the checkout" },
    { workspaceId: second.id, agent: peerLead, name: "Check the invoices" },
    { workspaceId: "@user", agent: userLead, name: "Plan the week" },
  ];
  const requests: ReturnType<typeof requestSignIn>[] = [];
  for (const { workspaceId, agent, name } of owners) {
    if (workspaceId === second.id) await switchWorkspace(appPage, second.id, second.name);
    if (workspaceId === "@user") await focusUserScope(appPage);
    const session = await startLead(appPage, runtime, workspaceId, agent, name);
    const tabId = await session.open(site.url("/login"));
    requests.push(requestSignIn(session, tabId, `${name} needs an account`));
    await pendingRequest(runtime, workspaceId, tabId);
  }
  await setGlobalScope(appPage, true);
  const bell = appPage.locator('[data-slot="os-menubar-bell"]');
  const needsYou = await openNeedsYou(appPage);
  const list = needsYou.getByTestId("os-bell-needs-you");
  await walk.observe(
    "Profiles 1 and 2 three owners",
    "In All projects, Needs you has the request of each project and of User.",
    appPage,
    async () => {
      for (const { name } of owners) await expect(list).toContainText(name);
      await expect(bell).toHaveAccessibleName("Attention, 3 waiting");
    }
  );
  await closeNeedsYou(appPage);
  // The dock reads one tab for each request, so three tabs need more than one page.
  const dock = appPage
    .locator('[data-slot="os-dock"]:visible, [data-slot="os-dock-tabbar"]:visible')
    .getByRole("button", { name: /^Browser · / });
  await walk.observe(
    "Profiles 1 dock total",
    "The dock counts the three requests of all owners, and not only the first page of tabs.",
    appPage,
    async () => {
      await expect(dock).toHaveAccessibleName("Browser · 3 tabs · Sign-in required");
      await expect(dock).toHaveText("3");
    }
  );

  // All projects has its own windows, so the operator opens the User session from Needs you.
  const user = agents.at(-1);
  if (!user) throw new Error("The walk has no User session.");
  await openNeedsYou(appPage);
  await needsYouRow(needsYou, user.sessionId).click();
  await expect(user.window).toBeVisible();
  await user.window
    .locator('[data-slot="session-sign-in-list"]')
    .getByRole("button", { name: "Decline" })
    .click();
  expect((await requests.at(-1)?.answer)?.outcome).toBe("canceled");
  await walk.observe(
    "Profiles 2 dock total",
    "The dock counts the two requests that stay.",
    appPage,
    () => expect(dock).toHaveText("2")
  );
  await openNeedsYou(appPage);
  await walk.observe(
    "Profiles 2 one answer",
    "The answer of the User request leaves the requests of the two projects.",
    appPage,
    async () => {
      await expect(list).not.toContainText("Plan the week");
      await expect(list).toContainText("Check the checkout");
      await expect(list).toContainText("Check the invoices");
      expect(requests.map(({ outcomes }) => outcomes.length)).toEqual([0, 0, 1]);
    }
  );
});
