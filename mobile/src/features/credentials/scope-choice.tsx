import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_credentials";
import { useLocale } from "@compozy/i18n/react";
import Check from "lucide-react-native/icons/check";
import { Pressable, View } from "react-native";

import { Icon, Text } from "@/components/ui";
import { cn } from "@/lib/cn";

import { clockTime, durationText } from "./credential-copy";
import type { ApprovalScope } from "./credential-store";

const ONCE: ApprovalScope = { kind: "once" };

const secondsOf = (scope: ApprovalScope) => (scope.kind === "session" ? scope.seconds : 0);

export function scopeText(scope: ApprovalScope, locale: Locale): string {
  return scope.kind === "once"
    ? m.mobile_credentials_scope_once({}, { locale })
    : durationText(scope.seconds, locale);
}

/** What a time choice allows, with its end. Null for one use. */
export function scopeNote(scope: ApprovalScope, now: Date, locale: Locale): string | null {
  if (scope.kind === "once") return null;
  const time = clockTime(new Date(now.getTime() + scope.seconds * 1000), locale);
  return m.mobile_credentials_scope_note({ time }, { locale });
}

export interface ScopeChoiceProps {
  value: ApprovalScope;
  /** The times that the computer offers. */
  offered: readonly number[];
  now: Date;
  disabled: boolean;
  onChange(scope: ApprovalScope): void;
}

/** How long the approval lasts: one use, or a time that the computer offers. */
export function ScopeChoice({ value, offered, now, disabled, onChange }: ScopeChoiceProps) {
  const locale = useLocale();
  const scopes = [ONCE, ...offered.map((seconds): ApprovalScope => ({ kind: "session", seconds }))];
  const note = scopeNote(value, now, locale);
  return (
    <View className="gap-2">
      <View
        accessibilityRole="radiogroup"
        accessibilityLabel={m.mobile_credentials_scope({}, { locale })}
        className="gap-1.75"
      >
        {scopes.map(scope => (
          <ScopeRow
            key={secondsOf(scope)}
            label={scopeText(scope, locale)}
            selected={secondsOf(scope) === secondsOf(value)}
            disabled={disabled}
            onPress={() => onChange(scope)}
          />
        ))}
      </View>
      {note && (
        <Text variant="meta" tone="muted" accessibilityLiveRegion="polite">
          {note}
        </Text>
      )}
    </View>
  );
}

function ScopeRow({
  label,
  selected,
  disabled,
  onPress,
}: {
  label: string;
  selected: boolean;
  disabled: boolean;
  onPress(): void;
}) {
  return (
    <Pressable
      accessibilityRole="radio"
      accessibilityLabel={label}
      accessibilityState={{ checked: selected, disabled }}
      disabled={disabled}
      onPress={onPress}
      className={cn(
        "min-h-11.5 flex-row items-center gap-2.75 rounded-lg border px-3.25 py-2.5 active:bg-selected",
        selected ? "border-line-strong bg-selected" : "border-line",
        disabled && "opacity-50"
      )}
    >
      <Text variant="callout" className="min-w-0 flex-1">
        {label}
      </Text>
      {selected && <Icon icon={Check} size={16} color="fg-strong" />}
    </Pressable>
  );
}
