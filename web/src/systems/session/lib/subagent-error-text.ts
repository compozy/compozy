import type { Locale } from "@compozy/i18n";
import * as computers from "@compozy/i18n/messages/computers";
import * as daemonErrors from "@compozy/i18n/messages/daemon_errors";
import * as m from "@compozy/i18n/messages/session_subagents";

import { knownCandidateStateText } from "@/systems/computers/lib/placement-candidates";

import type { SubagentFailureView, SubagentView } from "../components/subagents/types";

type FailureSentence = (computer: string, locale: Locale, name: string | null) => string;

const notAccepted: FailureSentence = (computer, locale) =>
  m.session_subagents_failure_not_accepted({ computer }, { locale });
const updateRequired: FailureSentence = (computer, locale) =>
  m.session_subagents_failure_update_required({ computer }, { locale });

/** The codes that have their own sentence. The state of a candidate goes into one shared sentence. */
const FAILURE_SENTENCES: ReadonlyMap<string, FailureSentence> = new Map<string, FailureSentence>([
  [
    "computer_not_ready",
    (computer, locale) => m.session_subagents_failure_cannot_run({ computer }, { locale }),
  ],
  ["computer_update_required", updateRequired],
  ["update_required", updateRequired],
  [
    "automatic_limit_reached",
    (computer, locale) => computers.computers_placement_source_full_plain({ computer }, { locale }),
  ],
  [
    "local_execution_disabled",
    (computer, locale) =>
      computers.computers_placement_source_execution_disabled({ computer }, { locale }),
  ],
  [
    "no_eligible_computer",
    (_, locale) => daemonErrors.daemon_errors_no_eligible_computer({}, { locale }),
  ],
  ["code_too_large", (_, locale) => daemonErrors.daemon_errors_code_too_large({}, { locale })],
  ["files_too_large", (_, locale) => daemonErrors.daemon_errors_files_too_large({}, { locale })],
  ["file_not_allowed", (_, locale) => daemonErrors.daemon_errors_file_not_allowed({}, { locale })],
  [
    "file_path_conflict",
    (computer, locale, path) =>
      path
        ? m.session_subagents_failure_file_path_conflict_path({ path, computer }, { locale })
        : m.session_subagents_failure_file_path_conflict({ computer }, { locale }),
  ],
  [
    "file_transfer_failed",
    (_, locale) => daemonErrors.daemon_errors_file_transfer_failed({}, { locale }),
  ],
  [
    "delegation_not_found",
    (computer, locale) => m.session_subagents_failure_not_found({ computer }, { locale }),
  ],
  [
    "delegation_failed",
    (computer, locale) => m.session_subagents_failure_failed({ computer }, { locale }),
  ],
  ["removed", (computer, locale) => m.session_subagents_no_longer_linked({ computer }, { locale })],
  [
    "canceled",
    (computer, locale) => m.session_subagents_failure_canceled({ computer }, { locale }),
  ],
  [
    "spawn_hook_denied",
    (computer, locale) => m.session_subagents_failure_spawn_hook_denied({ computer }, { locale }),
  ],
  ["invalid_request", notAccepted],
  ["missing_part", notAccepted],
  ["remote_caller_invalid", notAccepted],
  ["remote_caller_stale", notAccepted],
]);

function failureText(
  { code, name }: SubagentFailureView,
  computer: string,
  locale: Locale
): string | null {
  const sentence = FAILURE_SENTENCES.get(code);
  if (sentence) return sentence(computer, locale, name);
  const state = knownCandidateStateText(code, locale);
  if (state === null) return null;
  return name
    ? m.session_subagents_failure_cannot_run_name({ computer, state, name }, { locale })
    : m.session_subagents_failure_cannot_run_state({ computer, state }, { locale });
}

/**
 * Why the subagent failed, in the language of the app when the other computer gave a known code.
 * Each other failure keeps the text of the daemon.
 */
export function subagentErrorText(
  { computer, error }: Pick<SubagentView, "computer" | "error">,
  locale: Locale
): string {
  const known = computer?.failure ? failureText(computer.failure, computer.name, locale) : null;
  return known ?? error ?? "";
}
