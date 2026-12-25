import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
/** The focused session's palette commands: the label and keywords the query ranks against. */
export const LINK_COMMAND = {
  label: (locale: Locale) => m.shell_commands_link_a_pull_request_or_branch({}, { locale }),
  keywords: ["pull request", "branch", "link"],
};
export const MOVE_UNDER_COMMAND = {
  label: (locale: Locale) => m.shell_commands_move_under_another_session({}, { locale }),
  keywords: ["parent", "nest", "move", "top-level"],
};
export const MOVE_TO_COMPUTER_COMMAND = {
  label: (locale: Locale) => m.shell_commands_continue_on_another_computer({}, { locale }),
  keywords: ["move", "computer", "machine", "remote", "continue", "another"],
};
export const SAME_SETUP_COMMAND = {
  label: (locale: Locale) => m.shell_commands_new_session_with_same_setup({}, { locale }),
  keywords: ["new", "clear", "clean", "fresh", "empty", "same agent", "same worktree"],
};
export const REWIND_COMMAND = {
  label: (locale: Locale) => m.shell_commands_rewind_to_checkpoint({}, { locale }),
  keywords: ["rewind", "checkpoint", "rollback", "undo", "restore", "earlier"],
};
