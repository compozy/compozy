import {
  questionCardModel,
  type ClarifyItem,
  type QuestionCardModel,
  type QuestionChoice,
} from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/mobile_needs_you";
import { useLocale } from "@compozy/i18n/react";
import ArrowUp from "lucide-react-native/icons/arrow-up";
import ChevronRight from "lucide-react-native/icons/chevron-right";
import Monitor from "lucide-react-native/icons/monitor";
import Pencil from "lucide-react-native/icons/pencil";
import { useState } from "react";
import { ActivityIndicator, Pressable, TextInput, View } from "react-native";

import { Icon, Notice, Text } from "@/components/ui";
import { cn } from "@/lib/cn";
import { useThemeColor } from "@/theme/use-theme-color";

import { QuestionForm } from "./question-form";
import {
  AnswerProblemLine,
  AskBody,
  AskCount,
  AskedBeforeRestart,
  OutcomeReceipt,
} from "./card-parts";
import { TEXT_ANSWER_CHOICE, questionChoiceId } from "./question-answer";
import type { NeedsYouEntry, QuestionAnswer } from "./needs-you-store";

export interface QuestionCardProps {
  entry: NeedsYouEntry;
  /** The card takes the place of the composer, so its body scrolls in a limited height. */
  docked?: boolean;
  /** "1/2" when more requests wait behind this one. */
  count?: string | null;
  onAnswer?(answer: QuestionAnswer): void;
  /** Stores the text of the field. The card shows it as `entry.draft`. */
  onDraft?(text: NeedsYouEntry["draft"]): void;
}

/** M9: the agent's question, its choices, and a text field when it allows text (US-019). */
export function QuestionCard(props: QuestionCardProps) {
  const { entry } = props;
  const { interaction } = entry.item;
  const grouped = Boolean(interaction.questions?.length || interaction.multiple);
  if (entry.phase.kind !== "settled" && entry.canAnswerSet && grouped) {
    return <QuestionForm {...props} />;
  }
  return <SingleQuestionCard {...props} />;
}

function SingleQuestionCard({
  entry,
  docked = false,
  count,
  onAnswer,
  onDraft,
}: QuestionCardProps) {
  const { phase, item } = entry;
  const draft = typeof entry.draft === "string" ? entry.draft : "";
  const card = questionCardModel(item.interaction);
  const batch = item.interaction.questions ?? [];
  const pending = phase.kind === "checking" || phase.kind === "sending" ? phase.choice : null;
  const [writing, setWriting] = useState(false);
  // Without choices, the text is the only answer. A text that did not go out stays visible.
  const fieldOpen = writing || !card.allowsChoice || draft !== "";
  return (
    <View className="gap-2.5">
      <AskBody docked={docked}>
        <AskedBeforeRestart interaction={item.interaction} />
        <QuestionHeading card={card} count={count} />
        {phase.kind !== "settled" && (
          <Answers
            card={card}
            batch={batch}
            pending={pending}
            fieldOpen={fieldOpen}
            onAnswer={onAnswer}
            onWrite={() => setWriting(true)}
          />
        )}
      </AskBody>
      {phase.kind === "settled" ? (
        <OutcomeReceipt phase={phase} question />
      ) : (
        <>
          {phase.kind === "idle" && phase.problem && (
            <AnswerProblemLine problem={phase.problem} computerName={item.computerName} />
          )}
          {/* Below the scroll area, so the keyboard never hides the text. */}
          {card.allowsFreeText && fieldOpen && (
            <TextAnswer
              text={draft}
              autoFocus={writing}
              loading={pending === TEXT_ANSWER_CHOICE}
              disabled={pending !== null}
              onChangeText={onDraft}
              onSend={() => onAnswer?.({ text: draft })}
            />
          )}
          {!card.answerableOnPhone && <AnswerOnComputer group={batch.length > 0} />}
        </>
      )}
    </View>
  );
}

function QuestionHeading({
  card,
  count,
}: {
  card: QuestionCardModel;
  count: QuestionCardProps["count"];
}) {
  return (
    <>
      <View className="flex-row items-start gap-3 pb-0.5">
        <Text variant="body" className="min-w-0 flex-1">
          {card.question}
        </Text>
        {count ? (
          <View className="pt-0.5">
            <AskCount label={count} />
          </View>
        ) : null}
      </View>
      {card.description && (
        <Text variant="callout" tone="muted">
          {card.description}
        </Text>
      )}
    </>
  );
}

/** The answers that the agent offers. Without a choice on the phone, they are only to read. */
function Answers({
  card,
  batch,
  pending,
  fieldOpen,
  onAnswer,
  onWrite,
}: {
  card: QuestionCardModel;
  batch: readonly ClarifyItem[];
  pending: string | null;
  fieldOpen: boolean;
  onAnswer?(answer: QuestionAnswer): void;
  onWrite(): void;
}) {
  return (
    <>
      {batch.length > 1 && <Questions items={batch} />}
      {card.choices.length > 0 && !card.allowsChoice && (
        <BulletList labels={card.choices.map(choice => choice.label)} />
      )}
      {card.allowsChoice && (
        <View className="gap-1.75">
          {card.choices.map(choice => (
            <ChoiceRow
              key={choice.index}
              choice={choice}
              loading={pending === questionChoiceId(choice.index)}
              disabled={pending !== null}
              onPress={() => onAnswer?.({ choiceIndex: choice.index })}
            />
          ))}
          {card.allowsFreeText && !fieldOpen && (
            <WriteAnswerRow disabled={pending !== null} onPress={onWrite} />
          )}
        </View>
      )}
    </>
  );
}

/** The phone cannot answer this question, or this group of questions. */
function AnswerOnComputer({ group }: { group: boolean }) {
  const locale = useLocale();
  return (
    <Notice
      icon={Monitor}
      live={false}
      text={
        group
          ? m.mobile_needs_you_group_on_computer({}, { locale })
          : m.mobile_needs_you_choices_on_computer({}, { locale })
      }
    />
  );
}

/** One answer of the agent. The number is its place in the list, as on the desktop. */
function ChoiceRow({
  choice,
  loading,
  disabled,
  onPress,
}: {
  choice: QuestionChoice;
  loading: boolean;
  disabled: boolean;
  onPress(): void;
}) {
  const locale = useLocale();
  const spinner = useThemeColor("foreground");
  const recommended = choice.recommended && m.mobile_needs_you_recommended({}, { locale });
  const label = [choice.label, choice.description, recommended].filter(Boolean).join(", ");
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityState={{ disabled, busy: loading }}
      disabled={disabled}
      onPress={onPress}
      className={cn(
        "min-h-11.5 flex-row items-center gap-2.75 rounded-lg border border-line px-3.25 py-2.5 active:bg-selected",
        disabled && !loading && "opacity-50"
      )}
    >
      <View className="size-5.5 items-center justify-center rounded-xs bg-surface-2">
        <Text variant="count" tone="muted" maxFontSizeMultiplier={1.2} className="font-mono">
          {choice.index + 1}
        </Text>
      </View>
      <View className="min-w-0 flex-1 gap-0.5">
        <Text variant="callout">{choice.label}</Text>
        {choice.description && (
          <Text variant="meta" tone="muted">
            {choice.description}
          </Text>
        )}
        {recommended && (
          <Text variant="caption" weight="medium" tone="muted">
            {recommended}
          </Text>
        )}
      </View>
      {loading ? (
        <ActivityIndicator size="small" color={spinner} />
      ) : (
        <Icon icon={ChevronRight} size={15} color="muted-foreground" />
      )}
    </Pressable>
  );
}

function WriteAnswerRow({ disabled, onPress }: { disabled: boolean; onPress(): void }) {
  const locale = useLocale();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityState={{ disabled }}
      disabled={disabled}
      onPress={onPress}
      className={cn(
        "min-h-11.5 flex-row items-center gap-2.75 rounded-lg border border-dashed border-line-strong px-3.25 py-2.5 active:bg-surface-2",
        disabled && "opacity-50"
      )}
    >
      <Icon icon={Pencil} size={15} color="muted-foreground" />
      <Text variant="callout" tone="muted" className="min-w-0 flex-1">
        {m.mobile_needs_you_write_answer({}, { locale })}
      </Text>
    </Pressable>
  );
}

/** The text stays in the field until the answer arrives, so the person never writes it again. */
function TextAnswer({
  text,
  autoFocus,
  loading,
  disabled,
  onChangeText,
  onSend,
}: {
  text: string;
  autoFocus: boolean;
  loading: boolean;
  disabled: boolean;
  onChangeText?(text: string): void;
  onSend(): void;
}) {
  const locale = useLocale();
  const placeholderColor = useThemeColor("muted-foreground");
  const spinner = useThemeColor("primary-foreground");
  const blocked = disabled || text.trim() === "";
  return (
    <View className="flex-row items-end gap-2">
      <TextInput
        accessibilityLabel={m.mobile_needs_you_your_answer({}, { locale })}
        placeholder={m.mobile_needs_you_write_answer({}, { locale })}
        placeholderTextColor={placeholderColor}
        value={text}
        onChangeText={onChangeText}
        editable={!disabled}
        autoFocus={autoFocus}
        multiline
        textAlignVertical="center"
        className="max-h-40 min-h-11 flex-1 rounded-lg border border-line bg-background px-3.5 py-2.5 font-sans text-body text-foreground"
      />
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={m.mobile_needs_you_send_answer({}, { locale })}
        accessibilityState={{ disabled: blocked, busy: loading }}
        disabled={blocked}
        onPress={onSend}
        className={cn(
          "size-11 items-center justify-center rounded-pill active:opacity-85",
          blocked && !loading ? "bg-surface-2" : "bg-primary"
        )}
      >
        {loading ? (
          <ActivityIndicator size="small" color={spinner} />
        ) : (
          <Icon icon={ArrowUp} size={20} color={blocked ? "subtle" : "primary-foreground"} />
        )}
      </Pressable>
    </View>
  );
}

/** A group of questions, only to read. */
function Questions({ items }: { items: readonly ClarifyItem[] }) {
  return (
    <View className="gap-3">
      {items.map((item, index) => (
        // The group is one request, so its order never changes.
        <View key={index} className="gap-1.5">
          <Text variant="callout">{item.question}</Text>
          {item.choices && item.choices.length > 0 && <BulletList labels={item.choices} />}
        </View>
      ))}
    </View>
  );
}

function BulletList({ labels }: { labels: readonly string[] }) {
  return (
    <View className="gap-1.5">
      {labels.map((label, index) => (
        <View key={index} className="flex-row gap-2">
          <Text variant="callout" tone="subtle">
            •
          </Text>
          <Text variant="callout" tone="muted" className="flex-1">
            {label}
          </Text>
        </View>
      ))}
    </View>
  );
}
