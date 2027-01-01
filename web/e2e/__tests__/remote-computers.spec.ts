import { access, writeFile } from "node:fs/promises";
import http from "node:http";
import { join } from "node:path";
import { humanizeAgentSlug } from "@compozy/client-core/identity";
import { chromium, type BrowserContext, type Locator, type Page } from "@playwright/test";

import { sessionWindowSelectors } from "../fixtures/selectors";
import { appWindow, openCommandPalette, setGlobalScope, windowID } from "../fixtures/os-navigation";
import {
  cliComputerStatus,
  cliOnboardingComplete,
  cliSessionPrompt,
  expect,
  test,
} from "../fixtures/remote-computers";

async function openSettings(page: Page, section: "computers" | "account"): Promise<Locator> {
  await page.goto(`/settings/${section}`, { waitUntil: "domcontentloaded" });
  const settings = appWindow(page, "settings");
  await expect(settings).toBeVisible();
  return settings;
}

async function sessionSidebar(session: Locator): Promise<Locator> {
  const sidebar = session.getByTestId("session-sidebar");
  await expect(sidebar).toBeAttached();
  if ((await sidebar.getAttribute("data-state")) === "closed") {
    await session.getByRole("button", { name: "Open sessions sidebar" }).click();
  }
  await expect(sidebar).toHaveAttribute("data-state", "open");
  return sidebar;
}

async function installPurchaseTurnstile(context: BrowserContext) {
  await context.route("https://challenges.cloudflare.com/turnstile/v0/api.js**", route =>
    route.fulfill({
      contentType: "text/javascript",
      body: `let verification;
        window.turnstile = {
          ready: (ready) => ready(),
          render: (_, options) => { verification = options; return "fixture"; },
          reset: () => {},
          execute: () => setTimeout(() => verification.callback("pass-" + verification.action), 0)
        };`,
    })
  );
}

// The daemon accepts HTTPS checkout URLs. Forward the Stripe origin to the fixture server.
async function installStripeCheckout(context: BrowserContext, stripeURL?: string) {
  if (!stripeURL) throw new Error("Missing Stripe checkout fixture");
  await context.route("https://checkout.stripe.com/fixture-checkout/**", async route => {
    const target = new URL(route.request().url());
    const response = await route.fetch({
      url: stripeURL + target.pathname + target.search,
      maxRedirects: 0,
    });
    await route.fulfill({ response });
  });
}

async function hostUdsJson<T>(
  socketPath: string,
  method: "GET" | "PATCH" | "POST",
  reqPath: string,
  body?: unknown
): Promise<{ status: number; data: T }> {
  const payload = body === undefined ? undefined : JSON.stringify(body);
  return await new Promise((resolve, reject) => {
    const req = http.request(
      {
        socketPath,
        path: reqPath,
        method,
        headers: {
          Accept: "application/json",
          ...(payload
            ? {
                "Content-Type": "application/json",
                "Content-Length": Buffer.byteLength(payload),
              }
            : {}),
        },
      },
      res => {
        const chunks: Buffer[] = [];
        res.on("data", chunk => chunks.push(Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk)));
        res.on("end", () => {
          const text = Buffer.concat(chunks).toString("utf8");
          try {
            resolve({
              status: res.statusCode ?? 0,
              data: (text ? JSON.parse(text) : {}) as T,
            });
          } catch (err) {
            reject(new Error(`Invalid JSON from host UDS ${reqPath} (${res.statusCode}): ${err}`));
          }
        });
      }
    );
    req.on("error", reject);
    if (payload) req.write(payload);
    req.end();
  });
}

async function setHostRemoteEnabled(socketPath: string, enabled: boolean): Promise<void> {
  const res = await hostUdsJson<{ enabled?: boolean }>(socketPath, "PATCH", "/api/remote", {
    enabled,
  });
  expect(res.status).toBeGreaterThanOrEqual(200);
  expect(res.status).toBeLessThan(300);
  expect(res.data.enabled).toBe(enabled);
}

async function reconnectComputer(
  page: Page,
  hostSocket: string,
  computerId: string
): Promise<void> {
  await setHostRemoteEnabled(hostSocket, true);
  await waitForComputerStatus(page, computerId, "connected");
}

async function waitForComputerStatus(
  page: Page,
  computerId: string,
  expected: "connected" | "offline"
): Promise<void> {
  await expect
    .poll(
      async () => {
        const res = await page.request.get("/api/computers");
        if (!res.ok()) return `http_${res.status()}`;
        const body = (await res.json()) as {
          computers?: Array<{
            id: string;
            status: string;
            enabled?: boolean;
            diagnosis?: { code?: string };
          }>;
        };
        const peer = body.computers?.find(item => item.id === computerId);
        if (!peer) return "missing";
        if (peer.status === expected) return expected;
        return `${peer.status}(enabled=${String(peer.enabled)},diag=${peer.diagnosis?.code ?? "none"})`;
      },
      // Re-enabling a host with ephemeral listener (`127.0.0.1:0`) publishes a new direct port;
      // the controller's `watchScope` refreshes cloud routes on `betterRouteInterval` (60s).
      { timeout: expected === "connected" ? 75_000 : 25_000, intervals: [250, 500, 1_000] }
    )
    .toBe(expected);
}

async function readControllerDeviceScopes(
  socketPath: string,
  controllerDeviceId: string
): Promise<{ deviceId: string; scopes: string[]; admin: boolean }> {
  const res = await hostUdsJson<{
    devices?: Array<{ id?: string; device_id?: string; scopes?: string[]; admin: boolean }>;
  }>(socketPath, "GET", "/api/remote/devices");
  expect(res.status).toBe(200);
  const found = (res.data.devices ?? []).find(
    item => item.device_id === controllerDeviceId || item.id === controllerDeviceId
  );
  if (!found) {
    throw new Error(
      `Controller device ${controllerDeviceId} not found in host /api/remote/devices`
    );
  }
  return {
    deviceId: found.device_id ?? found.id ?? controllerDeviceId,
    admin: found.admin,
    scopes: [...(found.scopes ?? [])],
  };
}

async function setHostDeviceScopes(
  socketPath: string,
  deviceId: string,
  scopes: readonly string[]
): Promise<void> {
  const res = await hostUdsJson<Record<string, unknown>>(
    socketPath,
    "PATCH",
    `/api/remote/devices/${encodeURIComponent(deviceId)}`,
    { scopes }
  );
  expect(res.status).toBeGreaterThanOrEqual(200);
  expect(res.status).toBeLessThan(300);
}

async function seedPriorityCatalog(
  page: Page,
  apiBase: string,
  names: readonly string[]
): Promise<{ groupId: string; revision: string; ids: Record<string, string> }> {
  const cat = (await (await page.request.get(`${apiBase}/session-labels`)).json()) as {
    revision: string;
  };
  const grp = (await (
    await page.request.post(`${apiBase}/session-labels/edits`, {
      data: {
        op: "create_group",
        expected_revision: cat.revision,
        name: "Priority",
        mode: "single",
      },
    })
  ).json()) as { revision: string; group: { id: string } };
  let rev = grp.revision;
  const ids: Record<string, string> = {};
  const colors: Record<string, string> = {
    Urgent: "#EF4444",
    High: "#F97316",
    Normal: "#3B82F6",
    Low: "#6B7280",
  };
  for (const name of names) {
    const res = (await (
      await page.request.post(`${apiBase}/session-labels/edits`, {
        data: {
          op: "create_label",
          expected_revision: rev,
          name,
          color: colors[name] ?? "#3B82F6",
          group_id: grp.group.id,
        },
      })
    ).json()) as { revision: string; label: { id: string } };
    rev = res.revision;
    ids[name] = res.label.id;
  }
  return { groupId: grp.group.id, revision: rev, ids };
}

async function createLinkedSession(
  page: Page,
  apiBase: string,
  wsId: string,
  name: string,
  options: { labelId?: string; catRev?: string; parentSessionId?: string } = {}
): Promise<string> {
  const createdRes = await page.request.post(`${apiBase}/sessions`, {
    data: {
      workspace: wsId,
      agent_name: "ssh-fixture-agent",
      name,
      ...(options.parentSessionId ? { parent_session_id: options.parentSessionId } : {}),
    },
  });
  expect(createdRes.ok()).toBe(true);
  const { session } = (await createdRes.json()) as { session: { id: string } };
  if (options.labelId && options.catRev) {
    const cur = (await (
      await page.request.get(`${apiBase}/workspaces/${wsId}/sessions/${session.id}/labels`)
    ).json()) as { revision: string };
    const patchRes = await page.request.patch(
      `${apiBase}/workspaces/${wsId}/sessions/${session.id}/labels`,
      {
        data: {
          expected_revision: cur.revision,
          catalog_revision: options.catRev,
          add: [options.labelId],
        },
      }
    );
    expect(patchRes.ok()).toBe(true);
  }
  return session.id;
}

test.describe("Purchase from the cloud", () => {
  test.use({ scenario: "browser-purchase" });

  test("E2E-013 and IT-109 buy annual Pro before installing, then use the same account in CompozyOS", async ({
    page,
    context,
    browser,
    lab,
  }) => {
    // Safety Invariant 34. An account in a blocked state receives no Checkout Session.
    await installPurchaseTurnstile(context);
    await installStripeCheckout(context, lab.stripe_url);
    const upgrade = lab.cloud_url + "/billing/upgrade?interval=year";
    await page.goto(upgrade);
    await expect(page.getByRole("button", { name: "Continue to checkout" })).toBeDisabled();
    await page.getByRole("button", { name: "Continue with Google" }).click();
    await expect(page.getByText(lab.email)).toBeVisible();
    expect(
      (await context.cookies(lab.cloud_url)).some(cookie => cookie.name === "__Host-compozy_ws")
    ).toBe(true);
    await expect(page.getByRole("radio", { name: /Pro annual/ })).toBeChecked();
    await page.getByRole("button", { name: "Continue to checkout" }).click();
    await page.getByRole("button", { name: "Complete payment" }).click();
    await expect(page.getByRole("heading")).toHaveText(
      "You're on Pro. Open CompozyOS to use your computers."
    );
    await expect(page.getByRole("link", { name: "Open CompozyOS", exact: true })).toHaveAttribute(
      "href",
      "compozyos://open/"
    );

    const evidence = await context.request.get(lab.cloud_url + "/fixture/billing");
    expect(evidence.ok()).toBe(true);
    expect(await evidence.json()).toMatchObject({
      plan: "pro",
      devices: 0,
      installations: 0,
      checkouts: 1,
      price: "price_pro_annual",
      promotion_codes: true,
      owned_checkout: true,
    });
    await page.goto(upgrade);
    await expect(page.getByRole("heading")).toHaveText("You're already on Pro.");
    await expect(page.getByRole("button", { name: "Manage billing" })).toBeVisible();
    if (!lab.hosted_url) throw new Error("Missing foreign computer in purchase fixture");
    await page.goto(upgrade + "&hostname=" + new URL(lab.hosted_url).hostname);
    await expect(page.getByRole("heading")).toHaveText("This computer belongs to another account.");

    const suspended = await browser.newContext();
    try {
      await installPurchaseTurnstile(suspended);
      const blocked = await suspended.newPage();
      await blocked.goto(upgrade);
      await blocked.getByRole("button", { name: "Continue with GitHub" }).click();
      await expect(blocked.locator("main")).toHaveAttribute("data-error-code", "account_suspended");
      await expect(blocked.getByRole("button", { name: "Continue to checkout" })).toHaveCount(0);
    } finally {
      await suspended.close();
    }

    await page.goto(lab.controller.web_url + "/sign-in");
    await expect(page.getByRole("heading", { name: "Sign in to CompozyOS" })).toBeVisible();
    const login = page.waitForResponse(
      response =>
        new URL(response.url()).pathname === "/api/account/login" &&
        response.request().method() === "POST"
    );
    const activationTab = context.waitForEvent("page");
    await page.getByRole("button", { name: "Continue with Google" }).click();
    const loginResponse = await login;
    expect(loginResponse.ok()).toBe(true);
    const { verification_uri_complete: activationURL } = (await loginResponse.json()) as {
      verification_uri_complete: string;
    };
    const activation = await activationTab;
    await expect(activation).toHaveURL(activationURL);
    await activation.getByRole("button", { name: "Continue with Google" }).click();
    await expect(activation.getByRole("heading")).toHaveText(
      "You're signed in. Return to CompozyOS."
    );
    await activation.close();
    await expect
      .poll(async () => {
        const status = await context.request.get(lab.controller.web_url + "/api/account");
        expect(status.ok()).toBe(true);
        return (await status.json()) as { email?: string; plan?: string };
      })
      .toMatchObject({ email: lab.email, plan: "pro" });
    await cliOnboardingComplete(lab);
    const settings = await openSettings(page, "account");
    await expect(settings.getByText("Pro", { exact: true }).first()).toBeVisible();
    const current = await context.request.get(lab.cloud_url + "/fixture/billing");
    expect(await current.json()).toMatchObject({
      plan: "pro",
      checkouts: 1,
      devices: 1,
      installations: 1,
    });
  });
});

test.describe("Purchase from a lapsed hosted route", () => {
  test.use({
    scenario: "hosted-purchase",
    context: async ({ lab }, use) => {
      if (!lab.hosted_url || !lab.edge_port) {
        throw new Error("Missing retained hostname or TLS edge in purchase fixture");
      }
      const hostname = new URL(lab.hosted_url).hostname;
      const hostedBrowser = await chromium.launch({
        args: [
          `--host-resolver-rules=MAP ${hostname} 127.0.0.1:${lab.edge_port}`,
          "--ignore-certificate-errors",
          "--no-proxy-server",
        ],
      });
      try {
        const mobile = await hostedBrowser.newContext({
          ignoreHTTPSErrors: true,
          viewport: { width: 390, height: 844 },
        });
        await use(mobile);
      } finally {
        await hostedBrowser.close();
      }
    },
  });

  test("E2E-012 return to the original hostname after buying Pro as its owner", async ({
    page,
    context,
    browser,
    lab,
  }) => {
    // IT-074 browser assertion. The real retained hosted listener serves the plan-required SPA state.
    const hostedURL = lab.hosted_url;
    if (!hostedURL) throw new Error("Missing retained hostname in purchase fixture");
    const hostname = new URL(hostedURL).hostname;
    await installPurchaseTurnstile(context);
    await installStripeCheckout(context, lab.stripe_url);
    await context.route("https://cloud.compozy.com/billing/upgrade**", route => {
      const target = new URL(route.request().url());
      return route.fulfill({
        status: 302,
        headers: { location: lab.cloud_url + target.pathname + target.search },
      });
    });
    await page.goto(hostedURL);
    await expect(page.getByText("This computer's hosted route needs Pro")).toBeVisible();
    const launched = context.waitForEvent("page", { timeout: 2_000 }).catch(() => null);
    await page.getByRole("button", { name: "Upgrade to Pro" }).click();
    const purchase = (await launched) ?? page;
    await expect(purchase).toHaveURL(new RegExp("hostname=" + hostname.replaceAll(".", "\\.")));
    await purchase.getByRole("button", { name: "Continue with Google" }).click();
    await expect(purchase.getByText(lab.email)).toBeVisible();
    await purchase.getByRole("button", { name: "Continue to checkout" }).click();
    await purchase.getByRole("button", { name: "Complete payment" }).click();
    await expect(purchase).toHaveURL(hostedURL + "/");
    const evidence = await context.request.get(lab.cloud_url + "/fixture/billing");
    expect(await evidence.json()).toMatchObject({
      plan: "pro",
      checkouts: 1,
      owned_checkout: true,
    });

    const other = await browser.newContext();
    try {
      await installPurchaseTurnstile(other);
      const denied = await other.newPage();
      await denied.goto(lab.cloud_url + "/billing/upgrade?hostname=" + hostname);
      await denied.getByRole("button", { name: "Continue with GitHub" }).click();
      await expect(denied.getByRole("heading")).toHaveText(
        "This computer belongs to another account."
      );
    } finally {
      await other.close();
    }
  });
});

test.describe("SSH", () => {
  test.use({ scenario: "ssh-add" });

  test("E2E-002 trust an SSH computer and run a session on it", async ({ page, lab }) => {
    const host = lab.computers[0];
    const settings = await openSettings(page, "computers");
    await settings.getByTestId("computers-add-button").click();
    const dialog = page.getByRole("dialog", { name: "Add computer" });
    await dialog.getByRole("radio", { name: /^SSH/ }).click();
    await dialog.locator("#add-computer-ssh-host").click();
    await page.getByRole("option", { name: new RegExp(host.name) }).click();
    await dialog.getByRole("button", { name: "Add computer", exact: true }).click();

    await expect(dialog.getByText("Trust this host?")).toBeVisible();
    await dialog.getByRole("button", { name: "Trust and continue" }).click();
    await dialog.getByRole("button", { name: `Open ${host.name}` }).click({ timeout: 45_000 });
    const computer = settings
      .getByTestId("computers-list")
      .locator("[data-computer-id]")
      .filter({ has: page.getByText(host.name, { exact: true }) })
      .filter({ hasText: "via SSH" });
    await expect(computer).toContainText("Connected");
    await settings.getByRole("button", { name: "Close window" }).click();

    await page.getByRole("menuitem", { name: "Session", exact: true }).click();
    await page.getByRole("menuitem", { name: /^New session/ }).click();
    const create = page.getByTestId("session-create-dialog");
    await create.getByTestId("session-create-run-on").click();
    await page.getByRole("option", { name: new RegExp(host.name) }).click();
    await expect(create.getByTestId("session-create-run-on")).toHaveAccessibleName(
      `Run on: ${host.name}`
    );
    await create.getByTestId("session-create-mode-advanced").click();
    await create.getByTestId("session-create-agent-select").click();
    await page.getByTestId("agent-command-item-ssh-fixture-agent").click();
    await create.getByTestId("session-create-submit").click();

    const session = appWindow(page, "session");
    const prompt = session.getByRole("textbox", { name: "Session prompt" });
    await prompt.fill("echo");
    await prompt.press("Enter");
    await expect(session.getByText("echo from testhost", { exact: true })).toBeVisible();
    const sidebar = await sessionSidebar(session);
    const remoteSection = sidebar
      .locator("[data-computer-section]")
      .filter({ has: page.getByText(host.name, { exact: true }) });
    await expect(remoteSection).toBeVisible({ timeout: 15_000 });
    await expect(
      remoteSection.locator('[data-slot="session-list-row"][data-computer-id]').first()
    ).toBeVisible();
  });
});

test.describe("Account-linked computer", () => {
  test.use({ scenario: "account-add" });

  test("E2E-003 add an account computer and find its session in the sidebar and Search", async ({
    page,
    lab,
  }) => {
    const host = lab.computers[0];
    const { session_id: sessionID, session_title: title } = lab;
    if (!host.id || !sessionID || !title)
      throw new Error("The linked computer has no seeded session.");
    const settings = await openSettings(page, "computers");
    const onAccount = settings.getByTestId("computers-on-account");
    await expect(onAccount.getByText(host.name, { exact: true })).toBeVisible();
    await onAccount.getByRole("button", { name: "Add", exact: true }).click();
    await expect(settings.locator(`[data-computer-id="${host.id}"]`)).toContainText("Connected");
    await settings.getByRole("button", { name: "Close window" }).click();

    await page.goto("/sessions", { waitUntil: "domcontentloaded" });
    const session = appWindow(page, "session");
    const sidebar = await sessionSidebar(session);
    // Default layer is Separate: the remote computer has its own section header and rows (`F7`).
    const remoteSection = sidebar.locator(`[data-computer-section="${host.id}"]`);
    await expect(remoteSection).toBeVisible({ timeout: 15_000 });
    await expect(remoteSection.getByText(host.name, { exact: true })).toBeVisible();
    const remoteRow = remoteSection
      .locator(`[data-slot="session-list-row"][data-computer-id="${host.id}"]`)
      .filter({ hasText: title });
    await expect(remoteRow.getByText(title, { exact: true })).toBeVisible();

    // Scope picker switches to the remote computer (no section header) and back to All computers (`F8`).
    await session.getByTestId("computer-scope-trigger").click();
    await page.getByTestId(`computer-scope-item-${host.id}`).click();
    await expect(sidebar.locator(`[data-computer-section="${host.id}"]`)).toHaveCount(0);
    await expect(
      sidebar
        .locator(`[data-slot="session-list-row"][data-computer-id="${host.id}"]`)
        .filter({ hasText: title })
    ).toBeVisible();
    await session.getByTestId("computer-scope-trigger").click();
    await page.getByTestId("computer-scope-item-all").click();
    await expect(sidebar.locator(`[data-computer-section="${host.id}"]`)).toBeVisible();

    // Switching to Kanban renders computer bands under Separate (`F13`).
    await session
      .getByRole("group", { name: "View" })
      .getByRole("button", { name: "Kanban" })
      .click();
    await expect(session.getByTestId("sessions-board-bands")).toBeVisible({ timeout: 15_000 });
    await expect(session.getByTestId(`sessions-board-band-${host.id}`)).toBeVisible();

    // The Map draws both computers, and a character opens its session beside the map.
    await session.getByRole("group", { name: "View" }).getByRole("button", { name: "Map" }).click();
    const map = session.getByRole("region", { name: "Map of your computers" });
    await expect(map).toHaveAttribute("aria-busy", "false", { timeout: 30_000 });
    await expect(map.locator(".fv-place")).toHaveCount(2);
    await expect(map.locator(`.fv-place[data-computer="${host.id}"]`)).toHaveCount(1);
    const character = map.getByRole("button", { name: title }).first();
    await character.focus();
    await page.keyboard.press("Enter");
    const drawer = session.getByRole("dialog", { name: title });
    await expect(drawer).toBeVisible();
    await expect(map).toBeVisible();
    await drawer.getByTestId("session-board-drawer-close").click();
    await expect(drawer).toHaveCount(0);
    await expect(character).toBeFocused();

    await session
      .getByRole("group", { name: "View" })
      .getByRole("button", { name: "List" })
      .click();

    const palette = await openCommandPalette(page);
    await palette.getByPlaceholder("Search apps, sessions, messages, and actions…").fill(title);
    const result = palette.getByTestId(`os-palette-session-${sessionID}`);
    await expect(result).toBeVisible();
    await expect(result).toContainText(title);
    await expect(result).toContainText(host.name);
    await page.keyboard.press("Escape");

    // Remote write journey: pinning a remote session routes to `/c/{host.id}/api/...` and persists.
    const pinTarget = sidebar
      .locator(`[data-computer-section="${host.id}"]`)
      .locator(`[data-slot="session-list-row"][data-computer-id="${host.id}"]`)
      .filter({ hasText: title });
    const pinResponse = page.waitForResponse(
      response =>
        response.request().method() === "POST" &&
        response.url().includes(`/c/${host.id}/api/`) &&
        response.url().includes(`/sessions/${sessionID}/pin`) &&
        response.ok()
    );
    await pinTarget.hover();
    await pinTarget.getByTestId(`session-row-pin-${sessionID}`).click();
    await pinResponse;
    const pinnedGroup = sidebar.getByRole("group", { name: "Pinned" });
    await expect(pinnedGroup).toBeVisible({ timeout: 15_000 });
    await expect(pinnedGroup.getByText(title, { exact: true })).toBeVisible();
    await page.reload({ waitUntil: "domcontentloaded" });
    const reloadedSidebar = await sessionSidebar(appWindow(page, "session"));
    await expect(
      reloadedSidebar.getByRole("group", { name: "Pinned" }).getByText(title, { exact: true })
    ).toBeVisible({ timeout: 15_000 });
  });
});

test.describe("Map of two computers", () => {
  test.use({ scenario: "agent-reach", locale: "en-US" });

  async function openMap(page: Page) {
    // Each scope has its own desktop, so the scope changes before the window opens.
    await page.goto("/", { waitUntil: "domcontentloaded" });
    await setGlobalScope(page, true);
    await page.goto("/sessions", { waitUntil: "domcontentloaded" });
    const session = appWindow(page, "session");
    await session.getByRole("group", { name: "View" }).getByRole("button", { name: "Map" }).click();
    const map = session.getByRole("region", { name: "Map of your computers" });
    await expect(map).toHaveAttribute("aria-busy", "false", { timeout: 30_000 });
    await expect(map.locator(".fv-place")).toHaveCount(2);
    return { session, map };
  }

  /** The character of a session. Its name starts with the title. The name of a child ends with it. */
  const characterOf = (map: Locator, title: string) =>
    map.locator(".fv-hit").and(map.getByRole("button", { name: new RegExp(`^${title}\\.`, "u") }));

  async function seatOf(map: Locator, title: string): Promise<string> {
    const character = characterOf(map, title);
    await expect(character).toHaveCount(1);
    const seat = await character.getAttribute("data-seat");
    if (!seat) throw new Error(`The map has no seat for ${title}.`);
    return seat;
  }

  test("agent-reach E2E-001 see family and message lines between two computers and open its session", async ({
    page,
    lab,
  }) => {
    const host = lab.computers[0];
    const { session_title: sender, remote_session_title: receiver } = lab;
    if (!host?.id || !sender || !receiver) throw new Error("The lab has no session on each side.");
    test.setTimeout(180_000);
    const { session, map } = await openMap(page);
    const lineOf = (type: "message" | "parent") =>
      map.locator(`.fv-link[data-type="${type}"][data-from="local"][data-to="${host.id}"]`);

    const senderSeat = await seatOf(map, sender);
    const receiverSeat = await seatOf(map, receiver);
    const childSeat = await seatOf(map, "Review the release plan");
    const message = lineOf("message");
    await expect(message).toHaveCount(1, { timeout: 15_000 });
    await expect(message).toHaveAttribute("data-from-seat", senderSeat);
    await expect(message).toHaveAttribute("data-to-seat", receiverSeat);

    // The family line shows when no message runs between the two places. A message stays one minute.
    const family = lineOf("parent");
    await expect(family).toHaveCount(1, { timeout: 80_000 });
    await expect(family).toHaveAttribute("data-from-seat", senderSeat);
    await expect(family).toHaveAttribute("data-to-seat", childSeat);

    await characterOf(map, receiver).focus();
    await page.keyboard.press("Enter");
    await expect(session.getByRole("dialog", { name: receiver })).toBeVisible();
    await expect(map).toBeVisible();
  });

  test("agent-reach E2E-002 answer a remote approval on the map", async ({ page, lab }) => {
    const host = lab.computers[0];
    const { remote_session_id: id, remote_workspace_id: workspace } = lab;
    if (!host?.id || !id || !workspace) throw new Error("The lab has no remote session.");
    const remote = `/api/workspaces/${workspace}/sessions/${id}`;
    const pendingOnHost = async () => {
      const { data } = await hostUdsJson<{
        session?: { pending_interactions?: { interaction_id: string }[] };
      }>(host.socket, "GET", remote);
      return data.session?.pending_interactions?.map(({ interaction_id }) => interaction_id);
    };
    const [interaction] = (await pendingOnHost()) ?? [];
    if (!interaction) throw new Error("The remote session must wait for one approval.");
    const { map } = await openMap(page);

    const next = map.getByTestId("fleet-attention-pill");
    await next.click();
    const card = map.getByTestId("fleet-question-card");
    await expect(card).toHaveCount(1);
    await card.getByRole("button", { name: "Allow once" }).click();
    await expect(card).toHaveCount(0, { timeout: 15_000 });
    await expect(next).toHaveCount(0);

    // The computer that runs the session stored this decision, not only an end of the question.
    await expect
      .poll(
        async () => {
          const { data } = await hostUdsJson<{ status?: string; decision?: string }>(
            host.socket,
            "GET",
            `${remote}/interactions/${interaction}`
          );
          return { status: data.status, decision: data.decision };
        },
        { timeout: 15_000 }
      )
      .toEqual({ status: "resolved", decision: "allow-once" });
    await expect.poll(pendingOnHost, { timeout: 15_000 }).toEqual([]);
  });
});

test.describe("Auto with Load balancing", () => {
  // This lab links two daemons with the same project. Its "hold" turn runs until the test ends it.
  test.use({ scenario: "session-move", locale: "en-US" });

  test("computer-distribution E2E-001 Auto uses the other computer at the automatic limit and keeps the reason", async ({
    page,
    lab,
  }) => {
    test.setTimeout(300_000);
    const host = lab.computers[0];
    const {
      barrier_dir: barriers,
      session_id: busy,
      source_computer: source,
      workspace_id: workspace,
    } = lab;
    if (!host?.id || !barriers || !busy || !source || !workspace) {
      throw new Error("Auto requires the linked project, a local session and its barriers.");
    }
    const reason = "This computer is at its automatic limit (1 of 1 agents).";

    // One agent of this computer stays in a turn for the whole case. The prompt returns at its end.
    const turn = Promise.allSettled([cliSessionPrompt(lab, busy, "hold", { timeout: 280_000 })]);
    try {
      await expect
        .poll(
          () =>
            access(join(barriers, "hold-started")).then(
              () => true,
              () => false
            ),
          { timeout: 30_000 }
        )
        .toBe(true);

      const settings = await openSettings(page, "computers");
      const balancing = settings.getByTestId("computers-load-balancing");
      await balancing.getByTestId("settings-advanced-toggle").click();
      await balancing.getByRole("switch", { name: "Enable load balancing" }).click();
      const preference = balancing.getByTestId(`load-balancing-weight-${host.id}`);
      await expect(preference).toBeEnabled();
      await preference.selectOption({ label: "Normal" });
      await expect(preference).toHaveValue("50");

      const limit = balancing
        .getByTestId("load-balancing-limit-local")
        .getByRole("textbox", { name: /^Automatic limit/ });
      await expect(limit).toHaveValue("");
      await limit.fill("1");
      await limit.press("Enter");
      await expect(balancing.getByTestId("load-balancing-agents-local")).toHaveText(
        "1 of 1 agents",
        { timeout: 45_000 }
      );

      // The open session gives its project to the new one.
      await page.goto(`/session/${busy}?workspace=${workspace}`, { waitUntil: "domcontentloaded" });
      await expect(appWindow(page, "session")).toBeVisible();
      await page.getByRole("menuitem", { name: "Session", exact: true }).click();
      await page.getByRole("menuitem", { name: /^New session/ }).click();
      const create = page.getByTestId("session-create-dialog");
      await create.getByTestId("session-create-mode-advanced").click();
      await create.getByTestId("session-create-agent-select").click();
      await page.getByTestId("agent-command-item-ssh-fixture-agent").click();
      await create.getByTestId("session-create-run-on").click();
      await page.getByTestId("session-create-run-on-item-auto").click();

      // The preview reads again every 10 seconds, so a short load peak does not decide the case.
      await expect(create.getByTestId("auto-resolution-reason")).toHaveText(reason, {
        timeout: 60_000,
      });
      const candidates = create.getByTestId("auto-resolution-panel").getByRole("listitem");
      await expect(candidates.first()).toContainText(host.name);
      await expect(candidates.first()).toContainText("Chosen");
      await expect(create.getByTestId("auto-candidate-local")).toContainText(
        "Full · 1 of 1 agents"
      );
      await create.getByTestId("session-create-submit").click();

      const placed = page.locator(
        `[data-slot="os-window-surface"][data-app="session"][data-instance-key^="${host.id}:"]`
      );
      await expect(placed).toBeVisible({ timeout: 45_000 });
      const details = await sessionWindowSelectors(placed).openSessionDetails();
      await expect(details.getByTestId(`session-computer-chip-${host.id}`)).toBeVisible();
      const placement = details.getByTestId("ledger-placement");
      await expect(placement).toContainText("Runs here because");
      // On the other computer, the details name the computer that made the choice.
      await expect(placement).toContainText(
        `${source} was at its automatic limit (1 of 1 agents).`
      );
    } finally {
      await writeFile(join(barriers, "hold-release"), "");
      await turn;
    }
  });
});

test.describe("Together session list", () => {
  // This lab already links two daemons with the same project. Its local checklist stays in place.
  test.use({ scenario: "session-move", locale: "en-US" });

  test("Load more follows each computer's cursor and keeps tied rows when a later page sorts first", async ({
    page,
    lab,
  }) => {
    const host = lab.computers[0];
    const {
      session_id: checklist,
      session_title: title,
      workspace_id: workspace,
      target_project: project,
    } = lab;
    if (!host?.id || !checklist || !title || !workspace || !project) {
      throw new Error("Together paging requires the linked project and its local checklist.");
    }
    await page.goto("/", { waitUntil: "domcontentloaded" });
    await setGlobalScope(page, true);
    const remote = `/c/${host.id}/api`;
    const projects = await page.request.get(`${remote}/workspaces`);
    expect(projects.ok()).toBe(true);
    const { workspaces } = (await projects.json()) as {
      workspaces: { id: string; root_dir: string }[];
    };
    const target = workspaces.find(item => item.root_dir === project);
    if (!target) throw new Error("The linked computer did not return the shared project.");

    const localPath = "/api/sessions";
    const remotePath = `${remote}/sessions`;
    const create = async (path: string, workspaceId: string, name: string) => {
      const response = await page.request.post(path, {
        data: { workspace: workspaceId, agent_name: "ssh-fixture-agent", name },
      });
      expect(response.ok()).toBe(true);
      const { session } = (await response.json()) as { session: { id: string } };
      return session.id;
    };
    const localNova = await create(localPath, workspace, "Nova");
    const remoteNova = await create(remotePath, target.id, "Nova");
    const zulu = await create(remotePath, target.id, "Zulu");
    const alvaro = await create(remotePath, target.id, "Álvaro");
    const eclair = await create(remotePath, target.id, "Éclair");

    await page.goto("/sessions", { waitUntil: "domcontentloaded" });
    await expect(page.getByTestId("os-global-scope-toggle")).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    const sidebar = await sessionSidebar(appWindow(page, "session"));
    await expect(sidebar.locator(`[data-computer-section="${host.id}"]`)).toBeVisible();
    const choose = async (option: string) => {
      await sidebar.getByTestId("session-sidebar-view-options-trigger").click();
      await page.getByTestId(`session-sidebar-${option}`).click();
      await page.keyboard.press("Escape");
    };
    await choose("computers-together");
    await expect(sidebar.locator('[data-computer-layout="together"]')).toBeVisible();
    await choose("group-by-none");
    const flat = sidebar.getByTestId("session-sidebar-together-flat");
    await expect(flat).toBeVisible();

    // Shrink only the active Name pages. Both daemons still own the sort, cursor and response.
    const namePage = (url: URL) =>
      (url.pathname === localPath || url.pathname === remotePath) &&
      url.searchParams.get("sort") === "name" &&
      url.searchParams.get("pinned") === "exclude" &&
      url.searchParams.get("all_workspaces") === "true";
    await page.route(namePage, route => {
      if (route.request().method() !== "GET") return route.continue();
      const url = new URL(route.request().url());
      url.searchParams.set("limit", "1");
      return route.continue({ url: url.href });
    });
    const readPage = async (path: string, cursor: string | null, id: string) => {
      const response = await page.waitForResponse(candidate => {
        const url = new URL(candidate.url());
        return (
          candidate.request().method() === "GET" &&
          namePage(url) &&
          url.pathname === path &&
          url.searchParams.get("cursor") === cursor
        );
      });
      expect(response.ok()).toBe(true);
      const result = (await response.json()) as {
        sessions: { id: string }[];
        page: { limit: number; has_more: boolean; next_cursor?: string };
      };
      expect(result.page.limit).toBe(1);
      expect(result.sessions.map(session => session.id)).toEqual([id]);
      expect(Boolean(result.page.next_cursor)).toBe(result.page.has_more);
      return result.page.next_cursor ?? null;
    };
    const more = flat.getByTestId("session-sidebar-remote-load-more");
    const advance = async (path: string, computer: string, cursor: string | null, id: string) => {
      if (!cursor) throw new Error(`Missing cursor for ${computer}`);
      await expect(more).toHaveAccessibleName(`Load more from ${computer}`);
      const [next] = await Promise.all([readPage(path, cursor, id), more.click()]);
      return next;
    };
    const [localCursor, remoteCursor] = await Promise.all([
      readPage(localPath, null, checklist),
      readPage(remotePath, null, remoteNova),
      choose("sort-name"),
    ]);
    const rows = flat.locator('[data-slot="session-row-target"]');
    await expect(rows).toHaveCount(1);
    await expect(rows).toHaveAttribute("data-session-id", checklist);
    expect(await advance(localPath, "This computer", localCursor, localNova)).toBeNull();
    const afterZulu = await advance(remotePath, host.name, remoteCursor, zulu);

    // Equal titles use update times from separate daemons. Assert both identities without
    // assuming a clock order. The daemon pages Zulu before Álvaro and Éclair by code point.
    const expectRows = async (ids: string[], titles: string[]) => {
      await expect(rows).toHaveCount(ids.length);
      await expect(rows).toContainText(titles);
      for (const id of ids) {
        await expect(flat.locator(`[data-session-id="${id}"]`)).toHaveCount(1);
      }
    };
    const loaded = [checklist, localNova, remoteNova, zulu];
    const titles = [title, "Nova", "Nova", "Zulu"];
    await expectRows(loaded, titles);
    await expect(
      flat.locator(`[data-computer-id="${host.id}"] [data-session-id="${remoteNova}"]`)
    ).toBeVisible();
    const afterAlvaro = await advance(remotePath, host.name, afterZulu, alvaro);
    await expectRows([alvaro, ...loaded], ["Álvaro", ...titles]);
    expect(await advance(remotePath, host.name, afterAlvaro, eclair)).toBeNull();
    await expectRows([alvaro, eclair, ...loaded], ["Álvaro", "Éclair", ...titles]);
    await expect(more).toHaveCount(0);
  });

  test("E2E-008: Together session list filters attached trees, pages opposing 5-rank order, handles remote rename/disconnect/reconnect, and preserves scoped order", async ({
    page,
    lab,
  }) => {
    test.setTimeout(180_000);
    const host = lab.computers[0];
    const { session_id: localMissing, workspace_id: workspace, target_project: project } = lab;
    if (!host?.id || !host.socket || !localMissing || !workspace || !project) {
      throw new Error(
        "E2E-008 requires linked computer socket, local checklist, and shared project."
      );
    }
    await page.goto("/", { waitUntil: "domcontentloaded" });
    await setGlobalScope(page, true);
    const remote = `/c/${host.id}/api`;
    const projectsRes = await page.request.get(`${remote}/workspaces`);
    expect(projectsRes.ok()).toBe(true);
    const { workspaces } = (await projectsRes.json()) as {
      workspaces: { id: string; root_dir: string }[];
    };
    const remoteWs = workspaces.find(item => item.root_dir === project);
    if (!remoteWs) throw new Error("Remote linked workspace not found.");

    // Opposing Priority order: local [Urgent, High, Normal] vs remote [Low, Normal, High, Urgent].
    const localCat = await seedPriorityCatalog(page, "/api", ["Urgent", "High", "Normal"]);
    const remoteCat = await seedPriorityCatalog(page, remote, ["Low", "Normal", "High", "Urgent"]);

    const localUrgent = await createLinkedSession(page, "/api", workspace, "Local urgent root", {
      labelId: localCat.ids.Urgent,
      catRev: localCat.revision,
    });
    const localUrgentChild = await createLinkedSession(
      page,
      "/api",
      workspace,
      "Local urgent child",
      { parentSessionId: localUrgent }
    );
    const localNormal = await createLinkedSession(page, "/api", workspace, "Local normal root", {
      labelId: localCat.ids.Normal,
      catRev: localCat.revision,
    });
    const remoteUrgent = await createLinkedSession(
      page,
      remote,
      remoteWs.id,
      "Remote urgent root",
      {
        labelId: remoteCat.ids.Urgent,
        catRev: remoteCat.revision,
      }
    );
    const remoteUrgentChild = await createLinkedSession(
      page,
      remote,
      remoteWs.id,
      "Remote urgent child",
      { parentSessionId: remoteUrgent }
    );
    const remoteHigh = await createLinkedSession(page, remote, remoteWs.id, "Remote high root", {
      labelId: remoteCat.ids.High,
      catRev: remoteCat.revision,
    });
    const remoteLow = await createLinkedSession(page, remote, remoteWs.id, "Remote low root", {
      labelId: remoteCat.ids.Low,
      catRev: remoteCat.revision,
    });
    const remoteMissing = await createLinkedSession(
      page,
      remote,
      remoteWs.id,
      "Remote unlabeled root"
    );

    const observedSessionRequests: Array<{
      url: string;
      status: number;
      isRemote: boolean;
      params: URLSearchParams;
    }> = [];
    page.on("response", response => {
      const parsed = new URL(response.url());
      if (parsed.pathname === "/api/sessions" || parsed.pathname === `/c/${host.id}/api/sessions`) {
        observedSessionRequests.push({
          url: response.url(),
          status: response.status(),
          isRemote: parsed.pathname.startsWith(`/c/${host.id}/`),
          params: parsed.searchParams,
        });
      }
    });

    try {
      await page.goto("/sessions", { waitUntil: "domcontentloaded" });
      const win = appWindow(page, "session");
      const sidebar = await sessionSidebar(win);
      const chooseView = async (testIdSuffix: string) => {
        await sidebar.getByTestId("session-sidebar-view-options-trigger").click();
        await page.getByTestId(`session-sidebar-${testIdSuffix}`).click();
        await page.keyboard.press("Escape");
      };
      await chooseView("computers-together");

      // Step 1: Filter Priority → Urgent once across both computers & traverse each attached tree.
      await sidebar.getByTestId("session-sidebar-filter-trigger").click();
      await page.getByRole("option", { name: "Labels", exact: true }).click();
      const panel = page.getByTestId("session-label-filter-panel");
      await expect(panel.getByText("Urgent", { exact: true })).toHaveCount(1);
      await panel.getByText("Urgent", { exact: true }).click();
      await page.keyboard.press("Escape");
      await page.keyboard.press("Escape");

      await expect(sidebar.getByTestId(`session-sidebar-session-${localUrgent}`)).toBeVisible();
      await expect(sidebar.getByTestId(`session-sidebar-session-${remoteUrgent}`)).toBeVisible();
      await expect(sidebar.getByTestId(`session-sidebar-session-${localNormal}`)).toHaveCount(0);
      await expect(sidebar.getByTestId(`session-sidebar-session-${remoteHigh}`)).toHaveCount(0);
      await expect(sidebar.getByTestId(`session-sidebar-session-${remoteLow}`)).toHaveCount(0);
      await expect(sidebar.getByTestId(`session-sidebar-session-${remoteMissing}`)).toHaveCount(0);

      // Traverse BOTH attached trees under the active filter; children carry no independent editor.
      for (const [rootId, childId] of [
        [localUrgent, localUrgentChild],
        [remoteUrgent, remoteUrgentChild],
      ] as const) {
        const thread = sidebar.getByTestId(`session-sidebar-thread-${rootId}`);
        const childRow = thread.getByTestId(`session-sidebar-session-${childId}`);
        if ((await childRow.count()) === 0) {
          await thread.getByRole("button", { name: /child session/i }).click();
        }
        await expect(childRow).toBeVisible();
        await expect(sidebar.locator(`#session-label-marks-${childId}`)).toHaveCount(0);
      }
      const localChildReads: string[] = [];
      page.on("request", request => {
        const { pathname } = new URL(request.url());
        if (
          pathname === `/api/sessions/${remoteUrgentChild}` ||
          pathname ===
            `/api/workspaces/${remoteWs.id}/sessions/${remoteUrgentChild}/transcript/outline`
        )
          localChildReads.push(pathname);
      });
      await sidebar.getByTestId(`session-sidebar-session-${remoteUrgentChild}`).click();
      await expect(win.getByRole("heading", { name: "Remote urgent child" })).toBeVisible();

      // Wire contract (#32/#33): zero 400/409s, no label_view on pinned=only, per-source IDs/revs.
      const badStatus = observedSessionRequests.filter(r => r.status === 400 || r.status === 409);
      expect(badStatus.map(r => `${r.status} ${r.url}`)).toEqual([]);
      const pinnedWithLabelView = observedSessionRequests.filter(
        r => r.params.get("pinned") === "only" && r.params.has("label_view")
      );
      expect(pinnedWithLabelView.map(r => r.url)).toEqual([]);
      const localFiltered = observedSessionRequests.filter(
        r => !r.isRemote && r.params.getAll("label").length > 0
      );
      const remoteFiltered = observedSessionRequests.filter(
        r => r.isRemote && r.params.getAll("label").length > 0
      );
      expect(localFiltered.length).toBeGreaterThan(0);
      expect(remoteFiltered.length).toBeGreaterThan(0);
      for (const req of localFiltered) {
        expect(req.params.getAll("label")).toEqual([localCat.ids.Urgent]);
        expect(req.params.get("label_catalog_revision")).toBe(localCat.revision);
      }
      for (const req of remoteFiltered) {
        expect(req.params.getAll("label")).toEqual([remoteCat.ids.Urgent]);
        expect(req.params.get("label_catalog_revision")).toBe(remoteCat.revision);
        expect(req.params.get("all_profiles")).toBeNull();
      }

      // Step 2: Compare merged vs per-computer counts across layouts, then clear filter.
      // Each matching thread has 1 root + 1 child (2 local + 2 remote = 4 matching sessions total).
      await expect(sidebar.getByTestId("session-sidebar-totals-idle")).toContainText("4");
      await chooseView("computers-separate");
      await expect(sidebar.locator('[data-computer-section="local"]')).toContainText("2");
      await expect(sidebar.locator(`[data-computer-section="${host.id}"]`)).toContainText("2");
      await expect(
        sidebar.locator(`[data-computer-section="local"] [data-session-id="${localUrgent}"]`)
      ).toBeVisible();
      await expect(
        sidebar.locator(`[data-computer-section="${host.id}"] [data-session-id="${remoteUrgent}"]`)
      ).toBeVisible();
      await chooseView("computers-together");
      await sidebar.getByTestId("session-sidebar-filter-clear").click();
      await expect(sidebar.getByTestId(`session-sidebar-session-${localNormal}`)).toBeVisible();
      await expect(sidebar.getByTestId(`session-sidebar-session-${remoteLow}`)).toBeVisible();

      // Step 3: Page in Together (Group by None + Sort by Priority) with real limit=2 paging.
      await chooseView("group-by-none");
      const labelSortRoute = (url: URL) =>
        (url.pathname === "/api/sessions" || url.pathname === `/c/${host.id}/api/sessions`) &&
        url.searchParams.get("sort") === "label" &&
        url.searchParams.get("pinned") === "exclude";
      await page.route(labelSortRoute, route => {
        if (route.request().method() !== "GET") return route.continue();
        const url = new URL(route.request().url());
        url.searchParams.set("limit", "2");
        return route.continue({ url: url.href });
      });
      await sidebar.getByTestId("session-sidebar-view-options-trigger").click();
      await page.getByTestId("session-sidebar-sort-labels").hover();
      await page.getByTestId("session-sidebar-sort-label-priority").click();
      await page.keyboard.press("Escape");
      await page.keyboard.press("Escape");
      await expect(page.getByTestId("session-sidebar-computers-together")).toHaveCount(0);
      const flat = sidebar.getByTestId("session-sidebar-together-flat");
      await expect(flat).toBeVisible();

      const loadMore = flat.getByTestId("session-sidebar-remote-load-more");
      const readLoadMoreState = (): Promise<"done" | "ready" | "loading"> =>
        loadMore.evaluateAll(nodes => {
          const button = nodes[0] as HTMLButtonElement | undefined;
          if (!button) return "done";
          return button.disabled || button.getAttribute("aria-disabled") === "true"
            ? "loading"
            : "ready";
        });
      for (let click = 0; click < 8; click++) {
        await expect.poll(readLoadMoreState).not.toBe("loading");
        if ((await readLoadMoreState()) === "done") break;
        await loadMore.click();
      }
      await expect(loadMore).toHaveCount(0);
      await page.unroute(labelSortRoute);

      const expectedRoots = [
        localUrgent,
        remoteUrgent,
        remoteHigh,
        localNormal,
        remoteLow,
        localMissing,
        remoteMissing,
      ];
      await expect
        .poll(async () => {
          const ids = await flat
            .locator('[data-slot="session-row-target"]')
            .evaluateAll(nodes => nodes.map(node => node.getAttribute("data-session-id") ?? ""));
          return expectedRoots.every(id => ids.includes(id));
        })
        .toBe(true);

      const orderedIds = await flat
        .locator('[data-slot="session-row-target"]')
        .evaluateAll(nodes => nodes.map(node => node.getAttribute("data-session-id") ?? ""));
      const rootPositions = new Map<string, number>();
      for (const id of expectedRoots) {
        const matches = orderedIds.filter(candidate => candidate === id);
        expect(matches).toHaveLength(1);
        rootPositions.set(id, orderedIds.indexOf(id));
      }
      // Verify 5-rank opposing-order merge: Urgent → High → Normal → Low → missing.
      const maxUrgent = Math.max(rootPositions.get(localUrgent)!, rootPositions.get(remoteUrgent)!);
      const highPos = rootPositions.get(remoteHigh)!;
      const normalPos = rootPositions.get(localNormal)!;
      const lowPos = rootPositions.get(remoteLow)!;
      const minMissing = Math.min(
        rootPositions.get(localMissing)!,
        rootPositions.get(remoteMissing)!
      );
      expect(maxUrgent).toBeLessThan(highPos);
      expect(highPos).toBeLessThan(normalPos);
      expect(normalPos).toBeLessThan(lowPos);
      expect(lowPos).toBeLessThan(minMissing);

      // Step 4: Rename ONLY remote Urgent -> Sev-1, verify split, select localUrgent,
      // disconnect host after Sev-1 arrives, verify cached read-only subset, partial totals,
      // selection after reload, and reconnect recovery.
      await flat.getByTestId(`session-sidebar-session-${localUrgent}`).click();
      await expect(win.getByRole("heading", { name: "Local urgent root" })).toBeVisible();

      const renameRes = await page.request.post(`${remote}/session-labels/edits`, {
        data: {
          op: "update_label",
          expected_revision: remoteCat.revision,
          label_id: remoteCat.ids.Urgent,
          name: "Sev-1",
        },
      });
      expect(renameRes.ok()).toBe(true);
      const localAfterRename = (await (await page.request.get("/api/session-labels")).json()) as {
        revision: string;
      };
      expect(localAfterRename.revision).toBe(localCat.revision);

      // Confirm split arrived in UI: both Urgent (local) and Sev-1 (remote) appear distinctly.
      await expect(flat.locator(`#session-label-marks-${remoteUrgent}`)).toContainText("Sev-1", {
        timeout: 25_000,
      });
      await sidebar.getByTestId("session-sidebar-filter-trigger").click();
      await page.getByRole("option", { name: "Labels", exact: true }).hover();
      await expect(panel).toBeVisible();
      await expect(panel.getByText("Urgent · This computer", { exact: true })).toBeVisible();
      await expect(panel.getByText(`Sev-1 · ${host.name}`, { exact: true })).toBeVisible();
      await page.keyboard.press("Escape");
      await page.keyboard.press("Escape");

      // Real disconnect via host UDS PATCH /api/remote { enabled: false }.
      await setHostRemoteEnabled(host.socket, false);
      await waitForComputerStatus(page, host.id, "offline");

      // Partial totals name the offline peer; cached remote subset remains visible & read-only.
      await expect(sidebar.getByTestId("session-sidebar-not-counted")).toContainText(host.name);
      const offlineRemoteRow = flat.locator('[data-slot="session-list-row"]', {
        has: page.locator(`[data-session-id="${remoteUrgent}"]`),
      });
      await expect(offlineRemoteRow).toBeVisible();
      await expect(offlineRemoteRow).toHaveAttribute("data-computer-offline", "true");
      await expect(offlineRemoteRow.locator(`#session-label-marks-${remoteUrgent}`)).toContainText(
        "Sev-1"
      );
      await expect(
        offlineRemoteRow.locator(`#session-label-marks-${remoteUrgent}`)
      ).not.toHaveAttribute("aria-haspopup", "dialog");

      // Reload while offline -> selected localUrgent entry and partial totals survive reload.
      await page.reload({ waitUntil: "domcontentloaded" });
      const reloadedWin = appWindow(page, "session");
      const reloadedSidebar = await sessionSidebar(reloadedWin);
      await expect(reloadedWin.getByRole("heading", { name: "Local urgent root" })).toBeVisible();
      await expect(reloadedSidebar.getByTestId("session-sidebar-not-counted")).toContainText(
        host.name
      );

      // Real reconnect via host UDS PATCH /api/remote { enabled: true } -> live recovery.
      await reconnectComputer(page, host.socket, host.id);
      await expect(reloadedSidebar.getByTestId("session-sidebar-not-counted")).toHaveCount(0);
      await expect(
        reloadedSidebar.getByTestId(`session-sidebar-session-${remoteUrgent}`)
      ).toBeVisible();
      await expect(reloadedSidebar.locator(`#session-label-marks-${remoteUrgent}`)).toContainText(
        "Sev-1"
      );

      expect(localChildReads).toEqual([]);

      // Only the child is archived. Both Together layouts must retain its active parent as context.
      const archive = await page.request.post(
        `/api/workspaces/${workspace}/sessions/${localUrgentChild}/archive?profile=default&stop=true`
      );
      expect(archive.ok()).toBe(true);
      await chooseView("group-by-label-priority");
      const archived = reloadedSidebar.getByTestId("session-sidebar-archived");
      await archived.click();
      await expect(archived).toHaveAttribute("aria-pressed", "true");
      const parentThread = reloadedSidebar
        .getByTestId("session-sidebar-together-label-sections")
        .getByTestId(`session-sidebar-thread-${localUrgent}`);
      await expect(parentThread).toBeVisible();
      await reloadedSidebar.getByTestId("session-sidebar-fold-trigger").click();
      await page.getByTestId("session-sidebar-fold-expanded").click();
      await expect(
        parentThread.getByTestId(`session-sidebar-session-${localUrgentChild}`)
      ).toBeVisible();
      await chooseView("group-by-none");
      await expect(flat.getByTestId(`session-sidebar-session-${localUrgentChild}`)).toBeVisible();
      await archived.click();
      await expect(archived).toHaveAttribute("aria-pressed", "false");
      await expect(flat).toBeVisible();

      // Step 5: Scope to remote computer and verify its own stored order (Low → High → Sev-1) is unchanged.
      await reloadedWin.getByTestId("computer-scope-trigger").click();
      await page.getByTestId(`computer-scope-item-${host.id}`).click();
      await expect(reloadedSidebar.locator(`[data-session-id="${remoteLow}"]`)).toBeVisible();
      await expect(reloadedSidebar.locator(`[data-session-id="${remoteHigh}"]`)).toBeVisible();
      await expect(reloadedSidebar.locator(`[data-session-id="${remoteUrgent}"]`)).toBeVisible();

      await reloadedSidebar.getByTestId("session-sidebar-view-options-trigger").click();
      await page.getByTestId("session-sidebar-sort-labels").hover();
      await page.getByTestId("session-sidebar-sort-label-priority").click();
      await page.keyboard.press("Escape");
      await page.keyboard.press("Escape");
      await expect(page.getByTestId("session-sidebar-sort-labels")).toHaveCount(0);

      await expect
        .poll(async () => {
          const ids = await reloadedSidebar
            .locator('[data-slot="session-row-target"]')
            .evaluateAll(nodes => nodes.map(node => node.getAttribute("data-session-id") ?? ""));
          const lowIdx = ids.indexOf(remoteLow);
          const highIdx = ids.indexOf(remoteHigh);
          const sev1Idx = ids.indexOf(remoteUrgent);
          const missingIdx = ids.indexOf(remoteMissing);
          return (
            lowIdx !== -1 &&
            highIdx !== -1 &&
            sev1Idx !== -1 &&
            missingIdx !== -1 &&
            lowIdx < highIdx &&
            highIdx < sev1Idx &&
            sev1Idx < missingIdx
          );
        })
        .toBe(true);
    } finally {
      await setHostRemoteEnabled(host.socket, true).catch(() => undefined);
    }
  });

  test("E2E-006 (linked): Kanban Together shared move, Create and move cancel/confirm, offline & denied targets, and Separate owner order", async ({
    page,
    lab,
  }) => {
    test.setTimeout(180_000);
    const host = lab.computers[0];
    const { workspace_id: workspace, target_project: project } = lab;
    if (!host?.id || !host.socket || !workspace || !project) {
      throw new Error("Linked Kanban E2E-006 requires linked computer and shared project.");
    }
    await page.goto("/", { waitUntil: "domcontentloaded" });
    await setGlobalScope(page, true);
    const remote = `/c/${host.id}/api`;
    const projectsRes = await page.request.get(`${remote}/workspaces`);
    expect(projectsRes.ok()).toBe(true);
    const { workspaces } = (await projectsRes.json()) as {
      workspaces: { id: string; root_dir: string }[];
    };
    const remoteWs = workspaces.find(item => item.root_dir === project);
    if (!remoteWs) throw new Error("Remote linked workspace not found.");

    // Local has [Urgent, High, Normal]; Remote has opposing [Low, High, Urgent] (missing Normal!).
    const localCat = await seedPriorityCatalog(page, "/api", ["Urgent", "High", "Normal"]);
    const remoteCat = await seedPriorityCatalog(page, remote, ["Low", "High", "Urgent"]);

    const localUrgent = await createLinkedSession(page, "/api", workspace, "Kanban local urgent", {
      labelId: localCat.ids.Urgent,
      catRev: localCat.revision,
    });
    const localNormal = await createLinkedSession(page, "/api", workspace, "Kanban local normal", {
      labelId: localCat.ids.Normal,
      catRev: localCat.revision,
    });
    const remoteUrgent = await createLinkedSession(
      page,
      remote,
      remoteWs.id,
      "Kanban remote urgent",
      {
        labelId: remoteCat.ids.Urgent,
        catRev: remoteCat.revision,
      }
    );
    const remoteLow = await createLinkedSession(page, remote, remoteWs.id, "Kanban remote low", {
      labelId: remoteCat.ids.Low,
      catRev: remoteCat.revision,
    });

    const originalDevice = await readControllerDeviceScopes(host.socket, lab.controller.device_id);

    try {
      await page.goto("/sessions", { waitUntil: "domcontentloaded" });
      const win = appWindow(page, "session");
      await win
        .getByRole("group", { name: "View" })
        .getByRole("button", { name: "Kanban" })
        .click();
      await expect(win.getByTestId("sessions-board")).toBeVisible();

      // Switch Kanban to Together + Priority columns.
      await win.getByTestId("sessions-board-view-options-trigger").click();
      await page.getByTestId("sessions-board-computers-together").click();
      await page.keyboard.press("Escape");
      await win.getByTestId("sessions-board-view-options-trigger").click();
      await page.getByTestId("sessions-board-columns-label-priority").click();
      await page.keyboard.press("Escape");

      const urgentCol = win.getByTestId(`board-label-column-${localCat.ids.Urgent}`);
      const highCol = win.getByTestId(`board-label-column-${localCat.ids.High}`);
      const normalCol = win.getByTestId(`board-label-column-${localCat.ids.Normal}`);
      await expect(urgentCol.getByTestId(`board-label-card-${localUrgent}`)).toBeVisible();
      await expect(urgentCol.getByTestId(`board-label-card-${remoteUrgent}`)).toBeVisible();
      await expect(normalCol.getByTestId(`board-label-card-${localNormal}`)).toBeVisible();
      await expect(win.getByTestId(`board-label-column-count-${localCat.ids.Urgent}`)).toHaveText(
        "2"
      );
      await expect(win.getByTestId(`board-label-column-count-${localCat.ids.High}`)).toHaveText(
        "0"
      );
      await expect(win.getByTestId(`board-label-column-count-${localCat.ids.Normal}`)).toHaveText(
        "1"
      );

      // Step 1: Shared move of remoteUrgent from Urgent -> shared High (no catalog mutation).
      await win.getByTestId(`board-label-card-move-${remoteUrgent}`).click();
      await page
        .getByTestId(`board-label-card-move-${remoteUrgent}-to-${localCat.ids.High}`)
        .click();
      await expect(highCol.getByTestId(`board-label-card-${remoteUrgent}`)).toBeVisible();
      await expect(win.getByTestId(`board-label-column-count-${localCat.ids.Urgent}`)).toHaveText(
        "1"
      );
      await expect(win.getByTestId(`board-label-column-count-${localCat.ids.High}`)).toHaveText(
        "1"
      );
      const remoteMembershipAfterHigh = (await (
        await page.request.get(
          `${remote}/workspaces/${remoteWs.id}/sessions/${remoteUrgent}/labels`
        )
      ).json()) as { label_ids: string[] };
      expect(remoteMembershipAfterHigh.label_ids).toEqual([remoteCat.ids.High]);
      const remoteCatAfterHigh = (await (
        await page.request.get(`${remote}/session-labels`)
      ).json()) as { revision: string };
      expect(remoteCatAfterHigh.revision).toBe(remoteCat.revision);
      const localCatAfterHigh = (await (await page.request.get("/api/session-labels")).json()) as {
        revision: string;
      };
      expect(localCatAfterHigh.revision).toBe(localCat.revision);

      // Step 2: Cancel Create and move for missing Normal -> 0 remote catalog/membership writes.
      await win.getByTestId(`board-label-card-move-${remoteUrgent}`).click();
      await page
        .getByTestId(`board-label-card-move-${remoteUrgent}-to-${localCat.ids.Normal}`)
        .click();
      await expect(
        page.getByText(new RegExp(`Create Normal on .* and move this session\\?`, "i"))
      ).toBeVisible();
      await page.getByRole("button", { name: /^Cancel$/i }).click();
      const remoteAfterCancel = (await (
        await page.request.get(`${remote}/session-labels`)
      ).json()) as { revision: string; labels: Array<{ name: string }> };
      expect(remoteAfterCancel.revision).toBe(remoteCat.revision);
      expect(remoteAfterCancel.labels.some(l => l.name === "Normal")).toBe(false);
      await expect(highCol.getByTestId(`board-label-card-${remoteUrgent}`)).toBeVisible();

      // Step 3: Confirm Create and move -> remote gains Normal, membership & totals update, local untouched.
      await win.getByTestId(`board-label-card-move-${remoteUrgent}`).click();
      await page
        .getByTestId(`board-label-card-move-${remoteUrgent}-to-${localCat.ids.Normal}`)
        .click();
      await page.getByRole("button", { name: /Create and move/i }).click();
      await expect(normalCol.getByTestId(`board-label-card-${remoteUrgent}`)).toBeVisible();
      await expect(win.getByTestId(`board-label-column-count-${localCat.ids.High}`)).toHaveText(
        "0"
      );
      await expect(win.getByTestId(`board-label-column-count-${localCat.ids.Normal}`)).toHaveText(
        "2"
      );

      const remoteAfterCreate = (await (
        await page.request.get(`${remote}/session-labels`)
      ).json()) as { revision: string; labels: Array<{ id: string; name: string }> };
      const remoteNormalLabel = remoteAfterCreate.labels.find(l => l.name === "Normal");
      expect(remoteNormalLabel).toBeTruthy();
      expect(remoteAfterCreate.revision).not.toBe(remoteCat.revision);
      const remoteMembershipAfterNormal = (await (
        await page.request.get(
          `${remote}/workspaces/${remoteWs.id}/sessions/${remoteUrgent}/labels`
        )
      ).json()) as { label_ids: string[] };
      expect(remoteMembershipAfterNormal.label_ids).toEqual([remoteNormalLabel!.id]);
      const localAfterCreate = (await (await page.request.get("/api/session-labels")).json()) as {
        revision: string;
      };
      expect(localAfterCreate.revision).toBe(localCat.revision);

      // Step 4: Offline destination -> remote card becomes read-only/non-draggable, 0 mutations.
      await setHostRemoteEnabled(host.socket, false);
      await waitForComputerStatus(page, host.id, "offline");
      await expect(win.getByTestId(`board-label-card-move-${remoteUrgent}`)).toHaveCount(0);
      await expect(win.getByTestId(`board-label-card-${remoteUrgent}`)).toHaveAttribute(
        "draggable",
        "false"
      );
      await reconnectComputer(page, host.socket, host.id);
      await expect(win.getByTestId(`board-label-card-move-${remoteUrgent}`)).toBeVisible();

      // Step 5: Switch Kanban to Separate -> each computer band restores its own stored column order!
      await win.getByTestId("sessions-board-view-options-trigger").click();
      await page.getByTestId("sessions-board-computers-separate").click();
      await page.keyboard.press("Escape");

      const localBand = win.getByTestId("sessions-board-label-band-local");
      const remoteBand = win.getByTestId(`sessions-board-label-band-${host.id}`);
      await expect(localBand).toBeVisible();
      await expect(remoteBand).toBeVisible();

      const localHeadings = await localBand.locator("section header h3").allTextContents();
      const remoteHeadings = await remoteBand.locator("section header h3").allTextContents();
      expect(localHeadings).toEqual(["Urgent", "High", "Normal", "No Priority"]);
      expect(remoteHeadings).toEqual(["Low", "High", "Urgent", "Normal", "No Priority"]);

      // Step 5b: Switch Kanban to Together + Status columns (default Group by: Project) + Sort by Priority ->
      // verify live `label_view=rows` wire-to-card projection renders local and remote cards with zero retry error.
      const viewOptionsTrigger = win.getByTestId("sessions-board-view-options-trigger");
      const openViewOptions = async () => {
        if ((await viewOptionsTrigger.getAttribute("aria-expanded")) !== "true") {
          await viewOptionsTrigger.click();
        }
        await expect(viewOptionsTrigger).toHaveAttribute("aria-expanded", "true");
      };
      const closeViewOptions = async () => {
        for (let i = 0; i < 2; i += 1) {
          if ((await viewOptionsTrigger.getAttribute("aria-expanded")) !== "true") break;
          await page.keyboard.press("Escape");
        }
        await expect(viewOptionsTrigger).toHaveAttribute("aria-expanded", "false");
      };

      await openViewOptions();
      await page.getByTestId("sessions-board-computers-together").click();
      await closeViewOptions();
      await openViewOptions();
      await page.getByTestId("sessions-board-columns-status").click();
      await closeViewOptions();
      await openViewOptions();
      await page.getByTestId("sessions-board-sort-labels").hover();
      await page.getByTestId("sessions-board-sort-label-priority").click();
      await closeViewOptions();

      await expect(win.getByTestId(`session-board-card-${localUrgent}`)).toBeVisible();
      await expect(win.getByTestId(`session-board-card-${remoteUrgent}`)).toBeVisible();
      await expect(win.getByRole("button", { name: /^Retry$/i })).toHaveCount(0);

      // Step 5c: Switch to Group by: None while keeping Together + Status + Sort by Priority ->
      // also prove the flat Together board reader renders local and remote cards with zero retry error.
      await openViewOptions();
      await page.getByTestId("sessions-board-group-by-none").click();
      await closeViewOptions();

      await expect(win.getByTestId(`session-board-card-${localUrgent}`)).toBeVisible();
      await expect(win.getByTestId(`session-board-card-${remoteUrgent}`)).toBeVisible();
      await expect(win.getByRole("button", { name: /^Retry$/i })).toHaveCount(0);

      // Return to Priority columns for Step 6 (denied source).
      await openViewOptions();
      await page.getByTestId("sessions-board-columns-label-priority").click();
      await closeViewOptions();
      await expect(win.getByTestId(`board-label-card-${remoteUrgent}`)).toBeVisible();
      await expect(win.getByTestId(`board-label-card-${remoteLow}`)).toBeVisible();

      // Step 6: Denied source (_uiux.md:80) -> remove sessions:operate on host UDS.
      // Verify previously visible remote cards, cached matches, counts, and menu options disappear
      // and stay gone when status becomes connected without session access, while local stays usable.

      const deniedScopes = originalDevice.scopes.filter(scope => scope !== "sessions:operate");
      await setHostDeviceScopes(host.socket, originalDevice.deviceId, deniedScopes);

      // Wait until the controller reports connected without sessions:operate (#55/#56).
      await expect
        .poll(
          async () => {
            const res = await page.request.get("/api/computers");
            if (!res.ok()) return "error";
            const body = (await res.json()) as {
              computers?: Array<{ id: string; status: string; scopes?: string[] }>;
            };
            const peer = body.computers?.find(item => item.id === host.id);
            if (!peer) return "missing";
            return peer.status === "connected" && !(peer.scopes ?? []).includes("sessions:operate")
              ? "connected-denied"
              : peer.status;
          },
          { timeout: 20_000, intervals: [200, 400, 600] }
        )
        .toBe("connected-denied");

      // Remote cards, remote-only Low column, and remote counts disappear and stay gone!
      await expect(win.getByTestId(`board-label-card-${remoteUrgent}`)).toHaveCount(0);
      await expect(win.getByTestId(`board-label-card-${remoteLow}`)).toHaveCount(0);
      await expect(win.getByTestId(`board-label-column-${remoteCat.ids.Low}`)).toHaveCount(0);
      await expect(win.getByTestId(`board-label-column-count-${localCat.ids.Urgent}`)).toHaveText(
        "1"
      );
      await expect(win.getByTestId(`board-label-column-count-${localCat.ids.Normal}`)).toHaveText(
        "1"
      );

      // Local results remain usable (move localUrgent -> High succeeds while peer is denied).
      await win.getByTestId(`board-label-card-move-${localUrgent}`).click();
      await page
        .getByTestId(`board-label-card-move-${localUrgent}-to-${localCat.ids.High}`)
        .click();
      await expect(highCol.getByTestId(`board-label-card-${localUrgent}`)).toBeVisible();

      // Switch to List and confirm cached remote rows & remote-only Low filter option stay gone.
      await win.getByRole("group", { name: "View" }).getByRole("button", { name: "List" }).click();
      const deniedSidebar = await sessionSidebar(win);
      await expect(
        deniedSidebar.getByTestId(`session-sidebar-session-${localUrgent}`)
      ).toBeVisible();
      await expect(
        deniedSidebar.getByTestId(`session-sidebar-session-${remoteUrgent}`)
      ).toHaveCount(0);
      await expect(deniedSidebar.getByTestId(`session-sidebar-session-${remoteLow}`)).toHaveCount(
        0
      );
      await deniedSidebar.getByTestId("session-sidebar-filter-trigger").click();
      await page.getByRole("option", { name: "Labels", exact: true }).hover();
      const deniedFilterPanel = page.getByTestId("session-label-filter-panel");
      await expect(deniedFilterPanel).toBeVisible();
      await expect(
        deniedFilterPanel.getByText("Urgent · This computer", { exact: true })
      ).toBeVisible();
      await expect(deniedFilterPanel.getByText("Urgent", { exact: true })).toHaveCount(0);
      await expect(deniedFilterPanel.getByText(/^Low(\s·\s.*)?$/)).toHaveCount(0);
      await page.keyboard.press("Escape");
      await page.keyboard.press("Escape");

      // Verify remote catalog & membership stayed untouched over host UDS.
      const hostCatAfterDenied = await hostUdsJson<{ revision: string }>(
        host.socket,
        "GET",
        "/api/session-labels"
      );
      expect(hostCatAfterDenied.data.revision).toBe(remoteAfterCreate.revision);
      const hostMemAfterDenied = await hostUdsJson<{ label_ids: string[] }>(
        host.socket,
        "GET",
        `/api/workspaces/${remoteWs.id}/sessions/${remoteUrgent}/labels`
      );
      expect(hostMemAfterDenied.data.label_ids).toEqual([remoteNormalLabel!.id]);
    } finally {
      await setHostDeviceScopes(host.socket, originalDevice.deviceId, originalDevice.scopes).catch(
        () => undefined
      );
      await setHostRemoteEnabled(host.socket, true).catch(() => undefined);
    }
  });
});

test.describe("Device revocation", () => {
  test.use({ scenario: "revoke-device" });

  test("E2E-007 revoke the second CLI device and observe device_revoked within 3 s", async ({
    page,
    lab,
  }) => {
    const device = lab.cli_controller;
    if (!device) throw new Error("The scenario has no second CLI controller.");
    const host = lab.computers[0].name;
    expect((await cliComputerStatus(lab, host)).status).toBe("connected");

    const settings = await openSettings(page, "account");
    const row = settings
      .getByTestId("account-devices")
      .locator(`[data-device-id="${device.device_id}"]`);
    await expect(row.getByText("CLI", { exact: true })).toBeVisible();
    await row.getByRole("button", { name: "Revoke" }).click();
    const acknowledged = page.waitForResponse(
      response =>
        response.request().method() === "DELETE" &&
        new URL(response.url()).pathname === `/api/account/devices/${device.device_id}`
    );
    const confirm = page.getByRole("alertdialog").or(page.getByRole("dialog"));
    await confirm.getByRole("button", { name: "Revoke device" }).click();
    expect((await acknowledged).status()).toBe(204);
    const deadline = performance.now() + 3_000;

    await expect
      .poll(
        async () => {
          const status = await cliComputerStatus(lab, host);
          return performance.now() <= deadline ? (status.diagnosis?.code ?? status.code) : "late";
        },
        { timeout: 3_000, intervals: [50, 100, 200] }
      )
      .toBe("device_revoked");
    await expect(row).toBeHidden();
  });
});

test.describe("Remote session terminal and files", () => {
  test.use({ scenario: "remote-session" });

  test("A sessions-only grant can switch agents and continue a remote session", async ({
    page,
    lab,
  }) => {
    const host = lab.computers[0];
    const { session_title: title, session_id: id, workspace_id: workspace } = lab;
    if (!host?.id || !host.socket || !title || !id || !workspace) {
      throw new Error(
        "The remote operator fixture needs a named project session and a linked host."
      );
    }
    const account = await hostUdsJson<{ device: { admin: boolean } }>(
      host.socket,
      "GET",
      "/api/account"
    );
    expect(account.status).toBe(200);
    expect(account.data.device.admin).toBe(true);
    const original = await readControllerDeviceScopes(host.socket, lab.controller.device_id);
    expect(original.admin).toBe(false);
    expect(original.scopes).toContain("settings:write");
    const remote = `/c/${host.id}/api`;
    const computerPath = `/api/computers/${host.id}`;
    const waitForScopes = async (scopes: readonly string[]) => {
      await expect
        .poll(
          async () => {
            const response = await page.request.get(computerPath);
            if (!response.ok()) return null;
            const computer = (await response.json()) as { status: string; scopes: string[] };
            return computer.status === "connected" ? [...computer.scopes].sort() : null;
          },
          { timeout: 20_000 }
        )
        .toEqual([...scopes].sort());
    };
    const sessionScopes = ["sessions:operate"];
    await setHostDeviceScopes(host.socket, original.deviceId, sessionScopes);
    try {
      await waitForScopes(sessionScopes);
      expect((await page.request.get(`${remote}/agents`)).status()).toBe(403);
      expect((await page.request.get(`${remote}/agent-instances`)).status()).toBe(403);
      await page.goto("/sessions", { waitUntil: "domcontentloaded" });
      const session = appWindow(page, "session");
      const sidebar = await sessionSidebar(session);
      const rows = sidebar.locator(`[data-slot="session-list-row"][data-computer-id="${host.id}"]`);
      await rows.filter({ hasText: title }).click();
      const ui = sessionWindowSelectors(session, page);
      const agent = session.getByTestId("session-composer-agent-select");
      const continueWith = async (
        source: string,
        target: string,
        submit: () => Promise<void>,
        message?: string
      ) => {
        const path = `${remote}/workspaces/${workspace}/sessions/${source}/continue`;
        const [response] = await Promise.all([
          page.waitForResponse(
            res => res.request().method() === "POST" && new URL(res.url()).pathname === path
          ),
          submit(),
        ]);
        expect(response.ok()).toBe(true);
        expect(response.request().postDataJSON()).toMatchObject({
          agent_name: target,
          ...(message ? { message } : {}),
        });
        const result = (await response.json()) as { session: { id: string } };
        expect(result).toMatchObject({
          derived: { source_session_id: source },
          session: { agent_name: target, workspace_id: workspace },
        });
        expect(result.session.id).not.toBe(source);
        await expect(session).toHaveAttribute(
          "data-instance-key",
          `${host.id}:${result.session.id}`
        );
        await expect(agent).toContainText(humanizeAgentSlug(target));
        return result.session.id;
      };

      await agent.click();
      await page.getByTestId("agent-command-item-remote-reviewer").click();
      await expect(session.getByTestId("session-composer-agent-switch-note")).toBeVisible();
      await ui.composerTextarea.fill("echo");
      const childId = await continueWith(
        id,
        "remote-reviewer",
        () => ui.composerSendButton.click(),
        "echo"
      );
      await expect(session.getByText("echo from testhost", { exact: true })).toBeVisible();

      await rows.filter({ has: page.getByTestId(`session-row-actions-${childId}`) }).hover();
      await ui.sessionRowActions(childId).click();
      await ui.sessionRowMenuItem("derive", childId).click();
      await ui.sessionRowMenuItem("continue", childId).click();
      const dialog = page.getByTestId("session-continue-dialog");
      await dialog.getByTestId("session-continue-agent-select").click();
      await page.getByTestId("agent-command-item-ssh-fixture-agent").click();
      await continueWith(childId, "ssh-fixture-agent", () =>
        dialog.getByTestId("session-continue-submit").click()
      );
      await expect(dialog).toBeHidden();
    } finally {
      await setHostDeviceScopes(host.socket, original.deviceId, original.scopes);
      // A wider grant keeps the narrow connection valid. Reconnect to request a new grant.
      for (const enabled of [false, true]) {
        const response = await page.request.patch(computerPath, { data: { enabled } });
        expect(response.status()).toBe(200);
        expect(await response.json()).toMatchObject({ id: host.id, enabled });
      }
      await waitForScopes(original.scopes);
    }
  });

  test("E2E-004 open Terminal and Files on a remote session", async ({ page, lab }) => {
    const host = lab.computers[0];
    const {
      session_title: title,
      hostname,
      project_file: projectFile,
      project_file_content: projectFileContent,
    } = lab;
    if (!host.id || !title || !hostname || !projectFile || !projectFileContent) {
      throw new Error("The remote-session scenario did not seed required fixture fields.");
    }

    await page.goto("/sessions", { waitUntil: "domcontentloaded" });
    const session = appWindow(page, "session");
    await expect(session).toBeVisible();
    const sidebar = await sessionSidebar(session);
    const remoteRow = sidebar
      .locator(`[data-slot="session-list-row"][data-computer-id="${host.id}"]`)
      .filter({ hasText: title });
    await expect(remoteRow).toBeVisible({ timeout: 20_000 });
    await remoteRow.click();

    const ui = sessionWindowSelectors(session);
    const details = await ui.openSessionDetails();
    await expect(details.getByTestId(`session-computer-chip-${host.id}`)).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(details).toBeHidden();
    const sessionWindowId = await windowID(session);

    const sessionActions = page.getByRole("menu", { name: "Session actions" });
    await session.getByTestId("session-actions-trigger").click();
    await sessionActions.getByTestId("session-remote-terminal-action").click();
    const terminal = appWindow(page, "terminal");
    await expect(terminal).toBeVisible();
    const log = terminal.locator('[role="log"]:visible').last();
    await expect(log).toBeVisible({ timeout: 20_000 });
    await expect(log).toHaveAttribute("data-readonly", "false", { timeout: 20_000 });
    await log.click();
    await page.keyboard.type("uname -n");
    await page.keyboard.press("Enter");
    await expect(log).toContainText(hostname, { timeout: 15_000 });

    await page
      .getByTestId("os-tab-bar")
      .locator(`[role="tab"][data-lead-window-id="${sessionWindowId}"]`)
      .click();
    await expect(session).toBeVisible();

    await session.getByTestId("session-actions-trigger").click();
    await sessionActions.getByTestId("session-remote-files-action").click();
    const files = appWindow(page, "files");
    await expect(files).toBeVisible();
    const tree = files.getByTestId("files-tree");
    await expect(tree).toBeVisible({ timeout: 20_000 });
    await tree.locator(`[data-type="item"][data-item-path="${projectFile}"]`).click();
    await expect(files.getByTestId("file-viewer-header")).toContainText(projectFile);
    await expect(files.getByTestId("file-viewer")).toContainText(projectFileContent, {
      timeout: 15_000,
    });
  });
});

test.describe("Hosted browser", () => {
  test.use({ scenario: "hosted-browser" });

  test("E2E-006 open a computer from a hosted browser, stream a live turn, and revoke within 3 s", async ({
    page,
    lab,
  }) => {
    const { session_id: sessionID, session_title: title, edge_port: edgePort } = lab;
    if (!sessionID || !title || !edgePort) {
      throw new Error("The hosted-browser scenario requires a seeded session and TLS edge port.");
    }

    // Context 1 (desktop host): turn on Hosted route and wait until ready.
    const settings = await openSettings(page, "computers");
    const thisComputer = settings.getByTestId("computers-this-computer");
    await thisComputer.getByRole("switch", { name: "Hosted route" }).click();
    await expect(thisComputer.getByText("Hosted route ready", { exact: true })).toBeVisible({
      timeout: 30_000,
    });
    const hostLabel = await thisComputer
      .locator("span.font-mono")
      .filter({ hasText: /\.compozy\.run$/ })
      .first()
      .textContent();
    const hostname = hostLabel?.trim() ?? "";
    expect(hostname).toMatch(/^[a-z0-9-]+\.compozy\.run$/);

    // Context 2 (remote browser): resolve cloud.compozy.com and *.compozy.run to the fixture edge.
    const hostedBrowser = await chromium.launch({
      args: [
        `--host-resolver-rules=MAP cloud.compozy.com 127.0.0.1:${edgePort}, MAP *.compozy.run 127.0.0.1:${edgePort}, MAP * ~NOTFOUND`,
        "--ignore-certificate-errors",
        "--no-proxy-server",
      ],
    });
    try {
      const desktopViewport = { width: 1280, height: 800 };
      const hostedContext = await hostedBrowser.newContext({
        ignoreHTTPSErrors: true,
        viewport: desktopViewport,
      });
      const hostedPage = await hostedContext.newPage();

      await hostedPage.goto(`https://${hostname}/`, { waitUntil: "domcontentloaded" });
      await expect(hostedPage.getByRole("heading", { name: "Sign in to CompozyOS" })).toBeVisible();
      await hostedPage.getByRole("button", { name: /Continue with Google/i }).click();

      await expect(hostedPage.getByTestId("root-shell")).toBeVisible({ timeout: 30_000 });
      await hostedPage.goto(`https://${hostname}/sessions`, { waitUntil: "domcontentloaded" });
      const hostedSession = appWindow(hostedPage, "session");
      const sidebar = await sessionSidebar(hostedSession);
      await sidebar
        .locator('[data-slot="session-list-row"]')
        .filter({ hasText: title })
        .first()
        .click();

      // Prompt the session via the host CLI and assert the live transcript line streams in.
      await cliSessionPrompt(lab, sessionID, "echo");
      await expect(hostedSession.getByText("echo from testhost", { exact: true })).toBeVisible({
        timeout: 15_000,
      });

      // Verify the installable PWA manifest on the hosted origin.
      const manifest = await hostedPage.evaluate(async () => {
        const response = await fetch("/manifest.webmanifest");
        const body = (await response.json()) as { display?: string };
        return { status: response.status, display: body.display };
      });
      expect(manifest).toEqual({ status: 200, display: "standalone" });

      const phone = hostedPage.getByTestId("hosted-phone-app");
      const phoneRow = phone.getByTestId("phone-sessions-list").getByText(title, { exact: true });
      const phoneViewport = { width: 390, height: 844 };

      // Reopen the controller's account page for a fresh device list on each side of Retry.
      const signedInBrowserRow = async () => {
        const account = await openSettings(page, "account");
        await expect(
          account.getByTestId("account-identity").getByText(lab.email, { exact: true })
        ).toBeVisible();
        const row = account
          .getByTestId("account-devices")
          .locator('[data-device-id]:not([data-this-device="true"])')
          .filter({ has: page.getByText("Browser", { exact: true }) });
        await expect(row).toHaveCount(1, { timeout: 15_000 });
        await expect(row).toBeVisible({ timeout: 15_000 });
        return row;
      };
      const beforeRetry = await signedInBrowserRow();
      const browserDeviceId = await beforeRetry.getAttribute("data-device-id");
      if (!browserDeviceId) throw new Error("Browser device row did not expose data-device-id.");

      await test.step("Retry a failed phone module load in the signed-in browser", async () => {
        const isPhoneModule = (url: URL) =>
          url.origin === `https://${hostname}` &&
          /^\/assets\/hosted-phone-app-[^/]+\.js$/.test(url.pathname);
        await hostedPage.route(isPhoneModule, route => route.abort("failed"), { times: 1 });
        const [failed] = await Promise.all([
          hostedPage.waitForEvent("requestfailed", request =>
            isPhoneModule(new URL(request.url()))
          ),
          hostedPage.setViewportSize(phoneViewport),
        ]);
        await expect(
          hostedPage.getByText("This screen didn't load. Reload to try again.", { exact: true })
        ).toBeVisible();
        await expect(hostedPage.getByTestId("root-shell")).toHaveCount(0);

        const [moduleResponse] = await Promise.all([
          hostedPage.waitForResponse(response => response.url() === failed.url()),
          hostedPage.waitForEvent("domcontentloaded"),
          hostedPage.getByRole("button", { name: "Retry", exact: true }).click(),
        ]);
        expect(moduleResponse.ok()).toBe(true);
        await expect(phoneRow).toBeVisible();
      });
      const browserRow = await signedInBrowserRow();
      await expect(browserRow).toHaveAttribute("data-device-id", browserDeviceId);

      // Exercise a successful desktop resize in a fresh document with no resolved lazy import.
      await hostedPage.setViewportSize(desktopViewport);
      await hostedPage.reload({ waitUntil: "domcontentloaded" });
      await expect(hostedPage.getByTestId("root-shell")).toBeVisible();
      await hostedPage.setViewportSize(phoneViewport);
      await expect(phoneRow).toBeVisible();
      await expect(hostedPage.getByTestId("root-shell")).toHaveCount(0);
      await hostedPage.reload({ waitUntil: "domcontentloaded" });
      await phoneRow.click();
      await expect(phone.getByTestId("phone-session-view")).toBeVisible();
      await expect(phone.getByText("echo from testhost", { exact: true })).toBeVisible();
      await hostedPage.setViewportSize(desktopViewport);
      await expect(hostedPage.getByTestId("root-shell")).toBeVisible();
      await expect(phone).toHaveCount(0);

      // Revoke the browser identified before Retry.
      await browserRow.getByRole("button", { name: "Revoke" }).click();
      const revoked = page.waitForResponse(
        response =>
          response.request().method() === "DELETE" &&
          new URL(response.url()).pathname === `/api/account/devices/${browserDeviceId}`
      );
      const confirm = page.getByRole("alertdialog").or(page.getByRole("dialog"));
      await confirm.getByRole("button", { name: "Revoke device" }).click();
      expect((await revoked).status()).toBe(204);

      // Context 2: transitions to device_removed within 3 s.
      await expect(
        hostedPage.getByRole("heading", { name: "This device was removed from your account" })
      ).toBeVisible({ timeout: 3_000 });
    } finally {
      await hostedBrowser.close();
    }
  });
});

test.describe("Free limit upgrade", () => {
  test.use({ scenario: "free-upgrade" });

  test("E2E-008 stop at Checking your plan on Free, upgrade via Stripe Checkout, and proceed with the SSH add", async ({
    page,
    context,
    lab,
  }) => {
    await installStripeCheckout(context, lab.stripe_url);
    const host = lab.computers[0];
    const settings = await openSettings(page, "computers");
    await settings.getByTestId("computers-add-button").click();

    const dialog = page.getByRole("dialog", { name: "Add computer" });
    await dialog.getByRole("radio", { name: /^SSH/ }).click();
    await dialog.locator("#add-computer-ssh-host").click();
    await page.getByRole("option", { name: new RegExp(host.name) }).click();
    await dialog.getByRole("button", { name: "Add computer", exact: true }).click();

    // Stops at Checking your plan before touching the second host (US-003 AC-1 / EC-3).
    await expect(dialog.getByText("Checking your plan")).toBeVisible();
    await expect(dialog.getByText(/Free includes 1 remote computer/i).first()).toBeVisible();

    // Open the U9 Upgrade sheet with annual preselected (US-002 AC-1).
    const dialogLayer = await dialog.evaluate(node => Number(getComputedStyle(node).zIndex));
    await dialog.getByRole("button", { name: /Upgrade/i }).click();
    const sheet = page.getByTestId("account-upgrade-sheet");
    await expect(sheet).toBeVisible();
    const sheetLayer = await sheet.evaluate(node => Number(getComputedStyle(node).zIndex));
    expect(sheetLayer).toBeGreaterThan(dialogLayer);
    await expect(sheet.getByRole("radio", { name: /Pro annual/ })).toBeChecked();
    await expect(
      sheet.getByText("Prices in USD. Plus applicable taxes, calculated at checkout.")
    ).toBeVisible();

    // Continue to checkout opens fake Stripe Checkout in a new browser tab.
    const checkoutTabPromise = context.waitForEvent("page");
    await sheet.getByRole("button", { name: "Continue to checkout" }).click();
    await expect(sheet).toHaveAttribute("data-phase", "waiting");
    await expect(sheet.getByText("Waiting for checkout…")).toBeVisible();

    const checkoutTab = await checkoutTabPromise;
    await expect(checkoutTab).toHaveURL(/\/fixture-checkout\//);
    await checkoutTab.getByRole("button", { name: "Complete payment" }).click();

    // Account stream completes checkout with remote access off (US-002 AC-2 / AC-5).
    await expect(sheet).toHaveAttribute("data-phase", "done", { timeout: 10_000 });
    await expect(sheet.getByText("You're on Pro").first()).toBeVisible();
    if (!checkoutTab.isClosed()) {
      await checkoutTab.close();
    }
    await sheet.getByRole("button", { name: "Done", exact: true }).click();
    await expect(sheet).toBeHidden();

    // Add computer retries past Checking your plan and completes SSH setup.
    await expect(dialog.getByText("Trust this host?")).toBeVisible({ timeout: 20_000 });
    await dialog.getByRole("button", { name: "Trust and continue" }).click();
    await dialog.getByRole("button", { name: `Open ${host.name}` }).click({ timeout: 45_000 });
    const computer = settings
      .getByTestId("computers-list")
      .locator("[data-computer-id]")
      .filter({ has: page.getByText(host.name, { exact: true }) })
      .filter({ hasText: "via SSH" });
    await expect(computer).toContainText("Connected");

    // Settings → Account shows Pro and Manage billing without a reload.
    const accountSettings = await openSettings(page, "account");
    await expect(
      accountSettings.getByTestId("account-identity").getByText("Pro", { exact: true })
    ).toBeVisible();
    await expect(accountSettings.getByRole("button", { name: "Manage billing" })).toBeVisible();
  });
});

test.describe("Mandatory sign-in first run", () => {
  test.use({ scenario: "sign-in-first-run" });

  test("E2E-010 fresh home shows U0, completes Google sign-in with marketing consent, and opens the app shell", async ({
    page,
    context,
    lab,
  }) => {
    await installPurchaseTurnstile(context);
    await page.goto("/", { waitUntil: "domcontentloaded" });
    await expect(page).toHaveURL(/\/sign-in/);
    await expect(page.getByRole("heading", { name: "Sign in to CompozyOS" })).toBeVisible();
    await expect(page.getByTestId("os-desktop")).toHaveCount(0);

    const consent = page.getByRole("checkbox", { name: "Email me product news and offers" });
    await consent.click();
    await expect(consent).toBeChecked();

    const loginPromise = page.waitForResponse(
      response =>
        new URL(response.url()).pathname === "/api/account/login" &&
        response.request().method() === "POST"
    );
    const activationTabPromise = context.waitForEvent("page");
    await page.getByRole("button", { name: "Continue with Google" }).click();

    const loginResponse = await loginPromise;
    expect(loginResponse.ok()).toBe(true);
    const { user_code: userCode } = (await loginResponse.json()) as { user_code: string };
    expect(userCode).toBeTruthy();

    await expect(page.locator('[data-slot="sign-in-verification-code"]')).toContainText(userCode);

    const activationTab = await activationTabPromise;
    await expect(activationTab.getByText(userCode)).toBeVisible({ timeout: 15_000 });
    await activationTab.getByRole("button", { name: "Continue with Google" }).click();
    await expect(activationTab.getByRole("heading")).toHaveText(
      "You're signed in. Return to CompozyOS."
    );
    await activationTab.close();

    await expect(page).not.toHaveURL(/\/sign-in/, { timeout: 20_000 });
    await expect(page.getByTestId("os-desktop")).toBeVisible({ timeout: 20_000 });

    await cliOnboardingComplete(lab);
    const settings = await openSettings(page, "account");
    await expect(
      settings.getByTestId("account-email").getByRole("switch", { name: "Product news and offers" })
    ).toBeChecked({ timeout: 15_000 });
  });
});

test.describe("Signed-in account and sign out", () => {
  test.use({ scenario: "sign-in-sign-out" });

  test("Remote access links a signed-in computer and can be turned off and on", async ({
    page,
  }) => {
    const initial = await page.request.get("/api/remote");
    expect(initial.ok()).toBe(true);
    expect((await initial.json()).computer_id).toBeFalsy();

    const settings = await openSettings(page, "computers");
    const toggle = settings.getByRole("switch", { name: "Remote access", exact: true });
    await expect(toggle).not.toBeChecked();
    await toggle.click();
    await expect(toggle).toBeChecked();
    await expect(settings.getByTestId("remote-link-activation")).toHaveCount(0);
    const linked = await page.request.get("/api/remote");
    expect(linked.ok()).toBe(true);
    const computerId = (await linked.json()).computer_id;
    expect(computerId).toBeTruthy();

    await toggle.click();
    await expect(toggle).not.toBeChecked();
    await toggle.click();
    await expect(toggle).toBeChecked();
    const restored = await page.request.get("/api/remote");
    expect(restored.ok()).toBe(true);
    expect(await restored.json()).toMatchObject({ computer_id: computerId, enabled: true });
  });

  test("Remote access resumes after the release sign-in gate blocks the link", async ({
    page,
    context,
  }) => {
    await installPurchaseTurnstile(context);
    const settings = await openSettings(page, "computers");
    const toggle = settings.getByRole("switch", { name: "Remote access", exact: true });
    await expect(toggle).toBeEnabled();

    // Change the real daemon's account state before it receives the first link request.
    await page.route(
      "**/api/remote/link",
      async route => {
        const logout = await context.request.post("/api/account/logout", { data: {} });
        expect(logout.ok()).toBe(true);
        await route.continue();
      },
      { times: 1 }
    );
    const refusal = page.waitForResponse(
      response =>
        new URL(response.url()).pathname === "/api/remote/link" && response.status() === 401
    );
    await toggle.click();
    expect(await (await refusal).json()).toMatchObject({ code: "sign_in_required" });
    await expect(page).toHaveURL(/\/sign-in/);

    const popup = context.waitForEvent("page");
    await page.getByRole("button", { name: "Continue with Google" }).click();
    const verification = await popup;
    await verification.getByRole("button", { name: "Continue with Google" }).click();
    await expect(verification.getByRole("heading")).toHaveText(
      "You're signed in. Return to CompozyOS."
    );
    await verification.close();

    await expect(page).toHaveURL(/\/settings\/computers/, { timeout: 20_000 });
    await expect(toggle).toBeChecked();
    const linked = await page.request.get("/api/remote");
    expect(linked.ok()).toBe(true);
    expect(await linked.json()).toMatchObject({ computer_id: expect.any(String), enabled: true });
  });

  test("E2E-001 Settings → Account shows identity and Free tier, and signing out returns to U0", async ({
    page,
  }) => {
    const settings = await openSettings(page, "account");
    const identity = settings.getByTestId("account-identity");
    await expect(identity.getByText("Pedro", { exact: true })).toBeVisible();
    await expect(identity.getByText("Free", { exact: true })).toBeVisible();
    await expect(identity.getByText("pedro@example.com", { exact: true })).toBeVisible();
    await expect(identity.getByText("Signed in with Google", { exact: true })).toBeVisible();

    await identity.getByRole("button", { name: "Sign out" }).click();
    const confirm = page.getByRole("alertdialog").or(page.getByRole("dialog"));
    await expect(confirm.getByText("Sign out of CompozyOS?")).toBeVisible();
    await confirm.getByRole("button", { name: "Sign out", exact: true }).click();

    await expect(page).toHaveURL(/\/sign-in/, { timeout: 15_000 });
    await expect(page.getByRole("heading", { name: "Sign in to CompozyOS" })).toBeVisible();
    await expect(page.getByTestId("os-desktop")).toHaveCount(0);
  });
});

test.describe("Remote access before sign-in", () => {
  test.use({ scenario: "remote-link-signed-out" });

  test("Remote access links after browser verification", async ({ page, context }) => {
    await installPurchaseTurnstile(context);
    const settings = await openSettings(page, "computers");
    const toggle = settings.getByRole("switch", { name: "Remote access", exact: true });
    await expect(toggle).not.toBeChecked();
    await toggle.click();

    const activation = settings.getByTestId("remote-link-activation");
    const verify = activation.getByRole("link", { name: "Open verification page" });
    const expectCancelledCode = async (url: string | null) => {
      if (!url) throw new Error("The activation link is missing.");
      await expect
        .poll(async () => {
          const response = await context.request.get(url);
          return (
            response.status() === 400 &&
            (await response.text()).includes('data-error-code="access_denied"')
          );
        })
        .toBe(true);
    };

    await expect(activation.getByRole("code")).not.toBeEmpty();
    await expect(toggle).not.toBeChecked();
    const cancelledURL = await verify.getAttribute("href");
    await activation.getByRole("button", { name: "Cancel", exact: true }).click();
    await expect(activation).toHaveCount(0);
    await expectCancelledCode(cancelledURL);
    await expect(toggle).not.toBeChecked();

    await toggle.click();
    await expect(verify).toBeVisible();
    const dismissedURL = await verify.getAttribute("href");
    await settings.getByRole("button", { name: "Close window" }).click();
    await expect(settings).toHaveCount(0);
    await expectCancelledCode(dismissedURL);
    await openSettings(page, "computers");
    await expect(toggle).not.toBeChecked();
    await toggle.click();

    const popup = context.waitForEvent("page");
    await verify.click();
    const verification = await popup;
    await verification.getByRole("button", { name: "Continue with Google" }).click();
    await expect(verification.getByRole("heading")).toHaveText(
      "You're signed in. Return to CompozyOS."
    );
    await verification.close();

    await expect(toggle).toBeChecked({ timeout: 20_000 });
    await expect(activation).toHaveCount(0);
    const linked = await page.request.get("/api/remote");
    expect(linked.ok()).toBe(true);
    expect(await linked.json()).toMatchObject({ computer_id: expect.any(String), enabled: true });
  });
});

test.describe("Account deletion on Pro", () => {
  test.use({ scenario: "account-delete-pro" });

  test("E2E-014 delete Pro account inside the 14-day refund window, return to U0, and confirm Stripe cancellation and refund", async ({
    page,
    context,
    lab,
  }) => {
    const settings = await openSettings(page, "account");
    await settings
      .getByTestId("account-delete")
      .getByRole("button", { name: "Delete account" })
      .click();

    const dialog = page.getByRole("alertdialog").or(page.getByRole("dialog"));
    await expect(dialog.getByText("Deleting your account also cancels Pro.")).toBeVisible();
    await expect(dialog.getByText(/is refunded in full\./)).toBeVisible();

    await dialog.getByRole("textbox", { name: "Confirm your email" }).fill(lab.email);
    await dialog.getByRole("button", { name: "Delete account and cancel Pro" }).click();

    await expect(page).toHaveURL(/\/sign-in/, { timeout: 15_000 });
    await expect(page.getByRole("heading", { name: "Sign in to CompozyOS" })).toBeVisible();

    await expect
      .poll(
        async () => {
          const response = await context.request.get(lab.cloud_url + "/fixture/deletion");
          expect(response.ok()).toBe(true);
          return (await response.json()) as { deletes: string[]; refunds: number };
        },
        { timeout: 15_000 }
      )
      .toMatchObject({
        deletes: ["sub_e2e_delete_pro"],
        refunds: 1,
      });
  });
});

test.describe("Remote Gateway upgrade", () => {
  test.use({ scenario: "gateway-upgrade" });

  test("E2E-009 shows the migration offer after sign-in and remembers Dismiss", async ({
    page,
  }) => {
    await page.goto("/settings/gateway", { waitUntil: "domcontentloaded" });
    await expect(page).toHaveURL(/\/settings\/computers/);
    const settings = appWindow(page, "settings");
    const notice = settings
      .getByRole("alert")
      .filter({ hasText: "Remote access was replaced by Computers" });
    await expect(notice).toBeVisible();
    await expect(notice).toContainText(
      "Paired devices and connection profiles were removed. Set up remote computers again."
    );
    await expect(notice).toContainText("2 webhook triggers need confirmation");
    await expect(notice).toContainText(
      "Enter GATEWAY3 at Pro checkout by January 27, 2027 for 3 months of Compozy Pro free on your first purchase."
    );
    await expect(
      notice.getByRole("link", { name: "Remote Computers launch notes" })
    ).toHaveAttribute("href", "https://compozy.com/blog/compozy-0-8-remote-computers");
    await expect(notice.getByRole("link", { name: "Review" })).toBeVisible();

    const dismissed = page.waitForResponse(
      response =>
        new URL(response.url()).pathname === "/api/migration-notices/gateway_removed/dismiss" &&
        response.request().method() === "POST"
    );
    await notice.getByRole("button", { name: "Dismiss" }).click();
    expect((await dismissed).status()).toBe(204);
    await expect(notice).toHaveCount(0);

    const reread = page.waitForResponse(
      response =>
        new URL(response.url()).pathname === "/api/migration-notices" &&
        response.request().method() === "GET"
    );
    await page.reload({ waitUntil: "domcontentloaded" });
    const response = await reread;
    expect(response.status()).toBe(200);
    const { notices } = (await response.json()) as { notices: { key: string }[] };
    expect(notices.map(item => item.key)).not.toContain("gateway_removed");
    await expect(settings).toBeVisible();
    await expect(notice).toHaveCount(0);
  });
});
