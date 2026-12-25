import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
/**
 * The roster's closed column set; a further column is a design decision, not a
 * typo. Project is the All projects listing's identity column (`_uiux.md` S5).
 */
export type LoopRunColumnKey = "loop" | "project" | "status" | "progress" | "started" | "duration";

export interface LoopRunColumn {
  key: LoopRunColumnKey;
  label: string;
  className?: string;
}

/**
 * Each group is its own table, so its columns line up with the next group only when every table
 * gives them the same width. These widths hold the longest usual value in each language, and the
 * Loop column takes the rest.
 */
const COLUMN_WIDTH: Partial<Record<LoopRunColumnKey, string>> = {
  loop: "w-full",
  status: "min-w-36",
  progress: "min-w-48",
  started: "min-w-52",
  duration: "min-w-29",
};

/** With the Project column the widths wait for a wide card, or the table would scroll sideways. */
const COLUMN_WIDTH_WITH_PROJECT: Partial<Record<LoopRunColumnKey, string>> = {
  loop: "w-full",
  project: "@5xl/roster:min-w-32",
  status: "@5xl/roster:min-w-36",
  progress: "@5xl/roster:min-w-48",
  started: "@5xl/roster:min-w-52",
  duration: "@5xl/roster:min-w-29",
};

/** A group's card: the container that `COLUMN_WIDTH_WITH_PROJECT` measures. */
export const ROSTER_CARD_CLASS = "@container/roster overflow-hidden rounded-lg bg-card shadow-card";

/** The Loop cell: it takes the free width and truncates, and leaves Status in view on a phone. */
export const LOOP_CELL_CLASS = "w-full min-w-40 max-w-0";

/** Gens / Best / Budget are demoted to the run page. */
export const COLUMNS = (locale = getLocale()): readonly LoopRunColumn[] => [
  { key: "loop", label: m.loops_loop({}, { locale }) },
  { key: "status", label: m.loops_status({}, { locale }) },
  { key: "progress", label: m.loops_progress({}, { locale }) },
  { key: "started", label: m.loops_started({}, { locale }) },
  { key: "duration", label: m.loops_duration({}, { locale }) },
];

/** The All projects listing's identity column, after the Loop. */
export const PROJECT_COLUMN = (locale = getLocale()): LoopRunColumn => ({
  key: "project",
  label: m.loops_project({}, { locale }),
});

/** The columns a roster prints: Project joins only under All projects. */
export function rosterColumns(
  withProject: boolean,
  locale = getLocale()
): readonly LoopRunColumn[] {
  const columns = withProject
    ? [COLUMNS(locale)[0], PROJECT_COLUMN(locale), ...COLUMNS(locale).slice(1)]
    : COLUMNS(locale);
  const widths = withProject ? COLUMN_WIDTH_WITH_PROJECT : COLUMN_WIDTH;
  return columns.map(column => ({ ...column, className: widths[column.key] }));
}
