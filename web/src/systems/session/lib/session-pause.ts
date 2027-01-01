import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
/** Client-written copy for the pause and context reports: counts and codes from the daemon. */

export function thingsCount(count: number, locale: Locale) {
  return count === 1
    ? m.transcript_status_1_thing({}, { locale })
    : m.transcript_status_count_things({ count }, { locale });
}

/** "2 things are waiting"; empty when nothing is held. */
export function heldPhrase(held: number, locale: Locale) {
  if (held <= 0) return "";
  return held === 1
    ? m.transcript_status_waiting_one({ things: thingsCount(held, locale) }, { locale })
    : m.transcript_status_waiting_many({ things: thingsCount(held, locale) }, { locale });
}

const BLOCKER = (locale: Locale): Record<string, string> => ({
  get active_turn() {
    return m.transcript_status_im_still_finishing_a_step({}, { locale });
  },
  get session_state_or_interaction() {
    return m.transcript_status_a_question_is_waiting_for_your_answer({}, { locale });
  },
  get pending_interaction() {
    return m.transcript_status_a_question_is_waiting_for_your_answer({}, { locale });
  },
  get queued_input() {
    return m.transcript_status_messages_are_still_waiting_for_me({}, { locale });
  },
  get prompt_admission() {
    return m.transcript_status_a_message_is_still_on_its_way_to({}, { locale });
  },
  get open_swarm() {
    return m.transcript_status_a_swarm_is_still_open({}, { locale });
  },
  get active_goal() {
    return m.transcript_status_a_goal_is_still_running_here({}, { locale });
  },
  get reply_watch() {
    return m.transcript_status_im_waiting_on_a_reply({}, { locale });
  },
  get child_wake() {
    return m.transcript_status_work_i_handed_off_is_still_running({}, { locale });
  },
  get child_delivery() {
    return m.transcript_status_work_i_handed_off_is_still_running({}, { locale });
  },
  get live_descendant() {
    return m.transcript_status_work_i_handed_off_is_still_running({}, { locale });
  },
});

/** What keeps a full conversation from moving on, in plain words, without repeats. */
export function blockerPhrases(blockers: readonly string[], locale: Locale) {
  const phrases = blockers.map(code =>
    code.startsWith("active_monitor:")
      ? m.transcript_status_im_still_watching_for_something_to_happen({}, { locale })
      : (BLOCKER(locale)[code] ??
        m.transcript_status_other_work_is_still_in_progress({}, { locale }))
  );
  return [...new Set(phrases)];
}
