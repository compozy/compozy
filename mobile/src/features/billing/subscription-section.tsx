import * as m from "@compozy/i18n/messages/mobile_billing";
import { useLocale } from "@compozy/i18n/react";
import CloudOff from "lucide-react-native/icons/cloud-off";
import CreditCard from "lucide-react-native/icons/credit-card";
import TriangleAlert from "lucide-react-native/icons/triangle-alert";
import Zap from "lucide-react-native/icons/zap";
import { ActivityIndicator, View } from "react-native";

import { Icon, Section, Text } from "@/components/ui";
import type { AccountOverview } from "@/data/account";
import { SettingsRow, SettingsRowSkeleton } from "@/features/settings/settings-row";
import { useThemeColor } from "@/theme/use-theme-color";

import { presentSubscription } from "./subscription-model";

export type OverviewState =
  | { status: "loading" }
  | { status: "ready"; overview: AccountOverview }
  | { status: "error" };

export interface SubscriptionSectionProps {
  state: OverviewState;
  restoring?: boolean;
  onManage(url: string): void;
  onRestore(): void;
  onRetry(): void;
}

/**
 * M12 Subscription: who bills the user, the store's management page, and the restore. The plan and
 * its renewal date show in the account card.
 */
export function SubscriptionSection({
  state,
  restoring = false,
  onManage,
  onRestore,
  onRetry,
}: SubscriptionSectionProps) {
  const locale = useLocale();
  return (
    <Section title={m.mobile_billing_subscription({}, { locale })}>
      {state.status === "loading" && <LoadingRow />}
      {state.status === "error" && (
        <SettingsRow
          icon={CloudOff}
          label={m.mobile_billing_subscription_failed({}, { locale })}
          detail={m.mobile_billing_subscription_retry({}, { locale })}
          onPress={onRetry}
        />
      )}
      {state.status === "ready" && <Billing overview={state.overview} onManage={onManage} />}
      <SettingsRow
        icon={Zap}
        label={m.mobile_billing_restore({}, { locale })}
        trailing={restoring ? <Spinner /> : undefined}
        busy={restoring}
        onPress={onRestore}
        last
      />
    </Section>
  );
}

function Billing({
  overview,
  onManage,
}: {
  overview: AccountOverview;
  onManage(url: string): void;
}) {
  const locale = useLocale();
  const { manage, paymentIssue, source } = presentSubscription(overview, locale);
  return (
    <>
      {paymentIssue && <PaymentIssue text={paymentIssue} />}
      {manage.kind === "store" && (
        <SettingsRow
          icon={CreditCard}
          label={m.mobile_billing_manage({}, { locale })}
          value={source ?? undefined}
          onPress={() => onManage(manage.url)}
        />
      )}
      {/* Store rule 3.1.1: plain text, never a link. */}
      {manage.kind === "web_text" && (
        <SettingsRow icon={CreditCard} label={m.mobile_billing_manage_on_web({}, { locale })} />
      )}
      {manage.kind === "none" && source && (
        <SettingsRow
          icon={CreditCard}
          label={m.mobile_billing_billing({}, { locale })}
          value={source}
        />
      )}
    </>
  );
}

function PaymentIssue({ text }: { text: string }) {
  return (
    <View className="px-4">
      <View
        className="flex-row items-start gap-3 border-b border-line-soft py-3"
        accessible
        accessibilityRole="alert"
        accessibilityLabel={text}
      >
        <Icon icon={TriangleAlert} size={19} color="warning" />
        <Text variant="callout" className="flex-1">
          {text}
        </Text>
      </View>
    </View>
  );
}

function Spinner() {
  return <ActivityIndicator size="small" color={useThemeColor("muted-foreground")} />;
}

function LoadingRow() {
  const locale = useLocale();
  return (
    <View
      accessible
      accessibilityLabel={m.mobile_billing_subscription_loading({}, { locale })}
      accessibilityState={{ busy: true }}
    >
      <SettingsRowSkeleton />
    </View>
  );
}
