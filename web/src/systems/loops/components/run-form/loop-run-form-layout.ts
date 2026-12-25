import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
// The run form's static pieces, shared with its skeleton so the page's column, its gaps and the
// note under the actions are the same either way. In a module of their own: a component file that
// also exports constants cannot be hot-reloaded without losing component state.

const dryRunSentenceForLocale = (locale = getLocale()) =>
  m.loops_dry_run_checks_your_inputs_without_starting_anything({}, { locale });

/** The idle note under the form. */
export const IDLE_ACTION_NOTE = (locale = getLocale()) =>
  ({ kind: "idle", text: dryRunSentenceForLocale(locale) }) as const;

/** The page's column and the stack of sections inside it. */
export const RUN_FORM_PAGE_CLASS = "flex max-w-2xl min-w-0 flex-col gap-6";
export const RUN_FORM_STACK_CLASS = "flex min-w-0 flex-col gap-6";
