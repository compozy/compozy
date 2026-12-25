import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import DateTimePicker from "@expo/ui/community/datetime-picker";
import { useState } from "react";
import { Platform, View } from "react-native";
import { useUniwind } from "uniwind";

import { ChoiceRow } from "./choice-row";
import { formatReturnTime } from "./session-later-times";

export interface LaterDateRowProps {
  value: Date;
  /** The time now: a session returns later. */
  minimum: Date;
  selected: boolean;
  disabled?: boolean;
  onSelect(): void;
  onChange(value: Date): void;
}

/** "Pick a date" with the system picker: compact fields on iOS, and two dialogs on Android. */
export function LaterDateRow(props: LaterDateRowProps) {
  return Platform.OS === "ios" ? <FieldsRow {...props} /> : <DialogsRow {...props} />;
}

const useScheme = () => (useUniwind().theme === "dark" ? "dark" : "light");

function FieldsRow({ value, minimum, selected, disabled, onSelect, onChange }: LaterDateRowProps) {
  const scheme = useScheme();
  const locale = useLocale();
  return (
    <>
      <ChoiceRow
        label={m.mobile_list_pick_a_date({}, { locale })}
        selected={selected}
        disabled={disabled}
        onPress={onSelect}
      />
      {selected && (
        <View className="items-start pb-1 pt-1">
          <DateTimePicker
            value={value}
            mode="datetime"
            display="compact"
            minimumDate={minimum}
            themeVariant={scheme}
            disabled={disabled}
            onValueChange={(_event, date) => onChange(date)}
          />
        </View>
      )}
    </>
  );
}

function withTimeOf(day: Date, time: Date): Date {
  const date = new Date(day);
  date.setHours(time.getHours(), time.getMinutes(), 0, 0);
  return date;
}

function DialogsRow({ value, minimum, selected, disabled, onSelect, onChange }: LaterDateRowProps) {
  const scheme = useScheme();
  const locale = useLocale();
  const [step, setStep] = useState<"closed" | "date" | "time">("closed");
  const close = () => setStep("closed");
  return (
    <>
      <ChoiceRow
        label={m.mobile_list_pick_a_date({}, { locale })}
        detail={selected ? formatReturnTime(value, minimum, locale) : undefined}
        selected={selected}
        disabled={disabled}
        onPress={() => {
          onSelect();
          setStep("date");
        }}
      />
      {step === "date" && (
        <DateTimePicker
          value={value}
          mode="date"
          minimumDate={minimum}
          themeVariant={scheme}
          onValueChange={(_event, day) => {
            onChange(withTimeOf(day, value));
            setStep("time");
          }}
          onDismiss={close}
        />
      )}
      {step === "time" && (
        <DateTimePicker
          value={value}
          mode="time"
          themeVariant={scheme}
          onValueChange={(_event, time) => {
            // The dialog answers with its own day. Only its hour and minute count.
            onChange(withTimeOf(value, time));
            close();
          }}
          onDismiss={close}
        />
      )}
    </>
  );
}
