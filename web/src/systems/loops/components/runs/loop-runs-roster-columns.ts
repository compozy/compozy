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

/** Gens / Best / Budget are demoted to the run page. */
export const COLUMNS = (locale = getLocale()): readonly LoopRunColumn[] => [
  { key: "loop", label: m.loops_loop({}, { locale }), className: "w-full" },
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
  return withProject
    ? [COLUMNS(locale)[0], PROJECT_COLUMN(locale), ...COLUMNS(locale).slice(1)]
    : COLUMNS(locale);
}
