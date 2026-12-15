import { useState } from "react";

import { useMediaQuery } from "../always-on-agents-shared/hooks/use-media-query";
import { background, single, spec, type Question } from "./questions.fixtures";

export type Answer = { choice?: number; text: string };
type Answers = Record<string, Answer>;
type Outcome = "pending" | "sent" | "canceled";

function valueOf(question: Question, answer?: Answer) {
  if (!answer) return "";
  if (answer.choice === undefined) return answer.text.trim();
  return question.options?.[answer.choice]?.label ?? "";
}

// Only the direct gallery links seed drafts. A fresh questionnaire starts empty.
function seedCount(scene: string, total: number) {
  if (scene === "sent") return total;
  if (scene === "last") return total - 1;
  if (scene === "panel" || scene === "collapsed") return 2;
  return 0;
}

export function useQuestionnaire(scene: string) {
  const request = scene === "optional" ? background : scene === "single" ? single : spec;
  const { questions } = request;
  const total = questions.length;
  const seeded = seedCount(scene, total);
  const shortViewport = useMediaQuery("(max-height: 879px)");
  const overview = shortViewport && total > 5;
  const [answers, setAnswers] = useState<Answers>(() =>
    Object.fromEntries(questions.slice(0, seeded).map(({ id }) => [id, { choice: 0, text: "" }]))
  );
  const [position, setPosition] = useState({
    index: Math.min(seeded, total - 1),
    forward: true,
    expanded: scene !== "panel" || !overview,
  });
  const [outcome, setOutcome] = useState<Outcome>(
    scene === "sent" || scene === "canceled" ? scene : "pending"
  );
  const [view, setView] = useState<"panel" | "card" | "collapsed">(
    scene === "panel" || scene === "collapsed" ? scene : "card"
  );
  const [confirming, setConfirming] = useState(false);

  const values = questions.map(q => valueOf(q, answers[q.id]));
  const count = values.filter(Boolean).length;
  const complete = count === total;
  const { index } = position;
  const current = questions[index]!;
  const answer: Answer = answers[current.id] ?? { text: "" };
  const goTo = (next: number) => {
    if (next < 0 || next >= total) return;
    setPosition({ index: next, forward: next > index, expanded: true });
  };
  const update = (draft: Answer) => setAnswers(prev => ({ ...prev, [current.id]: draft }));
  const cancel = () => {
    setConfirming(false);
    setAnswers({});
    setOutcome("canceled");
    setView("card");
  };
  const nextMissing = values.findIndex((value, i) => (!position.expanded || i > index) && !value);
  const missing = nextMissing === -1 ? values.indexOf("") : nextMissing;
  const showNextMissing = index === total - 1 || view === "panel";
  const next = showNextMissing ? missing : index + 1;
  const showSend =
    complete || ((view !== "panel" || position.expanded) && count === total - 1 && !values[index]);
  const advance = () => {
    if (!complete) {
      if (!showSend) goTo(next);
      return;
    }
    setOutcome("sent");
    setView("card");
  };

  return {
    request,
    current,
    index,
    forward: position.forward,
    expanded: position.expanded,
    collapseRow: () => setPosition(prev => ({ ...prev, expanded: false })),
    openPanel: () => {
      setPosition(prev => ({ ...prev, expanded: !overview }));
      setView("panel");
    },
    goTo,
    view,
    setView,
    outcome,
    count,
    total,
    complete,
    answer,
    values,
    update,
    confirming,
    setConfirming,
    cancel,
    requestCancel: () => (count ? setConfirming(true) : cancel()),
    advance,
    canAdvance: !showSend || complete,
    showSend,
    action: showSend
      ? total === 1
        ? "Send answer"
        : "Send answers"
      : showNextMissing
        ? "Next unanswered"
        : "Next",
  };
}

export type QuestionnaireModel = ReturnType<typeof useQuestionnaire>;
