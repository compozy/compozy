import * as m from "@compozy/i18n/messages/transcript_status";
/** Client-written copy for the pause and context reports: counts and codes from the daemon. */

export function thingsCount(count: number) {
  return count === 1 ? m.transcript_status_1_thing() : m.transcript_status_count_things({ count });
}

/** "2 things are waiting"; empty when nothing is held. */
export function heldPhrase(held: number) {
  if (held <= 0) return "";
  return held === 1
    ? m.transcript_status_waiting_one({ things: thingsCount(held) })
    : m.transcript_status_waiting_many({ things: thingsCount(held) });
}

const BLOCKER: Record<string, string> = {
  get active_turn() {
    return m.transcript_status_im_still_finishing_a_step();
  },
  get session_state_or_interaction() {
    return m.transcript_status_a_question_is_waiting_for_your_answer();
  },
  get pending_interaction() {
    return m.transcript_status_a_question_is_waiting_for_your_answer();
  },
  get queued_input() {
    return m.transcript_status_messages_are_still_waiting_for_me();
  },
  get prompt_admission() {
    return m.transcript_status_a_message_is_still_on_its_way_to();
  },
  get active_goal() {
    return m.transcript_status_a_goal_is_still_running_here();
  },
  get reply_watch() {
    return m.transcript_status_im_waiting_on_a_reply();
  },
  get child_wake() {
    return m.transcript_status_work_i_handed_off_is_still_running();
  },
  get child_delivery() {
    return m.transcript_status_work_i_handed_off_is_still_running();
  },
  get live_descendant() {
    return m.transcript_status_work_i_handed_off_is_still_running();
  },
};

/** What keeps a full conversation from moving on, in plain words, without repeats. */
export function blockerPhrases(blockers: readonly string[]) {
  const phrases = blockers.map(code =>
    code.startsWith("active_monitor:")
      ? m.transcript_status_im_still_watching_for_something_to_happen()
      : (BLOCKER[code] ?? m.transcript_status_other_work_is_still_in_progress())
  );
  return [...new Set(phrases)];
}
