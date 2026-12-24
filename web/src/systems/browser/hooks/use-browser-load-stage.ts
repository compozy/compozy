import { useEffect, useState } from "react";

/** How far the bar of a load is. `stalled` is a load that is slow, not one that failed. */
export type BrowserLoadStage = "hidden" | "start" | "middle" | "late" | "stalled" | "done";

interface Step {
  stage: BrowserLoadStage;
  after: number;
}

/** The bar slows down as it moves toward the end, which only the page can reach. */
const steps: readonly Step[] = [
  { stage: "start", after: 200 },
  { stage: "middle", after: 1_000 },
  { stage: "late", after: 4_000 },
  { stage: "stalled", after: 10_000 },
];
const end: readonly Step[] = [{ stage: "hidden", after: 300 }];

interface Load {
  loading: boolean;
  /** When the last navigation of this client started. */
  startedAt: number;
  /** The navigation that the daemon reports. It changes with each load, whoever starts it. */
  navigationId: number | undefined;
}

interface LoadState extends Load {
  stage: BrowserLoadStage;
  /** A navigation of this client that the daemon did not report yet. */
  unreported: boolean;
  attempt: number;
}

function nextLoad(last: LoadState, load: Load): LoadState {
  const started = load.startedAt !== last.startedAt;
  const reported = load.navigationId !== last.navigationId;
  // The first report after a start here is the same load, so its time continues.
  const replaced = started || (reported && !last.unreported);
  const unreported = started || (last.unreported && !reported);
  if (load.loading === last.loading && !(load.loading && replaced))
    return { ...last, ...load, unreported };
  const ended = last.loading && !load.loading && last.stage !== "hidden";
  return { ...load, unreported, attempt: last.attempt + 1, stage: ended ? "done" : "hidden" };
}

/** The stage of a load. Another load during a load starts the time again. */
export function useBrowserLoadStage(
  loading: boolean,
  startedAt = 0,
  navigationId?: number
): BrowserLoadStage {
  const [load, setLoad] = useState<LoadState>({
    loading,
    startedAt,
    navigationId,
    stage: "hidden",
    unreported: false,
    attempt: 0,
  });
  if (
    load.loading !== loading ||
    load.startedAt !== startedAt ||
    load.navigationId !== navigationId
  )
    setLoad(nextLoad(load, { loading, startedAt, navigationId }));
  const { attempt } = load;
  useEffect(() => {
    const show = (stage: BrowserLoadStage) =>
      setLoad(current => (current.stage === stage ? current : { ...current, stage }));
    const plan = loading ? steps : end;
    const timers = plan.map(({ stage, after }) => setTimeout(() => show(stage), after));
    return () => timers.forEach(timer => clearTimeout(timer));
  }, [loading, attempt]);
  return load.stage;
}
