import { execFile } from "node:child_process";
import { createServer } from "node:http";
import { promisify } from "node:util";
import type { Locator } from "@playwright/test";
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
  type BrowserAgent,
} from "../fixtures/browser-agent";
import type { BrowserRuntime, RuntimePaths } from "../fixtures/runtime";
import { ensureProjectWorkspace } from "../fixtures/workspace";
import { expectConnected } from "./browser-steps";
import { browserButton } from "./session-browser";
import { expect, test as base } from "./walk";
import { createDeferred } from "@/test/event-recorder";

const reviewer = "checkout-reviewer";
const helper = "checkout-reader";
const blue = "#1d4ed8";
const next = `<button id="next" onclick="document.title='Order '+ ++window.actions">Next order</button><script>window.actions=0</script>`;
const sheet = browserRowPage(
  blue,
  next,
  `<p id="quote" style="line-height:20vh">Invoice total</p>
<button id="select" onclick="window.scrollTo(0,0);getSelection().selectAllChildren(document.querySelector('#quote'))">Select amount</button>
<div style="height:220vh"></div>
<script>
addEventListener("scroll",()=>{if(scrollY>0)document.title="Scrolled"})
addEventListener("resize", () => {
  const size = innerWidth + "x" + innerHeight;
  requestAnimationFrame(() => requestAnimationFrame(() => {
    document.querySelector("#select").dataset.size = size;
  }));
});
</script>`
);
type Tab = {
  tab_id: string;
  control: { owner: string; epoch: number };
  use: { waiting?: { session_id: string }[] };
  title: string;
  viewport: { width: number; height: number };
  zoom: number;
};
type Context = {
  agent: BrowserAgent;
  peer: BrowserAgent;
  browser: Locator;
  id: string;
  canvas: Locator;
  list: (tabId?: string) => Promise<Tab>;
  open: (path: string, html: string, reveal?: boolean) => Promise<string>;
};
const test = base.extend<{ checkout: Context }>({
  checkout: async ({ appPage, runtime }, provide) => {
    await appPage.setViewportSize({ width: 1600, height: 940 });
    const paths = launch(runtime);
    await ensureProjectWorkspace(appPage, runtime);
    const workspace = await runtime.resolveWorkspace(paths.workspaceDir);
    const site = await startBrowserTestSite();
    const agents: BrowserAgent[] = [];
    try {
      const peer = await startBrowserAgent(appPage, runtime, workspace.id, helper, {
        name: "Order reader",
      });
      agents.push(peer);
      const agent = await startBrowserAgent(appPage, runtime, workspace.id, reviewer, {
        name: "Order reviewer",
      });
      agents.push(agent);
      const browser = sessionBrowser(appPage, workspace.id, agent.sessionId);
      const open = async (path: string, html: string, reveal = true) => {
        site.serve(path, html);
        return agent.open(site.url(path), { reveal });
      };
      const id = await open("/orders", sheet);
      const list = async (tabId = id) => {
        const { tabs } = await runtime.requestJSON<{ tabs: Tab[] }>(
          `/api/workspaces/${workspace.id}/browsers`
        );
        const tab = tabs.find(item => item.tab_id === tabId);
        if (!tab) throw new Error("The order tab left the Browser.");
        return tab;
      };
      const canvas = await browserPageOnScreen(browser, blue);
      await provide({ agent, peer, browser, canvas, id, open, list });
    } finally {
      try {
        await Promise.all(agents.map(a => a.close()));
      } finally {
        await site.close();
      }
    }
  },
});
test.use({ runtimeOptions: browserAgentRuntimeOptions(reviewer, helper) });

function launch(runtime: BrowserRuntime) {
  if (!runtime.paths) throw new Error("The control walk requires an isolated runtime.");
  return runtime.paths;
}

function ref(tree: string, label: string) {
  const line = tree.split("\n").find(row => row.includes(`button "${label}"`));
  const id = line?.match(/\[ref=(\d+:\d+)\]/)?.[1];
  if (!id) throw new Error(`No button reference for ${label}.`);
  return id;
}

const inspect = async (agent: BrowserAgent, id: string) =>
  toolOutput<{ tree: string; title: string }>(await agent.call("snapshot", { tab_id: id }));
const action = (agent: BrowserAgent, id: string) =>
  agent.call("act", { tab_id: id, action: "click", selector: "#next" });
const take = async ({ agent, browser, id }: Context) => {
  toolOutput(await agent.call("control", { action: "take", tab_id: id }));
  await expect(
    browser.getByRole("status").filter({ hasText: "Order reviewer uses this page." })
  ).toBeVisible();
};
const interrupt = async (c: Context) => {
  await take(c);
  await c.browser.getByRole("button", { name: "Take control", exact: true }).click();
  await expect(c.browser.getByRole("button", { name: "Return to agent" })).toBeEnabled();
};
const waitUntilFree = (agent: BrowserAgent, id: string, ms: number) =>
  agent.call("wait", { tab_id: id, control_available: true, timeout_ms: ms });
const pending = async (c: Context) =>
  ((await c.list()).use.waiting ?? []).map(a => a.session_id).sort();
const owner = async (c: Context) => (await c.list()).control.owner;
const human = /^human:/;
const cliWait = (paths: RuntimePaths, c: Context, ms: number) =>
  promisify(execFile)(
    paths.cliShim,
    ["browser", "wait", c.id, "--control-available", "--timeout-ms", String(ms), "-o", "json"],
    {
      cwd: paths.workspaceDir,
      env: {
        ...process.env,
        HOME: paths.operatorHomeDir,
        COMPOZY_HOME: paths.homeDir,
        COMPOZY_AGENT: reviewer,
        COMPOZY_SESSION_ID: c.agent.sessionId,
      },
      timeout: ms + 5000,
    }
  );
const closeTab = async (c: Context) => {
  const tab = browserStripTab(c.browser, c.id);
  await tab.hover();
  await tab.getByRole("button", { name: "Close tab" }).click();
};

test("Wait 1–5 · the CLI observes the default release", async ({
  appPage,
  runtime,
  walk,
  checkout: c,
}) => {
  const paths = launch(runtime);
  await interrupt(c);
  const lastPress = Date.now();
  await clickBrowserRow(c.canvas, 0);
  await expect(browserStripTab(c.browser, c.id)).toContainText("Order 1");
  await walk.observe(
    "Wait 1",
    "The refusal gives the real default release time of 30 seconds.",
    appPage,
    async () => {
      const result = await action(c.agent, c.id);
      expect(result.isError).toBe(true);
      expect(JSON.stringify(result.content)).toContain("browser_control_human");
      expect(result.structuredContent).toMatchObject({ release_after_seconds: 30 });
    }
  );
  const waiting = cliWait(paths, c, 60000).then(
    result => result.stdout,
    (error: Error) => error
  );
  await walk.observe(
    "Wait 2",
    "The session appears as a waiter for the CLI command.",
    appPage,
    async () => {
      await expect.poll(() => pending(c)).toEqual([c.agent.sessionId]);
      await expect(
        c.browser.getByRole("status").filter({ hasText: "Order reviewer is waiting." })
      ).toBeVisible();
    }
  );
  // Start the wheel gesture well after the last press. A reset would exceed the original deadline.
  const stillHeld = await waitUntilFree(c.peer, c.id, 10000);
  expect(toolOutput(stillHeld)).toMatchObject({ matched: false });
  await c.canvas.hover();
  await appPage.mouse.wheel(0, 180);
  await expect(browserStripTab(c.browser, c.id)).toContainText("Scrolled");
  await walk.observe(
    "Wait 3",
    "Motion and wheel input leave the original 30-second deadline in effect.",
    appPage,
    async () => {
      const stdout = await waiting;
      if (stdout instanceof Error) throw stdout;
      const result = JSON.parse(stdout);
      expect(result).toMatchObject({ matched: true, condition: "control_available", tab_id: c.id });
      const elapsed = Date.now() - lastPress;
      expect(elapsed).toBeGreaterThanOrEqual(30000);
      expect(elapsed).toBeLessThan(40000);
      expect(await owner(c)).toBe("unclaimed");
    }
  );
  await walk.observe(
    "Wait 4",
    "A reference from a new snapshot works after release.",
    appPage,
    async () => {
      const { tree } = await inspect(c.agent, c.id);
      toolOutput(
        await c.agent.call("act", { action: "click", ref: ref(tree, "Next order"), tab_id: c.id })
      );
      await expect(browserStripTab(c.browser, c.id)).toContainText("Order 2");
    }
  );
  await c.browser.getByRole("button", { name: "Take control", exact: true }).click();
  await walk.observe(
    "Wait 5",
    "The one-second CLI wait ends without a match while the operator has control.",
    appPage,
    async () => {
      const { stdout } = await cliWait(paths, c, 1000);
      expect(JSON.parse(stdout)).toMatchObject({ matched: false, condition: "control_available" });
      expect(await owner(c)).toMatch(human);
    }
  );
});

test("Wait 6–7 · release does not reserve a turn", async ({ appPage, walk, checkout: c }) => {
  await interrupt(c);
  const agents = [c.agent, c.peer];
  const waits = agents.map(agent => waitUntilFree(agent, c.id, 10000));
  await walk.observe("Wait 6a", "Both sessions are waiting before release.", appPage, async () => {
    await expect.poll(() => pending(c)).toEqual(agents.map(a => a.sessionId).sort());
  });
  await c.browser.getByRole("button", { name: "Return to agent" }).click();
  await walk.observe("Wait 6b", "Both waits match the same release.", appPage, async () => {
    for (const result of await Promise.all(waits))
      expect(toolOutput(result)).toMatchObject({ matched: true, condition: "control_available" });
  });
  toolOutput(await action(c.agent, c.id));
  await walk.observe(
    "Wait 7",
    "The first agent acts. The second gets a conflict and sends no click.",
    appPage,
    async () => {
      const result = await action(c.peer, c.id);
      expect(result.isError).toBe(true);
      expect(JSON.stringify(result.content)).toContain("browser_control_agent_conflict");
      await expect(browserStripTab(c.browser, c.id)).toContainText("Order 1");
    }
  );
});

test("Wait 11 · an operator closes the tab during CLI wait", async ({
  appPage,
  runtime,
  walk,
  checkout: c,
}) => {
  await interrupt(c);
  const waiting = cliWait(launch(runtime), c, 60000).then(
    result => ({ ok: true, output: result.stdout }),
    (error: { stdout: string; stderr: string }) => ({
      ok: false,
      output: error.stdout + error.stderr,
    })
  );
  await expect.poll(() => pending(c)).toContain(c.agent.sessionId);
  await closeTab(c);
  await walk.observe(
    "Wait 11",
    "The CLI error identifies a tab closed by the operator.",
    appPage,
    async () => {
      const result = await waiting;
      expect(result.ok, result.output).toBe(false);
      expect(result.output).toContain("browser_tab_not_found");
      expect(result.output).toContain("closed_by_user");
    }
  );
});

test("Wait 8 · leaving the active tab releases only its controller", async ({
  appPage,
  browser,
  runtime,
  walk,
  checkout: c,
}) => {
  const nextId = await c.open("/receipt", browserRowPage("#15803d"), false);
  // A second operate viewer would compete for the same operator slot. Connect a read viewer.
  const other = await browser.newPage();
  const workspace = await runtime.resolveWorkspace(launch(runtime).workspaceDir);
  const path = `/api/workspaces/${workspace.id}/browsers/${c.id}`;
  try {
    await other.goto(runtime.url("/"));
    const viewer = await other.evaluateHandle(async path => {
      const response = await fetch(path + "/attach-ticket", {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ mode: "read" }),
      });
      if (!response.ok) throw new Error(`Read ticket failed (${response.status}).`);
      const url = new URL(path + "/stream", location.href);
      url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
      url.searchParams.set("ticket", (await response.json()).ticket);
      const socket = new WebSocket(url);
      const reader = { socket, frames: 0 };
      socket.binaryType = "arraybuffer";
      socket.onmessage = ({ data }) => {
        if (!(data instanceof ArrayBuffer)) return;
        if (data.byteLength) reader.frames++;
        socket.send(JSON.stringify({ type: "ack" }));
      };
      return reader;
    }, path);
    await expect.poll(() => viewer.evaluate(reader => reader.frames)).toBeGreaterThan(0);
    await appPage.bringToFront();
    await interrupt(c);
    const waiting = waitUntilFree(c.peer, c.id, 10000);
    await expect.poll(() => pending(c)).toContain(c.peer.sessionId);
    await browserStripTab(c.browser, nextId).getByRole("tab").click();
    await walk.observe(
      "Wait 8a",
      "The operator selects the receipt while the second viewer stays connected to orders.",
      appPage,
      async () => {
        await expect(browserStripTab(c.browser, nextId).getByRole("tab")).toHaveAttribute(
          "aria-selected",
          "true"
        );
        expect(await viewer.evaluate(({ socket }) => socket.readyState === WebSocket.OPEN)).toBe(
          true
        );
      }
    );
    await walk.observe(
      "Wait 8b",
      "The wait ends on departure before the 30-second inactivity limit.",
      appPage,
      async () => {
        expect(toolOutput(await waiting)).toMatchObject({
          matched: true,
          condition: "control_available",
        });
        expect(await owner(c)).toBe("unclaimed");
      }
    );
  } finally {
    await other.close();
  }
});

test("Inspect 6 and 11 · claim a free page and release it from More", async ({
  appPage,
  walk,
  checkout: c,
}) => {
  await c.canvas.hover();
  await appPage.mouse.wheel(0, 180);
  await walk.observe(
    "Inspect 6a",
    "Pointer movement and a wheel scroll leave a free page unclaimed.",
    appPage,
    async () => {
      await expect(browserStripTab(c.browser, c.id)).toContainText("Scrolled");
      expect(await owner(c)).toBe("unclaimed");
    }
  );
  await clickBrowserRow(c.canvas, 4);
  await walk.observe("Inspect 6b", "A press gives the operator control.", appPage, async () => {
    await expect.poll(() => owner(c)).toMatch(human);
  });
  await c.browser.getByRole("button", { name: "More", exact: true }).click();
  await appPage.getByRole("menuitem", { name: "Release control", exact: true }).click();
  await walk.observe(
    "Inspect 11",
    "Release control leaves the page unclaimed.",
    appPage,
    async () => {
      await expect.poll(() => owner(c)).toBe("unclaimed");
    }
  );
});

// After the wheel, the blue quote is at the top and the light button crosses the first quarter.
// A displaced frame shows blue at both points. A later frame can hide that failure.
async function expectScrolledRows(canvas: Locator) {
  await canvas.evaluate(async element => {
    const context = element instanceof HTMLCanvasElement && element.getContext("2d");
    if (!context) throw new Error("The Browser page has no picture.");
    const isLight = (y: number) => (context.getImageData(8, y, 1, 1).data[0] ?? 0) > 128;
    const start = performance.now();
    let scrolledAt: number | undefined;
    let paints = 0;
    let lastIsWrong = false;
    const wrong: number[] = [];
    do {
      const now = await new Promise<number>(resolve => {
        requestAnimationFrame(resolve);
      });
      const topIsLight = isLight(8);
      if (scrolledAt === undefined && topIsLight) continue;
      scrolledAt ??= now;
      paints++;
      lastIsWrong = topIsLight || !isLight(context.canvas.height / 4);
      if (lastIsWrong) wrong.push(Math.round(now - scrolledAt));
      if (now - scrolledAt < 2_000) continue;
      if (wrong.length === 0) return;
      // The times tell one frame that a scroll displaced from a picture that stays displaced.
      throw new Error(
        `${wrong.length} of ${paints} paints do not show Select amount below the scrolled quote, ` +
          `from ${wrong[0]} to ${wrong.at(-1)} ms after the rows moved ` +
          `(${Math.round(scrolledAt - start)} ms after the check started). ` +
          `The last paint is ${lastIsWrong ? "wrong" : "correct"}.`
      );
    } while (performance.now() - start < 5_000);
    throw new Error("The scrolled rows did not appear for two seconds.");
  });
}

test("Inspect 15 · read without interrupting the agent", async ({
  appPage,
  runtime,
  walk,
  checkout: c,
}) => {
  await appPage.context().grantPermissions(["clipboard-read", "clipboard-write"], {
    origin: new URL(runtime.url("/")).origin,
  });
  // A reveal leaves the conversation in focus. Give the shortcut to the Browser window.
  const tab = browserStripTab(c.browser, c.id);
  await tab.getByRole("tab").click();
  await take(c);
  const before = (await c.list()).control;
  const overlay = c.browser.locator('[data-slot="browser-control-layer"]');
  const shield = overlay.getByRole("button", { name: /Show how to take control/ });
  const observe = (step: string, expected: string, check: () => Promise<void>) =>
    walk.observe("Inspect 15" + step, expected, appPage, async () => {
      await check();
      expect((await c.list()).control).toMatchObject({ owner: before.owner, epoch: before.epoch });
    });
  await observe("a", "The picture scrolls without a blank band.", async () => {
    await expect(c.browser.getByText("You can scroll, find, zoom and copy.")).toBeVisible();
    // The control bar reduces the page height. The viewer rejects wheel input until the next paint.
    await expect
      .poll(() =>
        c.canvas.evaluate(element => {
          const area = element.parentElement?.getBoundingClientRect();
          return area && Math.abs(element.getBoundingClientRect().height - area.height);
        })
      )
      .toBeLessThan(2);
    await shield.hover({ timeout: 10_000 });
    await appPage.mouse.wheel(0, 180);
    await expect(tab).toContainText("Scrolled");
    await expectScrolledRows(c.canvas);
  });
  await observe("b", "Find reports one match and the agent retains control.", async () => {
    await appPage.keyboard.press("ControlOrMeta+f");
    const find = c.browser.getByLabel("Find on page", { exact: true });
    await expect(find).toBeFocused();
    await find.fill("Invoice total", { timeout: 10_000 });
    await expect(c.browser.getByRole("status").filter({ hasText: "1/1" })).toBeVisible();
  });
  await appPage.keyboard.press("Escape");
  await observe("c", "Zoom increases without a transfer.", async () => {
    await c.browser.getByRole("button", { name: "More", exact: true }).click({ timeout: 10_000 });
    await appPage.getByRole("button", { name: "Zoom in", exact: true }).click({ timeout: 10_000 });
    await expect(
      appPage.getByRole("menu").getByRole("button", { name: "Reset zoom", exact: true })
    ).toHaveText(/^1[1-9]\d%$/);
    await expect.poll(async () => (await c.list()).zoom).toBeGreaterThan(1);
  });
  await appPage.keyboard.press("Escape");
  await observe(
    "d",
    "The clipboard contains the selection and control stays with the agent.",
    async () => {
      // The rows use viewport units. Let the page paint at the new size before the agent clicks.
      const { width, height } = (await c.list()).viewport;
      const ready = await c.agent.call("wait", {
        tab_id: c.id,
        selector: `#select[data-size="${width}x${height}"]`,
        timeout_ms: 5000,
      });
      expect(toolOutput(ready)).toMatchObject({ matched: true });
      const { tree } = await inspect(c.agent, c.id);
      toolOutput(
        await c.agent.call("act", {
          tab_id: c.id,
          action: "click",
          ref: ref(tree, "Select amount"),
        })
      );
      await clickBrowserRow(shield, 1, { button: "right", timeout: 10_000 });
      await appPage.getByRole("menuitem", { name: "Copy", exact: true }).click({ timeout: 10_000 });
      await expect
        .poll(() => appPage.evaluate(() => navigator.clipboard.readText()))
        .toBe("Invoice total");
    }
  );
  await observe("e", "The same agent performs the next action without another take.", async () => {
    toolOutput(await action(c.agent, c.id));
    await expect(browserStripTab(c.browser, c.id)).toContainText("Order 1");
  });
});

for (const kind of ["login", "dialog", "file_chooser", "annotation"] as const) {
  test(`Wait 9–10 · ${kind} keeps control beyond the default`, async ({
    appPage,
    walk,
    checkout: c,
  }) => {
    let done: ReturnType<BrowserAgent["call"]> | undefined;
    let id = c.id;
    let marker: Locator;
    if (kind === "login") {
      done = c.agent.call("request_login", { tab_id: id, reason: "Check the order status" });
      marker = c.browser.getByRole("button", { name: "Done signing in" });
    } else if (kind === "annotation") {
      await interrupt(c);
      const annotate = c.browser.getByRole("button", { name: "Annotate", exact: true });
      if (await annotate.isVisible()) await annotate.click();
      else {
        await c.browser.getByRole("button", { name: "More", exact: true }).click();
        await appPage.getByRole("menuitem", { name: "Annotate", exact: true }).click();
      }
      marker = c.browser.getByLabel("Annotation tools");
    } else {
      const control =
        kind === "dialog"
          ? `<button id="confirm" onclick="confirmOrder(this)">Confirm</button>
            <script>
              function confirmOrder(button) {
                alert("Confirm order");
                const reportSize = () => {
                  document.title = "Answered " + innerWidth + "x" + innerHeight;
                  button.textContent = document.title;
                };
                addEventListener("resize", reportSize);
                reportSize();
              }
            </script>`
          : `<button onclick="document.querySelector('input').click()">Add receipt</button><input hidden type=file>`;
      id = await c.open("/confirm", browserRowPage("#15803d", control));
      const canvas = await browserPageOnScreen(c.browser, "#15803d");
      if (kind === "dialog") {
        await take({ ...c, id });
        const result = await c.agent.call("act", {
          tab_id: id,
          action: "click",
          selector: "#confirm",
        });
        await walk.observe(
          "Wait 10 · dialog before takeover",
          "The tab and the session Browser button tell the operator to answer the agent's dialog.",
          appPage,
          async () => {
            expect(toolOutput(result)).toMatchObject({ ok: false, dialog_pending: true });
            await expect(browserStripTab(c.browser, id).getByRole("tab")).toHaveAccessibleName(
              /Needs you to answer a dialog/
            );
            await expect(browserButton(c.agent.window)).toHaveAccessibleName(
              /A tab needs you to answer a dialog/
            );
          }
        );
        await c.browser.getByRole("button", { name: "Take control", exact: true }).click();
      } else {
        await clickBrowserRow(canvas, 0);
      }
      marker = appPage
        .getByRole("dialog")
        .or(appPage.getByRole("alertdialog"))
        .filter({
          hasText: kind === "dialog" ? "Confirm order" : /Share files|Choose a file|Drop a file/,
        });
    }
    await walk.observe(
      `Wait 9 · ${kind}`,
      "The operator can see the pending interaction.",
      appPage,
      async () => {
        await expect(marker).toBeVisible();
      }
    );
    if (kind === "dialog") {
      await walk.observe(
        "Wait 10 · resize with an alert",
        "The alert stays open as the Browser window shrinks and grows.",
        appPage,
        async () => {
          const height = () => c.browser.evaluate(element => element.clientHeight);
          const initial = await height();
          await appPage.setViewportSize({ width: 1320, height: 760 });
          await expect.poll(height).toBeLessThan(initial);
          await expect(marker).toBeVisible();
          const smaller = await height();
          await appPage.setViewportSize({ width: 1472, height: 850 });
          await expect.poll(height).toBeGreaterThan(smaller);
          await expect(marker).toBeVisible();
        }
      );
    }
    await walk.observe(
      `Wait 10 · ${kind}`,
      "The operator keeps control past 30 seconds. The refusal names the hold.",
      appPage,
      async () => {
        const [free] = await Promise.all([
          waitUntilFree(c.peer, id, 31000),
          kind === "dialog"
            ? expectConnected(c.browser, /^(?:Connecting|Reconnecting)…$/, 25_000)
            : undefined,
        ]);
        const wait = toolOutput<{ matched: boolean; elapsed_ms: number }>(free);
        expect(wait.matched).toBe(false);
        expect(wait.elapsed_ms).toBeGreaterThan(30000);
        const result = await c.peer.call("control", { tab_id: id, action: "take" });
        expect(result.isError).toBe(true);
        expect(JSON.stringify(result.content)).toContain("browser_control_human");
        expect(result.structuredContent).toMatchObject({ held_by: kind });
        await expect(marker).toBeVisible();
      }
    );
    if (kind === "dialog") {
      await walk.observe(
        "Wait 10 · answer the alert",
        "OK closes the alert. The page reports the last size of the Browser content area.",
        appPage,
        async () => {
          await marker.getByRole("button", { name: "OK", exact: true }).click({ timeout: 10_000 });
          await expect(marker).toBeHidden();
          // The dialog changes the available height. Measure the area of the live page after OK.
          const canvas = await browserPageOnScreen(c.browser, "#15803d");
          const size = await canvas.evaluate(element => {
            const area = element.parentElement?.getBoundingClientRect();
            if (!area) throw new Error("The Browser page has no content area.");
            return Math.round(area.width) + "x" + Math.round(area.height);
          });
          await expect(browserStripTab(c.browser, id)).toContainText("Answered " + size);
        }
      );
      await walk.observe(
        "Wait 10 · dialog after the answer",
        "The tab and the session Browser button no longer ask for a dialog answer.",
        appPage,
        async () => {
          const tab = browserStripTab(c.browser, id).getByRole("tab");
          const button = browserButton(c.agent.window);
          await expect(marker).toBeHidden();
          await expect(tab).toBeVisible();
          await expect(button).toBeVisible();
          await expect(tab).not.toHaveAccessibleName(/answer a dialog/);
          await expect(button).not.toHaveAccessibleName(/answer a dialog/);
        }
      );
    }
    if (done) {
      await marker.click();
      toolOutput(await done);
    }
  });
}

// A synchronous request inside mousedown keeps the first pointer dispatch in flight.
// Release it as soon as the public tab state shows the takeover, even if another check fails.
test("Inspect 1–5 · take control during a drag", async ({ appPage, walk, checkout: c }) => {
  const release = createDeferred<void>();
  let pressed = false;
  const gate = createServer((_req, res) => {
    pressed = true;
    void release.promise.then(() => {
      res.writeHead(200, { "Access-Control-Allow-Origin": "*" });
      res.end("continue");
    });
  });
  await new Promise<void>((resolve, reject) => {
    gate.once("error", reject);
    gate.listen(0, "127.0.0.1", resolve);
  });
  try {
    const address = gate.address();
    if (!address || typeof address === "string")
      throw new Error("The drag fixture requires a port.");
    const id = await c.open(
      "/drag",
      browserRowPage(
        "#15803d",
        "<button id='source'>Source</button>",
        "<button id='target'>Target</button>",
        "<button id='fresh'>Accept order</button>",
        `<output></output>
    <script>
    let presses=0, keys=0, drops=0, accepted=0;
    const show=()=>document.querySelector("output").textContent="Presses "+presses+", keys "+keys+", drops "+drops+", accepted "+accepted;
    show();
    document.addEventListener("keydown",()=>{keys++;show()});
    document.addEventListener("mousedown",event=>{
      presses++;show();
      if(event.target.id==="source"){
       const gate=new XMLHttpRequest();
       gate.open("GET","http://127.0.0.1:${address.port}/pressed",false);
       gate.send();
      }
    });
    document.querySelector("#target").onmouseup=()=>{drops++;show()};
    document.querySelector("#fresh").onclick=()=>{accepted++;show();document.title="Accepted "+accepted};
    </script>`
      )
    );
    await browserPageOnScreen(c.browser, "#15803d");
    toolOutput(await c.agent.call("control", { tab_id: id, action: "take" }));
    const { tree } = await inspect(c.agent, id);
    const source = ref(tree, "Source");
    toolOutput(await c.agent.call("act", { tab_id: id, action: "hover", ref: source }));
    const layer = c.browser.locator('[data-slot="browser-control-layer"]');
    const shield = layer.getByRole("button", { name: /Show how to take control/ });
    await expect(shield).toBeVisible();
    await walk.observe(
      "Inspect 1",
      "The control strip shows the session title with the annotation panel closed.",
      appPage,
      async () => {
        await expect(
          c.browser.getByRole("status").filter({ hasText: "Order reviewer uses this page." })
        ).toBeVisible();
        await expect(c.browser.getByLabel("Annotation tools")).toHaveCount(0);
      }
    );
    const current = await inspect(c.agent, id);
    const drag = c.agent.call("act", {
      tab_id: id,
      action: "drag",
      source_ref: ref(current.tree, "Source"),
      target_ref: ref(current.tree, "Target"),
    });
    await expect.poll(() => pressed).toBe(true);
    const point = { x: 70, y: 68 };
    await shield.click({ position: point });
    await appPage.keyboard.type("x");
    const prompt = layer.getByRole("status");
    await walk.observe(
      "Inspect 2a",
      "Take control appears at the press. The agent still owns the page.",
      appPage,
      async () => {
        const origin = await shield.boundingBox();
        const panel = await prompt.locator("..").boundingBox();
        if (!origin || !panel) throw new Error("The control message or the page has no bounds.");
        expect(Math.abs(panel.x - origin.x - point.x)).toBeLessThan(2);
        expect(Math.abs(panel.y - origin.y - point.y)).toBeLessThan(2);
        expect((await c.list(id)).control.owner).toBe(`agent:${c.agent.sessionId}`);
      }
    );
    try {
      await layer.getByRole("button", { name: "Take control", exact: true }).click();
      await expect
        .poll(async () => (await c.list(id)).control.owner, { intervals: [10, 20, 40] })
        .toMatch(human);
    } finally {
      release.resolve();
    }
    await walk.observe(
      "Inspect 3a",
      "The interrupted drag reports browser_control_lost.",
      appPage,
      async () => {
        const result = await drag;
        expect(result.isError).toBe(true);
        expect(JSON.stringify(result.content)).toContain("browser_control_lost");
      }
    );
    await walk.observe(
      "Inspect 2b, 3b",
      "A second agent can read. Only the original press reached the page.",
      appPage,
      async () => {
        const page = await inspect(c.peer, id);
        expect(page.tree).toContain("Presses 1, keys 0, drops 0, accepted 0");
        const refused = await c.peer.call("act", {
          tab_id: id,
          action: "click",
          selector: "#fresh",
        });
        expect(refused.isError).toBe(true);
        expect(JSON.stringify(refused.content)).toContain("browser_control_human");
        await expect(
          c.browser.getByRole("status").filter({ hasText: "You have control." })
        ).toBeVisible();
      }
    );
    await walk.observe(
      "Inspect 7",
      "The pointer takeover gives keyboard focus to the page.",
      appPage,
      async () => {
        await expect(c.browser.getByLabel("Browser keyboard input")).toBeFocused();
      }
    );
    await c.browser.getByRole("button", { name: "Return to agent" }).click();
    await walk.observe(
      "Inspect 4",
      "Return to agent leaves the tab unclaimed.",
      appPage,
      async () => {
        await expect.poll(async () => (await c.list(id)).control.owner).toBe("unclaimed");
      }
    );
    await walk.observe(
      "Inspect 5",
      "One new click with a fresh reference reaches the original document.",
      appPage,
      async () => {
        const fresh = await inspect(c.agent, id);
        toolOutput(
          await c.agent.call("act", {
            tab_id: id,
            action: "click",
            ref: ref(fresh.tree, "Accept order"),
          })
        );
        await expect(browserStripTab(c.browser, id)).toContainText("Accepted 1");
        expect((await inspect(c.peer, id)).tree).toContain(
          "Presses 2, keys 0, drops 0, accepted 1"
        );
      }
    );
  } finally {
    release.resolve();
    await new Promise<void>((resolve, reject) => {
      gate.close(err => (err ? reject(err) : resolve()));
      gate.closeAllConnections();
    });
  }
});
