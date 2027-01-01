import {
  questionSteps,
  stepAnswerBody,
  type QuestionStep,
  type StepAnswer,
} from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/mobile_needs_you";
import { useLocale } from "@compozy/i18n/react";
import Check from "lucide-react-native/icons/check";
import { Pressable, View } from "react-native";

import { Button, Icon, Text, TextField } from "@/components/ui";
import { cn } from "@/lib/cn";

import { AnswerProblemLine, AskBody, AskCount, AskedBeforeRestart } from "./card-parts";
import type { QuestionCardProps } from "./question-card";

function selected(answer?: StepAnswer): number[] {
  if (!answer || "text" in answer) return [];
  return "choiceIndices" in answer ? answer.choiceIndices : [answer.choiceIndex];
}

function toggleChoice(step: QuestionStep, indices: ReadonlySet<number>, index: number): StepAnswer {
  if (!step.multiple) return { choiceIndex: index };
  const next = new Set(indices);
  if (!next.delete(index)) next.add(index);
  return { choiceIndices: [...next] };
}

/** One step at a time. The queue and the transcript share the same unsent answers. */
export function QuestionForm({
  entry,
  docked = false,
  count,
  onDraft,
  onAnswer,
}: QuestionCardProps) {
  const locale = useLocale();
  const { item, phase, draft } = entry;
  const steps = questionSteps(item.interaction);
  const { step, answers } = typeof draft === "string" ? { step: 0, answers: [] } : draft;
  const question = steps[step];
  if (!question) return null;
  const answer = answers[step];
  const marked = new Set(selected(answer));
  const busy = phase.kind !== "idle";
  const last = step === steps.length - 1;
  const change = (next: StepAnswer) => {
    const updated = [...answers];
    updated[step] = next;
    onDraft?.({ step, answers: updated });
  };
  const position = m.mobile_needs_you_question_count(
    { place: String(step + 1), total: String(steps.length) },
    { locale }
  );
  return (
    <View className="gap-2.5">
      <AskBody docked={docked} key={step}>
        <AskedBeforeRestart interaction={item.interaction} />
        <View className="flex-row items-center gap-2">
          <Text variant="meta" tone="muted" className="flex-1" accessibilityLiveRegion="polite">
            {position}
          </Text>
          {count ? <AskCount label={count} /> : null}
        </View>
        <Text variant="body" accessibilityRole="header">
          {question.question}
        </Text>
        {question.description && (
          <Text variant="callout" tone="muted">
            {question.description}
          </Text>
        )}
        {question.choices.map(choice => {
          const checked = marked.has(choice.index);
          return (
            <Pressable
              key={choice.index}
              accessibilityRole={question.multiple ? "checkbox" : "radio"}
              accessibilityState={{ checked, disabled: busy }}
              disabled={busy}
              onPress={() => change(toggleChoice(question, marked, choice.index))}
              className={cn(
                "min-h-11.5 flex-row items-center gap-2.75 rounded-lg border border-line px-3.25 py-2.5 active:bg-selected",
                checked && "bg-selected"
              )}
            >
              <View
                className={cn(
                  "size-5 items-center justify-center border border-line-strong",
                  question.multiple ? "rounded-xs" : "rounded-pill"
                )}
              >
                {checked && <Icon icon={Check} size={15} color="foreground" />}
              </View>
              <View className="min-w-0 flex-1">
                <Text variant="callout">{choice.label}</Text>
                {choice.description && (
                  <Text variant="meta" tone="muted">
                    {choice.description}
                  </Text>
                )}
                {choice.recommended && (
                  <Text variant="caption" tone="muted">
                    {m.mobile_needs_you_recommended({}, { locale })}
                  </Text>
                )}
              </View>
            </Pressable>
          );
        })}
      </AskBody>
      {question.allowsFreeText && (
        <TextField
          label={m.mobile_needs_you_your_answer({}, { locale })}
          multiline
          value={answer && "text" in answer ? answer.text : ""}
          disabled={busy}
          onChangeText={text => change({ text })}
        />
      )}
      {phase.kind === "idle" && phase.problem && (
        <AnswerProblemLine problem={phase.problem} computerName={item.computerName} />
      )}
      <View className="flex-row gap-2">
        {step > 0 && (
          <Button
            label={m.mobile_needs_you_previous({}, { locale })}
            variant="secondary"
            disabled={busy}
            onPress={() => onDraft?.({ step: step - 1, answers })}
          />
        )}
        <Button
          label={
            last
              ? m.mobile_needs_you_send_answer({}, { locale })
              : m.mobile_needs_you_next({}, { locale })
          }
          className="flex-1"
          disabled={busy || !stepAnswerBody(question, answer)}
          loading={busy}
          onPress={() => (last ? onAnswer?.({ answers }) : onDraft?.({ step: step + 1, answers }))}
        />
      </View>
    </View>
  );
}
