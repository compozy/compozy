import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_billing";

import type { BillingPeriod, StoreProduct } from "@/data/billing";

export type PaywallNotice =
  | "restore_none"
  | "other_account"
  | "offline"
  | "not_allowed"
  | "purchase_failed"
  | "restore_failed";

export type PlansState =
  | { status: "loading" }
  | { status: "unavailable" }
  | { status: "ready"; products: StoreProduct[] };

/** Everything the paywall can show (M2). */
export type PaywallState =
  | {
      view: "plans";
      plans: PlansState;
      /** A store sheet or a restore is in progress. */
      busy: "purchase" | "restore" | null;
      notice: PaywallNotice | null;
    }
  /** The store waits for an approval or a payment (US-003.EC-2). */
  | { view: "pending"; checking: boolean }
  /** The store charged the user and the cloud has not confirmed Pro yet (US-003.EC-3). */
  | { view: "finishing"; slow: boolean }
  /** No confirmation after 2 minutes. This view never offers a second purchase. */
  | { view: "timeout"; checking: boolean }
  /** `closing`: the user selected Continue, and the app opens over this view. */
  | { view: "success"; closing: boolean };

export const INITIAL_PAYWALL: PaywallState = {
  view: "plans",
  plans: { status: "loading" },
  busy: null,
  notice: null,
};

type Message = (inputs: Record<string, never>, options: { locale: Locale }) => string;
type PriceMessage = (inputs: { price: string }, options: { locale: Locale }) => string;

const NOTICE: Record<PaywallNotice, Message> = {
  restore_none: m.mobile_billing_notice_restore_none,
  other_account: m.mobile_billing_notice_other_account,
  offline: m.mobile_billing_notice_offline,
  not_allowed: m.mobile_billing_notice_not_allowed,
  purchase_failed: m.mobile_billing_notice_purchase_failed,
  restore_failed: m.mobile_billing_notice_restore_failed,
};

export const noticeText = (notice: PaywallNotice, locale: Locale) => NOTICE[notice]({}, { locale });

interface PeriodWords {
  plan: Message;
  unit: Message;
  price: PriceMessage;
  appleTerms: PriceMessage;
  googleTerms: PriceMessage;
}

const PERIOD: Record<BillingPeriod, PeriodWords> = {
  monthly: {
    plan: m.mobile_billing_plan_monthly,
    unit: m.mobile_billing_per_month,
    price: m.mobile_billing_price_per_month,
    appleTerms: m.mobile_billing_renewal_apple_monthly,
    googleTerms: m.mobile_billing_renewal_google_monthly,
  },
  annual: {
    plan: m.mobile_billing_plan_annual,
    unit: m.mobile_billing_per_year,
    price: m.mobile_billing_price_per_year,
    appleTerms: m.mobile_billing_renewal_apple_annual,
    googleTerms: m.mobile_billing_renewal_google_annual,
  },
};

/** The words of a billing period. The store formats the price: the app never does it again. */
export function periodText(period: BillingPeriod, priceText: string, locale: Locale) {
  const words = PERIOD[period];
  return {
    plan: words.plan({}, { locale }),
    unit: words.unit({}, { locale }),
    price: words.price({ price: priceText }, { locale }),
  };
}

/**
 * How much less a year costs on the annual plan than on the monthly plan, in whole percent.
 * Null when one plan is absent or the annual plan saves nothing.
 */
export function annualSaving(products: readonly StoreProduct[]): number | null {
  const monthly = products.find(product => product.period === "monthly");
  const annual = products.find(product => product.period === "annual");
  if (!monthly || !annual || monthly.price <= 0) return null;
  const saving = Math.floor((1 - annual.price / (monthly.price * 12)) * 100);
  return saving > 0 ? saving : null;
}

/** The renewal terms that each store requires next to the purchase button. */
export function renewalTerms(product: StoreProduct, platform: string, locale: Locale): string {
  const { appleTerms, googleTerms } = PERIOD[product.period];
  const terms = platform === "android" ? googleTerms : appleTerms;
  return terms({ price: product.priceText }, { locale });
}
