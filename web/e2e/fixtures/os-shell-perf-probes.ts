import type { Page } from "@playwright/test";

export interface LongFrameRecord {
  start: number;
  duration: number;
  blockingDuration: number;
  /** Time from the frame's render start to its end: rAF, style, layout, paint. */
  renderMs: number | null;
  /** Time from style and layout start to the frame's end. */
  styleAndLayoutMs: number | null;
  scripts: Array<{
    invoker: string;
    invokerType: string;
    source: string;
    duration: number;
    forcedStyleAndLayoutMs: number;
  }>;
}

export interface SwitchProbeRecords {
  /** Each tab press, by the lead window of the pressed tab. */
  switches: Array<{ at: number; windowId: string | null }>;
  tasks: Array<{ start: number; duration: number }>;
  /** Tooltip popups mounted during the run. */
  tooltipsShown: number;
  frames: LongFrameRecord[];
}

/**
 * Records long tasks on the peer until its tab bar renders `expectedTabs` tabs, i.e. until a
 * remote layout command has converged into this client's bar.
 */
export interface PeerConvergenceRecords {
  tasks: Array<{ start: number; duration: number }>;
  /** When the bar showed the expected tabs, two frames later. */
  convergedAt: number;
  frames: LongFrameRecord[];
}

const SWITCH_FRAMES = "__osSwitchFrames";
const PEER_FRAMES = "__osPeerFrames";

/**
 * Records, page side under `key`, every long animation frame over 50ms with its five slowest
 * scripts and the share of render and of style and layout. It only observes.
 */
export async function installLongFrameRecorder(page: Page, key: string): Promise<void> {
  await page.evaluate(key => {
    const recorder = { frames: [] as unknown[], flush: () => {} };
    Reflect.set(window, key, recorder);
    if (!PerformanceObserver.supportedEntryTypes.includes("long-animation-frame")) return;
    const rounded = (value: number) => Math.round(value * 10) / 10;
    const record = (entries: PerformanceEntryList) => {
      for (const entry of entries) {
        if (entry.duration <= 50) continue;
        const frame = entry as PerformanceEntry & {
          blockingDuration: number;
          renderStart: number;
          styleAndLayoutStart: number;
          scripts: Array<{
            invoker: string;
            invokerType: string;
            sourceURL: string;
            sourceFunctionName: string;
            sourceCharPosition: number;
            duration: number;
            forcedStyleAndLayoutDuration: number;
          }>;
        };
        const end = frame.startTime + frame.duration;
        recorder.frames.push({
          start: rounded(frame.startTime),
          duration: rounded(frame.duration),
          blockingDuration: rounded(frame.blockingDuration),
          renderMs: frame.renderStart > 0 ? rounded(end - frame.renderStart) : null,
          styleAndLayoutMs:
            frame.styleAndLayoutStart > 0 ? rounded(end - frame.styleAndLayoutStart) : null,
          scripts: [...frame.scripts]
            .sort((left, right) => right.duration - left.duration)
            .slice(0, 5)
            .map(script => ({
              invoker: script.invoker,
              invokerType: script.invokerType,
              source: `${script.sourceURL.split("/").pop() ?? ""}:${script.sourceFunctionName}@${script.sourceCharPosition}`,
              duration: rounded(script.duration),
              forcedStyleAndLayoutMs: rounded(script.forcedStyleAndLayoutDuration),
            })),
        });
      }
    };
    const observer = new PerformanceObserver(list => record(list.getEntries()));
    observer.observe({ type: "long-animation-frame", buffered: false });
    recorder.flush = () => record(observer.takeRecords());
  }, key);
}

/** The frames recorded under `key`, including those the observer has not delivered yet. */
export async function readLongFrames(page: Page, key: string): Promise<LongFrameRecord[]> {
  return await page.evaluate(key => {
    const recorder = Reflect.get(window, key) as
      | { frames: LongFrameRecord[]; flush: () => void }
      | undefined;
    if (!recorder) return [];
    recorder.flush();
    return recorder.frames;
  }, key);
}

/** The frame a long task ran in, if one was recorded. */
export function frameOfTask(
  frames: readonly LongFrameRecord[],
  task: { start: number }
): LongFrameRecord | null {
  return (
    frames.find(
      entry => entry.start <= task.start + 1 && task.start < entry.start + entry.duration
    ) ?? null
  );
}

/**
 * Records, page side, every tab press of the switching run with the long tasks and long
 * animation frames it produced. It only observes: the envelope's assertions read the same
 * long-task durations as before.
 */
export async function installSwitchProbe(page: Page): Promise<void> {
  await page.evaluate(() => {
    const records = {
      switches: [] as Array<{ at: number; windowId: string | null }>,
      tasks: [] as Array<{ start: number; duration: number }>,
      tooltipsShown: 0,
    };
    Reflect.set(window, "__osSwitchProbe", records);
    // A tooltip popup mounted while switching: presses that open and position a popup.
    new MutationObserver(changes => {
      for (const change of changes) {
        for (const node of change.addedNodes) {
          if (!(node instanceof Element)) continue;
          if (node.matches('[data-slot="tooltip-content"]')) records.tooltipsShown += 1;
          else
            records.tooltipsShown += node.querySelectorAll('[data-slot="tooltip-content"]').length;
        }
      }
    }).observe(document.body, { childList: true, subtree: true });
    document.addEventListener(
      "pointerdown",
      event => {
        const tab = event.target instanceof Element ? event.target.closest('[role="tab"]') : null;
        if (!(tab instanceof HTMLElement)) return;
        records.switches.push({
          at: event.timeStamp,
          windowId: tab.dataset.leadWindowId ?? null,
        });
      },
      { capture: true }
    );
    new PerformanceObserver(list => {
      for (const entry of list.getEntries()) {
        records.tasks.push({ start: entry.startTime, duration: entry.duration });
      }
    }).observe({ type: "longtask", buffered: false });
  });
  await installLongFrameRecorder(page, SWITCH_FRAMES);
}

export async function readSwitchProbe(page: Page): Promise<SwitchProbeRecords> {
  // Read at once, as the envelope always has: the measured window ends with the last press.
  const probe = await page.evaluate(
    () => Reflect.get(window, "__osSwitchProbe") as Omit<SwitchProbeRecords, "frames">
  );
  return { ...probe, frames: await readLongFrames(page, SWITCH_FRAMES) };
}

/** Each long task with the tab press it followed (the latest press at or before its start). */
export function attributeSwitchLongTasks(
  probe: SwitchProbeRecords,
  appOfWindow: ReadonlyMap<string, string>
) {
  return probe.tasks.map(task => {
    let pressIndex = -1;
    probe.switches.forEach((entry, index) => {
      if (entry.at <= task.start) pressIndex = index;
    });
    const press = pressIndex < 0 ? undefined : probe.switches[pressIndex];
    const previous = pressIndex > 0 ? probe.switches[pressIndex - 1] : undefined;
    const frame = frameOfTask(probe.frames, task);
    const appOf = (windowId: string | null | undefined) =>
      windowId ? (appOfWindow.get(windowId) ?? windowId) : null;
    return {
      durationMs: Math.round(task.duration),
      afterSwitchTo: appOf(press?.windowId),
      switchedFrom: appOf(previous?.windowId),
      msAfterPress: press === undefined ? null : Math.round(task.start - press.at),
      pressIndex,
      frame,
    };
  });
}

export async function installLongTaskQuietProbe(page: Page): Promise<void> {
  await page.evaluate(() => {
    const settle = { last: performance.now() };
    Reflect.set(window, "__osSettle", settle);
    new PerformanceObserver(list => {
      for (const entry of list.getEntries()) {
        settle.last = Math.max(settle.last, entry.startTime + entry.duration);
      }
    }).observe({ type: "longtask", buffered: true });
  });
}

export async function waitForLongTaskQuiet(page: Page): Promise<void> {
  await page.waitForFunction(() => {
    const settle = Reflect.get(window, "__osSettle") as { last: number };
    return performance.now() - settle.last > 600;
  });
}

export async function installPeerConvergenceProbe(page: Page, expectedTabs: number): Promise<void> {
  await page.evaluate(expectedTabs => {
    const bar = document.querySelector<HTMLElement>('[data-testid="os-tab-bar"]');
    if (!bar) throw new Error("the tab bar must be mounted before measurement");

    const tasks: Array<{ start: number; duration: number }> = [];
    const push = (entries: PerformanceEntryList) => {
      for (const entry of entries) tasks.push({ start: entry.startTime, duration: entry.duration });
    };
    const longTasks = new PerformanceObserver(list => push(list.getEntries()));
    longTasks.observe({ type: "longtask", buffered: false });

    let resolveProbe: (records: Omit<PeerConvergenceRecords, "frames">) => void = () => {};
    const result = new Promise<Omit<PeerConvergenceRecords, "frames">>(resolve => {
      resolveProbe = resolve;
    });
    Reflect.set(window, "__osPeerConvergence", result);

    const converged = () => bar.querySelectorAll('[role="tab"]').length === expectedTabs;
    const mutations = new MutationObserver(() => {
      if (!converged()) return;
      mutations.disconnect();
      requestAnimationFrame(() => {
        requestAnimationFrame(() => {
          push(longTasks.takeRecords());
          longTasks.disconnect();
          resolveProbe({ tasks, convergedAt: performance.now() });
        });
      });
    });
    mutations.observe(bar, { childList: true, subtree: true });
  }, expectedTabs);
  await installLongFrameRecorder(page, PEER_FRAMES);
}

export async function readPeerConvergenceProbe(page: Page): Promise<PeerConvergenceRecords> {
  const probe = await page.evaluate(async () => {
    const result = Reflect.get(window, "__osPeerConvergence") as
      | Promise<Omit<PeerConvergenceRecords, "frames">>
      | undefined;
    if (!result) throw new Error("peer convergence probe must be installed before it is read");
    return await result;
  });
  // The measured window ends where the long tasks stopped being collected.
  const frames = (await readLongFrames(page, PEER_FRAMES)).filter(
    frame => frame.start <= probe.convergedAt
  );
  return { ...probe, frames };
}

/** Each peer long task with the frame it ran in and how long before the bar converged. */
export function attributePeerLongTasks(probe: PeerConvergenceRecords, peer: string) {
  return probe.tasks.map(task => ({
    peer,
    durationMs: Math.round(task.duration),
    msBeforeConverged: Math.round(probe.convergedAt - task.start),
    frame: frameOfTask(probe.frames, task),
  }));
}
