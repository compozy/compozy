import { useEffect, useState } from "react";

/** How far the bar of a load is. `stalled` is a load that is slow, not one that failed. */
export type BrowserLoadStage = "hidden" | "start" | "middle" | "late" | "stalled" | "done";

/** The bar slows down as it moves toward the end, which only the page can reach. */
const steps = [
  { stage: "start", after: 200 },
  { stage: "middle", after: 1_000 },
  { stage: "late", after: 4_000 },
  { stage: "stalled", after: 10_000 },
] as const satisfies readonly { stage: BrowserLoadStage; after: number }[];
const doneFor = 300;

/** The stage of a load. A new `attempt` starts the time again during a load. */
export function useBrowserLoadStage(loading: boolean, attempt: number): BrowserLoadStage {
  const [load, setLoad] = useState<{
    loading: boolean;
    attempt: number;
    stage: BrowserLoadStage;
  }>({ loading, attempt, stage: "hidden" });
  if (load.loading !== loading || load.attempt !== attempt) {
    const ended = load.loading && !loading && load.stage !== "hidden";
    setLoad({ loading, attempt, stage: ended ? "done" : "hidden" });
  }
  useEffect(() => {
    const show = (stage: BrowserLoadStage) =>
      setLoad(current => (current.stage === stage ? current : { ...current, stage }));
    const timers = loading
      ? steps.map(({ stage, after }) => setTimeout(() => show(stage), after))
      : [setTimeout(() => show("hidden"), doneFor)];
    return () => timers.forEach(clearTimeout);
  }, [loading, attempt]);
  return load.stage;
}
