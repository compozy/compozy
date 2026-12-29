import type { SessionPayload } from "@/systems/session/types";

import { EXTREME_POPULATION, serveExtremeMap } from "../fixtures/extreme-map";
import { appWindow, setGlobalScope } from "../fixtures/os-navigation";
import {
  desktopTabIds,
  moveWindowFromCLI,
  openFixtureWindows,
  osShellRuntimeOptions,
  tabForWindow,
  windowManagerSnapshot,
} from "../fixtures/os-shell-wm";
import {
  createNamedSession,
  openPeerPage,
  prepareShell,
  requiredBox,
} from "../fixtures/os-shell-helpers";
import {
  type SwitchProbeRecords,
  attributePeerLongTasks,
  attributeSwitchLongTasks,
  installLongFrameRecorder,
  installLongTaskQuietProbe,
  installPeerConvergenceProbe,
  installSwitchProbe,
  readLongFrames,
  readPeerConvergenceProbe,
  readSwitchProbe,
  waitForLongTaskQuiet,
} from "../fixtures/os-shell-perf-probes";
import { osShellSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";

test.use({ runtimeOptions: osShellRuntimeOptions });

const PERF_APPS = [
  "dashboard",
  "usage",
  "agents",
  "new-tab",
  "loops",
  "automations",
  "marketplace",
  "terminal",
  "settings",
  "vault",
] as const;

test("E2E-023: the 11-tab envelope holds for tab switches, restore, and convergence @perf", async ({
  appPage,
  browser,
  runtime,
}, testInfo) => {
  const workspace = await prepareShell(appPage, runtime);
  const perfWindowIDs = new Map<string, string>();

  const opened = await openFixtureWindows(runtime, workspace.id, PERF_APPS);
  for (const [index, app] of PERF_APPS.entries()) {
    const id = opened[index];
    if (!id) throw new Error(`performance fixture must open ${app}`);
    perfWindowIDs.set(app, id);
  }
  // A second Loops window keeps the envelope at 11 windows.
  const [extraLoopsID] = await openFixtureWindows(runtime, workspace.id, ["loops"]);
  if (!extraLoopsID) throw new Error("performance fixture must open the second loops window");
  perfWindowIDs.set("loops#2", extraLoopsID);

  await appPage.addInitScript(() => {
    const perf = {
      snapshotResponseEnd: null as number | null,
      tabsPlaced: null as number | null,
    };
    Reflect.set(window, "__osPerf", perf);
    new PerformanceObserver(list => {
      for (const entry of list.getEntries()) {
        const url = new URL(entry.name);
        if (url.pathname.endsWith("/window-manager") && perf.snapshotResponseEnd === null) {
          perf.snapshotResponseEnd = entry.startTime + entry.duration;
        }
      }
    }).observe({ type: "resource", buffered: true });
    const placed = () => {
      if (perf.tabsPlaced !== null) return;
      const count = document.querySelectorAll('[data-testid="os-tab-bar"] [role="tab"]').length;
      if (count >= 11) perf.tabsPlaced = performance.now();
    };
    // Init scripts run at document start — observe `document` itself so the
    // hook works before <html>/<body> exist.
    new MutationObserver(placed).observe(document, { childList: true, subtree: true });
    document.addEventListener("DOMContentLoaded", placed, { once: true });
  });
  await appPage.reload({ waitUntil: "domcontentloaded" });
  expect(perfWindowIDs.size).toBe(11);
  const shell = osShellSelectors(appPage);
  for (const id of perfWindowIDs.values()) {
    await expect(shell.tabOfWindow(id)).toHaveCount(1);
  }
  await expect
    .poll(() =>
      appPage.evaluate(() => {
        const perf = Reflect.get(window, "__osPerf") as {
          snapshotResponseEnd: number | null;
          tabsPlaced: number | null;
        };
        if (perf.snapshotResponseEnd === null || perf.tabsPlaced === null) return null;
        return perf.tabsPlaced - perf.snapshotResponseEnd;
      })
    )
    .not.toBeNull();
  const restore = await appPage.evaluate(() => {
    const perf = Reflect.get(window, "__osPerf") as {
      snapshotResponseEnd: number;
      tabsPlaced: number;
    };
    return perf.tabsPlaced - perf.snapshotResponseEnd;
  });
  expect(restore).toBeGreaterThanOrEqual(0);
  expect(restore).toBeLessThan(500);

  // The envelope measures steady-state switching: wait until the main thread has
  // been long-task quiet so the first content burst can't masquerade as switch
  // jank. (networkidle never settles here — the shell keeps WebSocket/SSE
  // connections open by design.)
  await installLongTaskQuietProbe(appPage);
  await waitForLongTaskQuiet(appPage);

  // Switch among the tabs the bar shows without scrolling. Each one is visited
  // once as warm-up: a tab's first mount is lazy app startup, not a switch.
  // The strip is the bar's scrolling viewport: a tab outside its box needs a scroll.
  const barBox = await shell.tabStrip.boundingBox();
  if (!barBox) throw new Error("the tab strip must be measurable");
  const targets: Array<{ x: number; y: number }> = [];
  for (const id of perfWindowIDs.values()) {
    const box = await shell.tabOfWindow(id).boundingBox();
    if (!box || box.x < barBox.x || box.x + box.width > barBox.x + barBox.width) continue;
    targets.push({ x: box.x + box.width / 2, y: box.y + box.height / 2 });
  }
  expect(targets.length).toBeGreaterThanOrEqual(3);
  const switchInput = await appPage.context().newCDPSession(appPage);
  const clickAt = async (point: { x: number; y: number }) => {
    for (const type of ["mousePressed", "mouseReleased"] as const) {
      await switchInput.send("Input.dispatchMouseEvent", {
        type,
        x: point.x,
        y: point.y,
        button: "left",
        buttons: type === "mousePressed" ? 1 : 0,
        clickCount: 1,
      });
    }
  };

  // Long-task probe during 3s of continuous tab switching. Dispatch trusted
  // Chromium input directly: Playwright's mouse helper takes a full DOM snapshot
  // for every traced action, and that recorder work runs on the renderer thread
  // that this envelope is meant to measure.
  let longTasks: number[] = [];
  let switchProbe: SwitchProbeRecords = { switches: [], tasks: [], tooltipsShown: 0, frames: [] };
  let switchCount = 0;
  try {
    for (const target of targets) await clickAt(target);
    await waitForLongTaskQuiet(appPage);
    await installSwitchProbe(appPage);
    const start = Date.now();
    while (Date.now() - start < 3000) {
      const target = targets[switchCount % targets.length];
      if (target) await clickAt(target);
      switchCount += 1;
    }
    switchProbe = await readSwitchProbe(appPage);
    longTasks = switchProbe.tasks.map(task => task.duration);
  } finally {
    await switchInput.detach();
  }
  const worstFrame = longTasks.length > 0 ? Math.max(...longTasks) : 0;
  const appOfWindow = new Map([...perfWindowIDs].map(([app, id]) => [id, app]));

  const peerA = await openPeerPage(browser, runtime);
  const peerB = await openPeerPage(browser, runtime);
  const settingsID = perfWindowIDs.get("settings");
  const vaultID = perfWindowIDs.get("vault");
  const marketplaceID = perfWindowIDs.get("marketplace");
  const loopsID = perfWindowIDs.get("loops");
  if (!settingsID || !vaultID || !marketplaceID || !loopsID) {
    throw new Error("performance fixture must retain its split window IDs");
  }
  let worstPeerTask = 0;
  let peerAttribution: ReturnType<typeof attributePeerLongTasks> = [];
  try {
    const peers = [peerA, peerB];
    for (const peer of peers) {
      for (const id of perfWindowIDs.values()) {
        await expect(osShellSelectors(peer).tabOfWindow(id)).toHaveCount(1);
      }
      await installLongTaskQuietProbe(peer);
      await waitForLongTaskQuiet(peer);
    }
    // Warm the shared topology/convergence path before starting either peer's
    // observer: a split merges two tabs into one. The second split is measured.
    const tabCount = () =>
      windowManagerSnapshot(runtime, workspace.id).then(
        snapshot => desktopTabIds(snapshot, "desktop-default").length
      );
    const warmCount = (await tabCount()) - 1;
    await moveWindowFromCLI(runtime, workspace.id, settingsID, vaultID, "right");
    for (const peer of peers) {
      await expect(osShellSelectors(peer).tabs).toHaveCount(warmCount);
      await waitForLongTaskQuiet(peer);
    }
    const measuredCount = warmCount - 1;
    await Promise.all(peers.map(peer => installPeerConvergenceProbe(peer, measuredCount)));
    await moveWindowFromCLI(runtime, workspace.id, marketplaceID, loopsID, "right");
    const peerProbes = await Promise.all(peers.map(readPeerConvergenceProbe));
    const peerLongTasks = peerProbes.map(probe => probe.tasks.map(task => task.duration));
    peerAttribution = peerProbes.flatMap((probe, index) =>
      attributePeerLongTasks(probe, index === 0 ? "A" : "B")
    );
    for (const peer of peers) {
      await expect(osShellSelectors(peer).tabs).toHaveCount(measuredCount);
    }
    expect(
      tabForWindow(await windowManagerSnapshot(runtime, workspace.id), marketplaceID)?.id
    ).toBe(tabForWindow(await windowManagerSnapshot(runtime, workspace.id), loopsID)?.id);
    worstPeerTask = Math.max(0, ...peerLongTasks.flat());
  } finally {
    await peerA.context().close();
    await peerB.context().close();
  }

  const envelope = {
    restoreMsFromSnapshotResponse: restore,
    switchLongTasksOver50ms: longTasks,
    worstSwitchFrameMs: worstFrame,
    switchesDispatched: switchCount,
    // Which switch each long task followed, and what the frames over 50ms spent their time on.
    switchAttribution: attributeSwitchLongTasks(switchProbe, appOfWindow),
    tooltipsShownDuringSwitches: switchProbe.tooltipsShown,
    worstPeerConvergenceTaskMs: worstPeerTask,
    // Each peer long task with the frame it ran in, and how long before the bar converged.
    peerAttribution,
  };
  // Surfaced on stdout so completion notes can record the measured numbers.
  console.log(`[perf-envelope] ${JSON.stringify(envelope)}`);
  await testInfo.attach("perf-envelope", {
    body: JSON.stringify(envelope, null, 2),
    contentType: "application/json",
  });

  // The dedicated performance census applies the unchanged 50 ms budget to
  // the median of five complete executions. Keep every raw sample above.
});

const MAP_FRAMES = "__mapFrames";
const PAN_MS = 2_000;

/** What the page itself records while the map opens. */
interface MapOpenProbe {
  pressedAt: number;
  readyAt: number | null;
  /** The sessions that each computer represents on the map, by computer ID. */
  population: Record<string, number>;
}

test("PT-001: the map opens and pans with 420 sessions on ten computers @perf", async ({
  appPage,
  runtime,
}, testInfo) => {
  const workspace = await prepareShell(appPage, runtime);
  const { id } = await createNamedSession(runtime, workspace.id, "Plan the release");
  const { session: template } = await runtime.requestJSON<{ session: SessionPayload }>(
    `/api/workspaces/${workspace.id}/sessions/${id}`
  );
  await serveExtremeMap(appPage, runtime, template);
  // Each scope has its own desktop, so the scope changes before the window opens.
  await setGlobalScope(appPage, true);
  await appPage.goto(runtime.url("/sessions"), { waitUntil: "domcontentloaded" });
  const session = appWindow(appPage, "session");
  const mapButton = session
    .getByRole("group", { name: "View" })
    .getByRole("button", { name: "Map" });
  await expect(mapButton).toBeVisible();
  await installLongTaskQuietProbe(appPage);
  await waitForLongTaskQuiet(appPage);

  // The page records its own times, because an assertion polls and would add its interval. The map
  // is open when each computer represents all of its sessions. A group represents its members.
  await appPage.evaluate(expected => {
    const probe: MapOpenProbe = { pressedAt: 0, readyAt: null, population: {} };
    Reflect.set(window, "__mapOpen", probe);
    const pressed = () => {
      probe.pressedAt = performance.now();
    };
    document.addEventListener("click", pressed, { capture: true, once: true });
    const look = () => {
      const population: Record<string, number> = {};
      const places = document.querySelectorAll<HTMLElement>(
        '.fv-stage[aria-busy="false"] .fv-place[data-computer]'
      );
      for (const place of places) {
        let sessions = 0;
        for (const seat of place.querySelectorAll<HTMLElement>(".fv-hit[data-sessions]")) {
          sessions += Number(seat.dataset.sessions);
        }
        population[place.dataset.computer!] = sessions;
      }
      probe.population = population;
      const ids = Object.keys(expected);
      const isWhole =
        places.length === ids.length && ids.every(id => population[id] === expected[id]);
      if (isWhole) {
        probe.readyAt = performance.now();
        return;
      }
      requestAnimationFrame(look);
    };
    requestAnimationFrame(look);
  }, EXTREME_POPULATION);
  const readProbe = () => appPage.evaluate(() => Reflect.get(window, "__mapOpen") as MapOpenProbe);
  await mapButton.click();
  const map = session.getByRole("region", { name: "Map of your computers" });
  await expect
    .poll(async () => (await readProbe()).population, { timeout: 30_000 })
    .toEqual(EXTREME_POPULATION);
  await waitForLongTaskQuiet(appPage);
  const { pressedAt, readyAt, population } = await readProbe();
  if (readyAt === null) throw new Error("the map must represent every session");
  const openMs = Math.round(readyAt - pressedAt);
  const counts = Object.values(population);

  // Trusted input directly, as in the envelope above: the mouse helper takes a DOM snapshot for
  // each action on the thread that this test measures.
  const box = await requiredBox(map);
  // A press on a card or on a control does not pan, so the drag starts on the map itself.
  const ground = await map.evaluate(stage => {
    const { left, top, width, height } = stage.getBoundingClientRect();
    for (const across of [0.5, 0.4, 0.6, 0.3, 0.7]) {
      for (const down of [0.5, 0.4, 0.6, 0.3, 0.7]) {
        const point = { x: left + width * across, y: top + height * down };
        const target = document.elementFromPoint(point.x, point.y);
        if (target && stage.contains(target) && !target.closest("[data-fv-chrome]")) return point;
      }
    }
    return null;
  });
  if (!ground) throw new Error("the map must have free ground to drag");
  const world = map.locator(".fv-world");
  const poseOf = () => world.evaluate(layer => getComputedStyle(layer).transform);
  const before = await poseOf();
  const input = await appPage.context().newCDPSession(appPage);
  const drag = (type: "mousePressed" | "mouseMoved" | "mouseReleased", x: number, y: number) =>
    input.send("Input.dispatchMouseEvent", {
      type,
      x,
      y,
      button: "left",
      buttons: type === "mouseReleased" ? 0 : 1,
      clickCount: 1,
    });
  let moves = 0;
  try {
    await drag("mousePressed", ground.x, ground.y);
    await installLongFrameRecorder(appPage, MAP_FRAMES);
    const start = Date.now();
    while (Date.now() - start < PAN_MS) {
      const turn = ((Date.now() - start) / PAN_MS) * Math.PI * 2.5;
      await drag(
        "mouseMoved",
        ground.x + Math.sin(turn) * box.width * 0.25,
        ground.y + Math.sin(turn) * box.height * 0.15
      );
      moves += 1;
      // One move for each frame that the page paints.
      await appPage.evaluate(
        () => new Promise<void>(resolve => requestAnimationFrame(() => resolve()))
      );
    }
  } finally {
    await drag("mouseReleased", ground.x, ground.y);
    await input.detach();
  }
  const longFrames = await readLongFrames(appPage, MAP_FRAMES);

  const measured = {
    sessions: counts.reduce((sum, count) => sum + count, 0),
    computers: counts.length,
    openMs,
    panMoves: moves,
    worstPanFrameMs: Math.max(0, ...longFrames.map(({ duration }) => duration)),
    panFramesOver50ms: longFrames,
  };
  console.log(`[map-performance] ${JSON.stringify(measured)}`);
  await testInfo.attach("map-performance", {
    body: JSON.stringify(measured, null, 2),
    contentType: "application/json",
  });
  // The performance census applies the budgets to the median of five executions: 3 seconds to open
  // the map, and 50 ms for the longest frame of the pan (`magefiles/gotest_census_perf.go`).
  expect(openMs).toBeGreaterThan(0);
  expect(await poseOf()).not.toBe(before);
});
