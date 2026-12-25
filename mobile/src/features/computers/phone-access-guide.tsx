import * as m from "@compozy/i18n/messages/mobile_computers";
import { useLocale } from "@compozy/i18n/react";
import Check from "lucide-react-native/icons/check";
import Share from "lucide-react-native/icons/share";
import { ActivityIndicator, View } from "react-native";

import { Button, Icon, Notice, Surface, Text, useAnnouncement } from "@/components/ui";
import type { AuthProvider } from "@/data/types";
import { PROVIDER_LABEL } from "@/features/auth/sign-in-state";
import { cn } from "@/lib/cn";
import { useThemeColor } from "@/theme/use-theme-color";

import { setupSteps, type PhoneAccess, type SetupStep } from "./phone-access";

export interface PhoneAccessGuideProps {
  access: Exclude<PhoneAccess, { status: "ready" }>;
  /** `provider` is null until the first cloud read. */
  account: { email: string; provider: AuthProvider | null };
  /** A computer is linked, so its owner already installed CompozyOS and signed in. */
  computerLinked: boolean;
  onShare(): void;
}

/**
 * M11 guide: the steps that turn on phone access. It has no close button: it goes away when a
 * computer reports a ready hosted route (US-010.AC-2).
 */
export function PhoneAccessGuide({
  access,
  account,
  computerLinked,
  onShare,
}: PhoneAccessGuideProps) {
  const locale = useLocale();
  const steps = setupSteps(
    { email: account.email, provider: account.provider && PROVIDER_LABEL[account.provider] },
    locale
  );
  // The route starts only after the last step.
  const done = access.status === "waiting" ? (computerLinked ? 2 : 0) : steps.length;
  return (
    <View className="gap-4">
      <View className="gap-1 px-1">
        <Text variant="title" accessibilityRole="header">
          {m.mobile_computers_setup_title({}, { locale })}
        </Text>
        <Text variant="callout" tone="muted">
          {m.mobile_computers_setup_text({}, { locale })}
        </Text>
      </View>
      <Surface>
        {steps.map((step, index) => (
          <Step
            key={step.id}
            step={step}
            number={index + 1}
            state={index < done ? "done" : index === done ? "current" : "next"}
            last={index === steps.length - 1}
          />
        ))}
        <Progress access={access} />
      </Surface>
      <Button
        label={m.mobile_computers_setup_send({}, { locale })}
        size="lg"
        onPress={onShare}
        leading={({ color }) => <Icon icon={Share} size={18} color={color} />}
      />
    </View>
  );
}

type StepState = "done" | "current" | "next";

const MARK_CLASS: Record<StepState, string> = {
  done: "bg-success-tint",
  current: "bg-primary",
  next: "bg-surface-2",
};

function Step({
  step,
  number,
  state,
  last,
}: {
  step: SetupStep;
  number: number;
  state: StepState;
  last: boolean;
}) {
  const locale = useLocale();
  const label =
    state === "done"
      ? m.mobile_computers_step_done({}, { locale })
      : m.mobile_computers_step_number({ number }, { locale });
  return (
    <View
      className="flex-row gap-3.5"
      accessible
      accessibilityLabel={[label, step.title, step.detail].filter(Boolean).join(", ")}
    >
      <View className="items-center">
        <View className={cn("size-7 items-center justify-center rounded-pill", MARK_CLASS[state])}>
          {state === "done" ? (
            <Icon icon={Check} size={15} color="success" />
          ) : (
            <Text
              variant="badge"
              weight="semibold"
              tone={state === "current" ? "on-primary" : "muted"}
              maxFontSizeMultiplier={1.4}
            >
              {number}
            </Text>
          )}
        </View>
        {!last && <View className="my-1 w-px flex-1 bg-line-strong" />}
      </View>
      <View className={cn("flex-1 gap-0.5 pt-0.5", last ? "pb-1" : "min-h-12 pb-4")}>
        <Text
          variant="item"
          weight={state === "current" ? "semibold" : "medium"}
          tone={state === "done" ? "muted" : "strong"}
        >
          {step.title}
        </Text>
        {step.detail && (
          <Text variant="meta" tone="muted" numberOfLines={2} ellipsizeMode="middle">
            {step.detail}
          </Text>
        )}
      </View>
    </View>
  );
}

const PROGRESS_CLASS = "mt-3.5 flex-row gap-3 border-t border-line-soft pt-3.5";

/** What the phone sees now. It announces each change to screen readers. */
function Progress({ access }: { access: PhoneAccessGuideProps["access"] }) {
  const locale = useLocale();
  const spinner = useThemeColor("muted-foreground");
  const text =
    access.status === "starting"
      ? m.mobile_computers_starting_detail({ name: access.computerName }, { locale })
      : m.mobile_computers_setup_waiting({}, { locale });
  // The notice says a failure by itself. The first text is a part of the guide.
  useAnnouncement(access.status === "failed" ? null : text, { atMount: false });
  if (access.status === "failed") {
    return (
      <View className="mt-3.5">
        <Notice
          tone="destructive"
          text={m.mobile_computers_setup_failed({ name: access.computerName }, { locale })}
          detail={access.diagnosis ?? m.mobile_computers_setup_failed_detail({}, { locale })}
        />
      </View>
    );
  }
  return (
    <View
      className={cn(PROGRESS_CLASS, "items-center")}
      accessible
      accessibilityLiveRegion="polite"
      accessibilityLabel={text}
    >
      <ActivityIndicator size="small" color={spinner} />
      <Text variant="meta" tone="muted" className="flex-1">
        {text}
      </Text>
    </View>
  );
}
