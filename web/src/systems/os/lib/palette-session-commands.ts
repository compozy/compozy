import * as m from "@compozy/i18n/messages/shell_commands";
/** The focused session's palette commands: the label and keywords the query ranks against. */
export const LINK_COMMAND = {
  get label() {
    return m.shell_commands_link_a_pull_request_or_branch();
  },
  keywords: ["pull request", "branch", "link"],
};
export const MOVE_UNDER_COMMAND = {
  get label() {
    return m.shell_commands_move_under_another_session();
  },
  keywords: ["parent", "nest", "move", "top-level"],
};
export const MOVE_TO_COMPUTER_COMMAND = {
  get label() {
    return m.shell_commands_continue_on_another_computer();
  },
  keywords: ["move", "computer", "machine", "remote", "continue", "another"],
};
export const SAME_SETUP_COMMAND = {
  get label() {
    return m.shell_commands_new_session_with_same_setup();
  },
  keywords: ["new", "clear", "clean", "fresh", "empty", "same agent", "same worktree"],
};
export const REWIND_COMMAND = {
  get label() {
    return m.shell_commands_rewind_to_checkpoint();
  },
  keywords: ["rewind", "checkpoint", "rollback", "undo", "restore", "earlier"],
};
