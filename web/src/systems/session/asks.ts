/**
 * The asks of sessions outside their own window, gathered in one place for surfaces such as the
 * map: the pending asks of each computer, and one function that answers an ask on the computer of
 * its session.
 */
export {
  SESSION_ASK_CHOICE_LIMIT,
  sessionAsks,
  type SessionAsk,
  type SessionAskChoice,
} from "./lib/session-asks";
export {
  answerSessionAsk,
  type AnswerSessionAskFailure,
  type AnswerSessionAskInput,
  type AnswerSessionAskResult,
} from "./lib/session-ask-answer";
export {
  useAllComputersSessionAsks,
  type AllComputersSessionAsks,
} from "./hooks/use-all-computers-session-asks";
