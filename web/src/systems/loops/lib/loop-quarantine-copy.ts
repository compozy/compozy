import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";

import { isSingular } from "@/lib/plural";

import type { BulkQuarantineAction } from "./loop-quarantine-recovery";

/** Repeats an action at once for the steps that it did not reach. */
export function repeatLeftLabel(
  action: BulkQuarantineAction,
  count: number,
  locale: Locale
): string {
  const singular = isSingular(count, locale);
  if (action === "requeue") {
    return singular
      ? m.loops_retry_the_left_one({ count }, { locale })
      : m.loops_retry_the_left_other({ count }, { locale });
  }
  if (action === "cancel") {
    return singular
      ? m.loops_cancel_the_left_one({ count }, { locale })
      : m.loops_cancel_the_left_other({ count }, { locale });
  }
  return singular
    ? m.loops_change_the_left_one({ count }, { locale })
    : m.loops_change_the_left_other({ count }, { locale });
}

/** Opens the change dialog for the steps that have no change yet. */
export function openChangeLeftLabel(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.loops_open_change_the_left_one({ count }, { locale })
    : m.loops_open_change_the_left_other({ count }, { locale });
}

/** Opens the retry dialog for the steps that have a change. */
export function openRetryChangedLabel(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.loops_open_retry_the_changed_one({ count }, { locale })
    : m.loops_open_retry_the_changed_other({ count }, { locale });
}

/** Tells what a retry does to the changed steps and to the steps that still wait for a change. */
export function retryChangedDescription(changed: number, left: number, locale: Locale): string {
  const runAgain = isSingular(changed, locale)
    ? m.loops_updated_steps_run_again_one({ count: changed }, { locale })
    : m.loops_updated_steps_run_again_other({ count: changed }, { locale });
  const stay = isSingular(left, locale)
    ? m.loops_unchanged_steps_stay_here_one({ count: left }, { locale })
    : m.loops_unchanged_steps_stay_here_other({ count: left }, { locale });
  return `${runAgain} ${stay}`;
}
