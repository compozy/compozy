import { createElement } from "react";

import type { NeedEntry } from "../../lib/team-run/needs";
import { MINUTE, TEAM_NOW } from "./members";
import { ApprovalControl, QuestionControl } from "./session-asks";

/** The entries of the two waits that only the sessions of the members hold. */
export const QUESTION_ENTRY: NeedEntry = {
  id: "ask-sign-in",
  kind: "question",
  title: "Should a page stay signed in when you move it to another window?",
  member: "s2-native",
  since: TEAM_NOW - 8 * MINUTE,
  ownTitle: true,
  content: createElement(QuestionControl),
};

export const APPROVAL_ENTRY: NeedEntry = {
  id: "ask-command",
  kind: "approval",
  title: "Allow s4-media-journal to fill a test disk?",
  member: "s4-media-journal",
  since: TEAM_NOW - 5 * MINUTE,
  ownTitle: true,
  content: createElement(ApprovalControl),
};
