import * as m from "@compozy/i18n/messages/mobile_billing";
import { useLocale } from "@compozy/i18n/react";
import Check from "lucide-react-native/icons/check";
import { Pressable, View } from "react-native";

import { Icon, Skeleton, Surface, Text } from "@/components/ui";
import type { StoreProduct } from "@/data/billing";
import { cn } from "@/lib/cn";
import { numberFormat } from "@/lib/number-format";
import { haptic } from "@/lib/haptics";

import { annualSaving, periodText } from "./paywall-state";

export interface PlanOptionsProps {
  products: readonly StoreProduct[];
  selectedId: string;
  disabled?: boolean;
  onSelect(product: StoreProduct): void;
}

/** The plans on sale as a radio group. The billed price is the largest price on each card. */
export function PlanOptions({ products, selectedId, disabled, onSelect }: PlanOptionsProps) {
  const saving = annualSaving(products);
  return (
    <View className="gap-3" accessibilityRole="radiogroup">
      {products.map(product => (
        <PlanOption
          key={product.id}
          product={product}
          saving={product.period === "annual" ? saving : null}
          selected={product.id === selectedId}
          disabled={disabled}
          onPress={() => {
            if (product.id !== selectedId) haptic("selection");
            onSelect(product);
          }}
        />
      ))}
    </View>
  );
}

function PlanOption({
  product,
  saving,
  selected,
  disabled = false,
  onPress,
}: {
  product: StoreProduct;
  saving: number | null;
  selected: boolean;
  disabled?: boolean;
  onPress(): void;
}) {
  const locale = useLocale();
  const words = periodText(product.period, product.priceText, locale);
  const savingText =
    saving === null
      ? null
      : m.mobile_billing_save(
          { percent: numberFormat(locale, { style: "percent" }).format(saving / 100) },
          { locale }
        );
  const monthText =
    product.pricePerMonthText &&
    m.mobile_billing_price_per_month({ price: product.pricePerMonthText }, { locale });
  const label = [words.plan, words.price, monthText, savingText];
  return (
    <Pressable
      accessibilityRole="radio"
      accessibilityLabel={label.filter(Boolean).join(", ")}
      accessibilityState={{ checked: selected, disabled }}
      disabled={disabled}
      onPress={onPress}
      className={cn(
        "flex-row items-center gap-3 rounded-xl border-2 bg-card p-4 active:bg-surface-2",
        selected ? "border-primary" : "border-line"
      )}
    >
      <View
        className={cn(
          "size-6 items-center justify-center rounded-pill",
          selected ? "bg-primary" : "border-2 border-line-strong"
        )}
      >
        {selected && <Icon icon={Check} size={15} color="primary-foreground" />}
      </View>
      <View className="flex-1 flex-row flex-wrap items-center justify-between gap-x-4 gap-y-1">
        <View className="flex-row flex-wrap items-center gap-2">
          <Text variant="body" weight="semibold">
            {words.plan}
          </Text>
          {savingText && (
            <View className="rounded-pill bg-success-tint px-2 py-0.5">
              <Text variant="badge" tone="success">
                {savingText}
              </Text>
            </View>
          )}
        </View>
        <View className="shrink">
          <Text variant="body" weight="semibold">
            {product.priceText}{" "}
            <Text variant="meta" tone="muted">
              {words.unit}
            </Text>
          </Text>
          {monthText && (
            <Text variant="caption" tone="muted">
              {monthText}
            </Text>
          )}
        </View>
      </View>
    </Pressable>
  );
}

/** Holds the height of the two plans while the store answers. */
export function PlanOptionsSkeleton() {
  const locale = useLocale();
  return (
    <View
      className="gap-3"
      accessible
      accessibilityLabel={m.mobile_billing_plans_loading({}, { locale })}
      accessibilityState={{ busy: true }}
    >
      {["annual", "monthly"].map(period => (
        <Surface key={period} padded={false} className="flex-row items-center gap-3 px-4 py-5">
          <Skeleton className="size-6" />
          <View className="flex-1 flex-row justify-between">
            <Skeleton className="h-5 w-20" />
            <Skeleton className="h-5 w-28" />
          </View>
        </Surface>
      ))}
    </View>
  );
}
