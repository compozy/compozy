import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import Bookmark from "lucide-react-native/icons/bookmark";
import { useState } from "react";
import { TextInput, View } from "react-native";

import { Button, Icon, Notice, Sheet, Text } from "@/components/ui";
import { cn } from "@/lib/cn";
import { haptic } from "@/lib/haptics";
import { useThemeColor } from "@/theme/use-theme-color";

import { ChoiceRow } from "./choice-row";
import { LaterDateRow } from "./later-date-row";
import {
  LATER_PRESETS,
  formatReturnTime,
  laterPresetLabel,
  laterPresetTime,
  laterReasonError,
  type LaterPreset,
} from "./session-later-times";

export interface LaterInput {
  reason?: string;
  /** ISO time. */
  returnAt?: string;
}

export type LaterChoice = "none" | "date" | LaterPreset;

export interface SessionLaterSheetProps {
  title: string;
  /** Reference time for the presets. */
  now: Date;
  busy?: boolean;
  /** Why the last try failed. */
  error?: string | null;
  initialChoice?: LaterChoice;
  onConfirm(input: LaterInput): void;
}

/** Parks a session: when it comes back, and why it waits. Both are optional, as on the desktop. */
export function SessionLaterSheet({
  title,
  now,
  busy = false,
  error = null,
  initialChoice = "none",
  onConfirm,
}: SessionLaterSheetProps) {
  const locale = useLocale();
  const [choice, setChoice] = useState<LaterChoice>(initialChoice);
  const [date, setDate] = useState(() => laterPresetTime("tomorrow", now));
  const [reason, setReason] = useState("");
  const [passed, setPassed] = useState(false);
  const hint = useThemeColor("subtle");
  const cursor = useThemeColor("brand");
  const reasonError = laterReasonError(reason, locale);
  const problem = passed ? m.mobile_list_choose_future_time({}, { locale }) : error;

  const selectedDate =
    choice === "none" ? null : choice === "date" ? date : laterPresetTime(choice, now);
  const choose = (next: LaterChoice) => {
    haptic("selection");
    setPassed(false);
    setChoice(next);
  };
  const confirm = () => {
    // Read the clock now. A picked time can pass while the sheet is open.
    const at = new Date();
    const returnAt =
      choice === "none" ? null : choice === "date" ? date : laterPresetTime(choice, at);
    if (returnAt && returnAt <= at) {
      setPassed(true);
      return;
    }
    const text = reason.trim();
    onConfirm({
      ...(text ? { reason: text } : {}),
      ...(returnAt ? { returnAt: returnAt.toISOString() } : {}),
    });
  };

  return (
    <Sheet
      title={m.mobile_list_move_to_later({}, { locale })}
      footer={
        <>
          {problem && <Notice tone="destructive" text={problem} />}
          <Button
            label={m.mobile_list_move_to_later({}, { locale })}
            size="lg"
            loading={busy}
            disabled={reasonError !== null}
            leading={({ color }) => <Icon icon={Bookmark} size={17} color={color} />}
            onPress={confirm}
          />
        </>
      }
    >
      <View className="gap-5 px-4 pb-2">
        <Text variant="meta" tone="muted">
          {selectedDate
            ? m.mobile_list_later_scheduled(
                { title, date: formatReturnTime(selectedDate, now, locale) },
                { locale }
              )
            : m.mobile_list_later_text({ title }, { locale })}
        </Text>
        <View className="gap-1">
          <Text variant="meta" tone="muted" weight="medium" accessibilityRole="header">
            {m.mobile_list_remind_me_on({}, { locale })}
          </Text>
          <View accessibilityRole="radiogroup">
            <ChoiceRow
              label={m.mobile_list_no_date({}, { locale })}
              selected={choice === "none"}
              disabled={busy}
              onPress={() => choose("none")}
            />
            {LATER_PRESETS.map(preset => (
              <ChoiceRow
                key={preset}
                label={laterPresetLabel(preset, locale)}
                detail={formatReturnTime(laterPresetTime(preset, now), now, locale)}
                selected={choice === preset}
                disabled={busy}
                onPress={() => choose(preset)}
              />
            ))}
            <LaterDateRow
              value={date}
              minimum={now}
              selected={choice === "date"}
              disabled={busy}
              onSelect={() => choose("date")}
              onChange={next => {
                setPassed(false);
                setDate(next);
              }}
            />
          </View>
        </View>
        <View className="gap-2">
          <Text variant="meta" tone="muted" weight="medium">
            {m.mobile_list_reason({}, { locale })}
          </Text>
          <TextInput
            className={cn(
              "max-h-40 min-h-20 rounded-xl border bg-card px-3.5 py-3 font-sans text-body text-foreground",
              reasonError ? "border-destructive" : "border-line-strong"
            )}
            value={reason}
            onChangeText={setReason}
            editable={!busy}
            multiline
            placeholder={m.mobile_list_reason_hint({}, { locale })}
            placeholderTextColor={hint}
            selectionColor={cursor}
            accessibilityLabel={m.mobile_list_reason({}, { locale })}
            textAlignVertical="top"
          />
          {reasonError && (
            <Text variant="meta" tone="destructive" accessibilityRole="alert">
              {reasonError}
            </Text>
          )}
        </View>
      </View>
    </Sheet>
  );
}
