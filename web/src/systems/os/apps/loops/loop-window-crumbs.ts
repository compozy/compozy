import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_apps";
import { type TopbarCrumb, type TopbarSlotValue, formatRelativeTime } from "@compozy/ui";

export type LoopRunsTrailOptions =
  | {
      level: "runs";
      openLoops: () => void;
      onBack: () => void;
    }
  | {
      level: "run";
      openLoops: () => void;
      openRuns: () => void;
      openLoop?: () => void;
      loopName?: string;
      /** From `loopRunCrumbLabel`. */
      runLabel: string;
      onBack: () => void;
    }
  | {
      level: "compare";
      openLoops: () => void;
      openRuns: () => void;
      openLoop?: () => void;
      openRun: () => void;
      loopName?: string;
      /** From `loopRunCrumbLabel`. */
      runLabel: string;
      onBack: () => void;
    };

/**
 * Names a run by when it started, and only "Run" until the run loads. The run id is not a name: it
 * stays in About.
 */
export function loopRunCrumbLabel(
  run: { created_at: string } | null | undefined,
  now: number,
  locale: Locale = getLocale()
): string {
  if (!run) return m.shell_apps_loop_run({}, { locale });
  return m.shell_apps_run_from(
    { relativeTime: formatRelativeTime(run.created_at, now, locale) },
    { locale }
  );
}

/**
 * Window-local drill-in trail for the Loops run area.
 * List: Loops › Runs. Detail: Loops › Runs › {loopName}? › {runLabel}.
 * Compare: Loops › Runs › {loopName}? › {runLabel} › Compare.
 */
export function loopRunsTrail(
  options: LoopRunsTrailOptions,
  locale: Locale = getLocale()
): Pick<TopbarSlotValue, "crumb" | "crumbs" | "onBack"> {
  const loops: TopbarCrumb = {
    id: "loops",
    label: m.shell_apps_loops({}, { locale }),
    onSelect: options.openLoops,
  };

  if (options.level === "runs") {
    return { crumb: m.shell_apps_runs({}, { locale }), crumbs: [loops], onBack: options.onBack };
  }

  const runs: TopbarCrumb = {
    id: "runs",
    label: m.shell_apps_runs({}, { locale }),
    onSelect: options.openRuns,
  };
  const loop = loopCrumb(options.loopName, options.openLoop);
  const parents = loop === undefined ? [loops, runs] : [loops, runs, loop];

  if (options.level === "run") {
    return { crumb: options.runLabel, crumbs: parents, onBack: options.onBack };
  }

  return {
    crumb: m.shell_apps_compare({}, { locale }),
    crumbs: [...parents, { id: "run", label: options.runLabel, onSelect: options.openRun }],
    onBack: options.onBack,
  };
}

function loopCrumb(
  loopName: string | undefined,
  openLoop: (() => void) | undefined
): TopbarCrumb | undefined {
  if (loopName === undefined || loopName === "" || openLoop === undefined) {
    return undefined;
  }
  return { id: "loop", label: loopName, onSelect: openLoop };
}
