import * as m from "@compozy/i18n/messages/mobile_billing";
import { useLocale } from "@compozy/i18n/react";
import Check from "lucide-react-native/icons/check";
import Clock from "lucide-react-native/icons/clock";
import TriangleAlert from "lucide-react-native/icons/triangle-alert";
import type { ReactNode } from "react";
import { ActivityIndicator, ScrollView, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Button, IconWell, Text, useAnnouncement } from "@/components/ui";
import { BrandMark } from "@/features/auth/brand";
import { useThemeColor } from "@/theme/use-theme-color";

import type { PaywallState } from "./paywall-state";
import type { PaywallViewProps } from "./paywall-view";

type StatusState = Exclude<PaywallState, { view: "plans" }>;

/** The paywall after the store sheet: pending, finishing, timeout, and "You have Pro". */
export function PaywallStatus({
  state,
  onCheckAgain,
  onSeePlans,
  onContinue,
  onAccount,
  onSupport,
}: PaywallViewProps & { state: StatusState }) {
  const locale = useLocale();
  const spinner = useThemeColor("muted-foreground");
  switch (state.view) {
    case "pending":
      return (
        <StatusLayout
          mark={<IconWell icon={Clock} tone="neutral" size={64} />}
          title={m.mobile_billing_pending({}, { locale })}
          text={m.mobile_billing_pending_text({}, { locale })}
          onAccount={onAccount}
        >
          <Button
            label={m.mobile_billing_check_again({}, { locale })}
            size="lg"
            loading={state.checking}
            onPress={onCheckAgain}
          />
          <Button
            label={m.mobile_billing_see_plans({}, { locale })}
            size="lg"
            variant="ghost"
            onPress={onSeePlans}
          />
        </StatusLayout>
      );
    case "finishing":
      return (
        <StatusLayout
          mark={<ActivityIndicator size="large" color={spinner} />}
          title={m.mobile_billing_finishing({}, { locale })}
          text={state.slow ? m.mobile_billing_finishing_text({}, { locale }) : undefined}
          onAccount={onAccount}
        />
      );
    case "timeout":
      return (
        <StatusLayout
          mark={<IconWell icon={TriangleAlert} tone="neutral" size={64} />}
          title={m.mobile_billing_not_active({}, { locale })}
          text={m.mobile_billing_not_active_text({}, { locale })}
          onAccount={onAccount}
        >
          <Button
            label={m.mobile_billing_check_again({}, { locale })}
            size="lg"
            loading={state.checking}
            onPress={onCheckAgain}
          />
          <Button
            label={m.mobile_billing_contact_support({}, { locale })}
            size="lg"
            variant="secondary"
            onPress={onSupport}
          />
        </StatusLayout>
      );
    case "success":
      return (
        <StatusLayout
          mark={<IconWell icon={Check} size={64} />}
          title={m.mobile_billing_active({}, { locale })}
          text={m.mobile_billing_active_text({}, { locale })}
        >
          <Button
            label={m.mobile_billing_continue({}, { locale })}
            size="lg"
            onPress={onContinue}
          />
        </StatusLayout>
      );
  }
}

function StatusLayout({
  mark,
  title,
  text,
  children,
  onAccount,
}: {
  mark: ReactNode;
  title: string;
  text?: string;
  children?: ReactNode;
  onAccount?(): void;
}) {
  const locale = useLocale();
  const insets = useSafeAreaInsets();
  const spoken = [title, text].filter(Boolean).join(". ");
  useAnnouncement(spoken);
  return (
    <ScrollView
      className="flex-1 bg-background"
      alwaysBounceVertical={false}
      contentContainerClassName="grow"
      // react-doctor-disable-next-line react-doctor/rn-scrollview-dynamic-padding -- The safe area sets this padding. It changes with rotation, not while the user scrolls.
      contentContainerStyle={{ paddingTop: insets.top + 8, paddingBottom: insets.bottom + 16 }}
    >
      <View className="w-full max-w-lg flex-1 self-center px-6">
        <View className="min-h-9 flex-row items-center justify-between">
          <BrandMark size={32} />
          {onAccount && (
            <Button
              label={m.mobile_billing_account({}, { locale })}
              size="sm"
              variant="secondary"
              onPress={onAccount}
            />
          )}
        </View>
        <View
          className="flex-1 items-center justify-center gap-6 py-10"
          accessible
          accessibilityLiveRegion="polite"
          accessibilityLabel={spoken}
        >
          {mark}
          <View className="max-w-80 items-center gap-2">
            <Text variant="title" accessibilityRole="header" className="text-center">
              {title}
            </Text>
            {text && (
              <Text variant="body" tone="muted" className="text-center">
                {text}
              </Text>
            )}
          </View>
        </View>
        {children && <View className="gap-3">{children}</View>}
      </View>
    </ScrollView>
  );
}
