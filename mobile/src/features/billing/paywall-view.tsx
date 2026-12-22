import * as m from "@compozy/i18n/messages/mobile_billing";
import { useLocale } from "@compozy/i18n/react";
import Bell from "lucide-react-native/icons/bell";
import Hand from "lucide-react-native/icons/hand";
import Info from "lucide-react-native/icons/info";
import MessagesSquare from "lucide-react-native/icons/messages-square";
import { useState, type ReactNode } from "react";
import { Platform, ScrollView, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Button, Icon, Notice, Text } from "@/components/ui";
import type { StoreProduct } from "@/data/billing";
import { BrandMark } from "@/features/auth/brand";
import { LINKS, openLink } from "@/lib/links";

import { noticeText, renewalTerms, type PaywallNotice, type PaywallState } from "./paywall-state";
import { PaywallStatus } from "./paywall-status";
import { PlanOptions, PlanOptionsSkeleton } from "./plan-options";

const BENEFITS = [
  { id: "sessions", icon: MessagesSquare, text: m.mobile_billing_benefit_sessions },
  { id: "requests", icon: Hand, text: m.mobile_billing_benefit_requests },
  { id: "notifications", icon: Bell, text: m.mobile_billing_benefit_notifications },
];

export interface PaywallViewProps {
  state: PaywallState;
  /** The art above the name of the plan. */
  art?: ReactNode;
  /** The renewal terms name the store of this platform. Stories set it. */
  platform?: string;
  onSubscribe(product: StoreProduct): void;
  onRestore(): void;
  onReloadPlans(): void;
  /** Asks the cloud for the plan again, from the pending and the timeout views. */
  onCheckAgain(): void;
  /** Leaves the pending view, for a request that nobody approves. */
  onSeePlans(): void;
  onContinue(): void;
  onAccount(): void;
  onSupport(): void;
}

/**
 * M2 paywall: the only screen of a Free account, with a way to its Account sheet. Pure view: the
 * paywall store owns the purchase.
 */
export function PaywallView(props: PaywallViewProps) {
  const { state } = props;
  if (state.view !== "plans") return <PaywallStatus {...props} state={state} />;
  return <PlansView {...props} state={state} />;
}

function PlansView({
  state,
  art,
  platform = Platform.OS,
  onSubscribe,
  onRestore,
  onReloadPlans,
  onAccount,
}: PaywallViewProps & { state: Extract<PaywallState, { view: "plans" }> }) {
  const locale = useLocale();
  const insets = useSafeAreaInsets();
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const products = state.plans.status === "ready" ? state.plans.products : [];
  const selected = products.find(product => product.id === selectedId) ?? products.at(0);
  const busy = state.busy !== null;

  return (
    <ScrollView
      className="flex-1 bg-background"
      alwaysBounceVertical={false}
      contentContainerClassName="grow"
      // react-doctor-disable-next-line react-doctor/rn-scrollview-dynamic-padding -- The safe area sets this padding. It changes with rotation, not while the user scrolls.
      contentContainerStyle={{ paddingTop: insets.top + 8, paddingBottom: insets.bottom + 16 }}
    >
      <View className="w-full max-w-lg flex-1 gap-6 self-center px-6">
        <View className="flex-row items-center justify-between">
          <BrandMark size={32} />
          <Button
            label={m.mobile_billing_account({}, { locale })}
            size="sm"
            variant="secondary"
            disabled={busy}
            onPress={onAccount}
          />
        </View>
        <View className="flex-1 justify-center gap-5">
          {art}
          <Text variant="display" accessibilityRole="header">
            Compozy Pro
          </Text>
          <View className="gap-3">
            {BENEFITS.map(benefit => (
              <View key={benefit.id} className="flex-row items-start gap-3">
                <Icon icon={benefit.icon} size={20} color="muted-foreground" />
                <Text variant="callout" className="flex-1">
                  {benefit.text({}, { locale })}
                </Text>
              </View>
            ))}
          </View>
        </View>

        <View className="gap-4">
          {state.notice && <PurchaseNotice notice={state.notice} />}
          {state.plans.status === "loading" && <PlanOptionsSkeleton />}
          {state.plans.status === "unavailable" && <PlansUnavailable onRetry={onReloadPlans} />}
          {selected && (
            <>
              <PlanOptions
                products={products}
                selectedId={selected.id}
                disabled={busy}
                onSelect={product => setSelectedId(product.id)}
              />
              <Button
                label={m.mobile_billing_subscribe({}, { locale })}
                size="lg"
                loading={state.busy === "purchase"}
                disabled={state.busy === "restore"}
                onPress={() => onSubscribe(selected)}
              />
              <Text variant="caption" tone="muted">
                {renewalTerms(selected, platform, locale)}
              </Text>
            </>
          )}
          <View className="items-center">
            <Button
              label={m.mobile_billing_restore({}, { locale })}
              variant="ghost"
              loading={state.busy === "restore"}
              disabled={state.busy === "purchase"}
              onPress={onRestore}
            />
            <View className="flex-row flex-wrap justify-center">
              <LegalLink label={m.mobile_billing_terms({}, { locale })} url={LINKS.terms} />
              <LegalLink label={m.mobile_billing_privacy({}, { locale })} url={LINKS.privacy} />
            </View>
          </View>
        </View>
      </View>
    </ScrollView>
  );
}

function PlansUnavailable({ onRetry }: { onRetry(): void }) {
  const locale = useLocale();
  return (
    <Notice tone="destructive" text={m.mobile_billing_plans_failed({}, { locale })}>
      <Button label={m.mobile_billing_try_again({}, { locale })} onPress={onRetry} />
    </Notice>
  );
}

/** An empty restore is an answer. Every other notice is a failure. */
function PurchaseNotice({ notice }: { notice: PaywallNotice }) {
  const text = noticeText(notice, useLocale());
  return notice === "restore_none" ? (
    <Notice icon={Info} text={text} />
  ) : (
    <Notice tone="destructive" text={text} />
  );
}

function LegalLink({ label, url }: { label: string; url: string }) {
  return (
    <Text
      variant="meta"
      tone="muted"
      className="px-3 py-3 underline"
      accessibilityRole="link"
      onPress={() => openLink(url)}
    >
      {label}
    </Text>
  );
}
