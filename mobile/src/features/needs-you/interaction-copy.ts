import { isDestructivePermissionChoice, type InteractionState } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_needs_you";
import Ban from "lucide-react-native/icons/ban";
import Check from "lucide-react-native/icons/check";
import CircleSlash from "lucide-react-native/icons/circle-slash";
import Clock from "lucide-react-native/icons/clock";
import Monitor from "lucide-react-native/icons/monitor";

import type { IconComponent } from "@/components/ui";
import type { ThemeColorToken } from "@/theme/use-theme-color";

import type { AnswerProblem } from "./answer-refusal";
import type { AnswerPhase } from "./needs-you-store";

type Words = (inputs: Record<string, never>, options: { locale: Locale }) => string;

/** Choice and receipt text of the ACP decisions. The choices match the desktop. */
const DECISIONS: Record<string, { choice: Words; short?: Words; done: Words }> = {
  "allow-once": {
    choice: m.mobile_needs_you_allow_once,
    short: m.mobile_needs_you_allow_once_short,
    done: m.mobile_needs_you_allowed_once,
  },
  "allow-session": {
    choice: m.mobile_needs_you_allow_session,
    short: m.mobile_needs_you_allow_session_short,
    done: m.mobile_needs_you_allowed_session,
  },
  "allow-always": {
    choice: m.mobile_needs_you_always_allow,
    done: m.mobile_needs_you_always_allowed,
  },
  "reject-once": { choice: m.mobile_needs_you_dont_allow, done: m.mobile_needs_you_not_allowed },
  "reject-always": {
    choice: m.mobile_needs_you_never_allow,
    done: m.mobile_needs_you_never_allowed,
  },
};

/** The decisions of a reach question that do not mean what their ID says. */
const REACH_DECISIONS: typeof DECISIONS = {
  // The computer remembers the rejection of a place only until the session ends.
  "reject-always": { choice: m.mobile_needs_you_reject, done: m.mobile_needs_you_rejected_session },
};

function decisionWords(decision: string, reach: boolean) {
  return (reach ? REACH_DECISIONS[decision] : undefined) ?? DECISIONS[decision];
}

/** An agent can offer a decision that this build does not know. Its ID becomes the label. */
function readable(decision: string): string {
  const words = decision.replace(/[-_]+/g, " ").trim();
  return words.charAt(0).toUpperCase() + words.slice(1);
}

export function decisionLabel(decision: string, locale: Locale, reach = false): string {
  return decisionWords(decision, reach)?.choice({}, { locale }) ?? readable(decision);
}

/** The label of a choice between two other ones, where the full Portuguese label does not fit. */
export function decisionShortLabel(decision: string, locale: Locale, reach = false): string {
  return (
    decisionWords(decision, reach)?.short?.({}, { locale }) ??
    decisionLabel(decision, locale, reach)
  );
}

export function decisionDoneLabel(decision: string, locale: Locale, reach = false): string {
  return decisionWords(decision, reach)?.done({}, { locale }) ?? readable(decision);
}

/** The sentence of a failed answer. `computerName` is empty while the phone does not know it. */
export function problemText(problem: AnswerProblem, computerName: string, locale: Locale): string {
  const computer = computerName || m.mobile_needs_you_your_computer({}, { locale });
  switch (problem) {
    case "queue-full":
      return m.mobile_needs_you_queue_full({}, { locale });
    case "access-unconfirmed":
      return m.mobile_needs_you_access_unconfirmed({ computer }, { locale });
    case "unreachable":
      return m.mobile_needs_you_computer_unreachable({ computer }, { locale });
    case "refused":
      return computerName
        ? m.mobile_needs_you_answer_refused({ computer }, { locale })
        : m.mobile_needs_you_answer_refused_unnamed({}, { locale });
  }
}

type AnsweredFirst = Extract<InteractionState, { kind: "already-answered" }>;

function answeredFirstText({ resolvedBy }: AnsweredFirst, locale: Locale): string {
  switch (resolvedBy.kind) {
    case "computer":
      return m.mobile_needs_you_already_answered_computer({}, { locale });
    case "agent":
      return m.mobile_needs_you_already_answered_agent({}, { locale });
    case "system":
      return m.mobile_needs_you_expired({}, { locale });
    case "device":
      if (resolvedBy.deviceName) {
        return m.mobile_needs_you_already_answered_on(
          { device: resolvedBy.deviceName },
          { locale }
        );
      }
      return m.mobile_needs_you_already_answered_other_device({}, { locale });
    case "unknown":
      return m.mobile_needs_you_already_answered_other_device({}, { locale });
  }
}

export interface OutcomePresentation {
  icon: IconComponent;
  color: ThemeColorToken;
  title: string;
  detail: string | null;
}

const quiet = (icon: IconComponent, title: string): OutcomePresentation => ({
  icon,
  color: "muted-foreground",
  title,
  detail: null,
});

/**
 * How a card shows a request that has an outcome. `answer` is what this phone sent, and `reach`
 * is true for a question about a place.
 */
export function presentOutcome(
  state: InteractionState,
  options: { question: boolean; reach?: boolean; answer?: string | null },
  locale: Locale
): OutcomePresentation {
  switch (state.kind) {
    case "answered": {
      const answer = state.decision ?? options.answer ?? null;
      const answered = m.mobile_needs_you_answered({}, { locale });
      if (options.question) {
        return { icon: Check, color: "success", title: answered, detail: answer };
      }
      const denied = answer !== null && isDestructivePermissionChoice(answer);
      return {
        icon: denied ? Ban : Check,
        color: denied ? "destructive" : "success",
        title: answer ? decisionDoneLabel(answer, locale, options.reach) : answered,
        detail: m.mobile_needs_you_on_this_phone({}, { locale }),
      };
    }
    case "already-answered": {
      const { decision } = state;
      return {
        ...quiet(Monitor, answeredFirstText(state, locale)),
        detail:
          decision &&
          (options.question ? decision : decisionDoneLabel(decision, locale, options.reach)),
      };
    }
    case "expired":
      return quiet(Clock, m.mobile_needs_you_expired({}, { locale }));
    case "canceled":
      return quiet(CircleSlash, m.mobile_needs_you_canceled({}, { locale }));
    case "queue-full":
      return quiet(CircleSlash, m.mobile_needs_you_queue_full({}, { locale }));
    case "unavailable":
      return quiet(CircleSlash, m.mobile_needs_you_unavailable({}, { locale }));
    case "pending":
      return quiet(CircleSlash, "");
  }
}

/** What a screen reader says after an answer. Null when nothing changed for the user. */
export function announcement(
  phase: AnswerPhase,
  options: { question: boolean; reach?: boolean; computerName: string },
  locale: Locale
): string | null {
  if (phase.kind === "settled") {
    const { title, detail } = presentOutcome(
      phase.state,
      { question: options.question, reach: options.reach, answer: phase.answer },
      locale
    );
    return detail ? `${title}. ${detail}` : title;
  }
  if (phase.kind === "idle" && phase.problem) {
    return problemText(phase.problem, options.computerName, locale);
  }
  return null;
}
