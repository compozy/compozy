// What an always-on agent's main session says on a list row, a board card, and a phone. Each app
// writes the words.

export {
  alwaysOnAttentionCount,
  alwaysOnAvatarState,
  alwaysOnInstanceRef,
  alwaysOnLine,
  alwaysOnNextCheck,
  alwaysOnRowSummary,
  isAlwaysOnSession,
  isArchivedAlwaysOnSession,
  isAttentionPause,
  isBudgetPause,
  type AlwaysOnLine,
  type AlwaysOnLineTone,
  type AlwaysOnRowSummary,
  type NextCheck,
  type SessionInstanceSummaryPayload,
} from "./session-view";
export { computerReadsAlwaysOnShelf } from "./computer-version";
export {
  briefingText,
  daySections,
  dayTitle,
  freshCount,
  reportDay,
  webLink,
  type DayCard,
  type DayItem,
  type DaySection,
  type DaySectionWords,
  type ReportDay,
} from "./day-card";
