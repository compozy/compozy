import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_billing";

import type {
  AccountOverview,
  AccountSubscription,
  StoreSource,
  SubscriptionSource,
} from "@/data/account";
import { STORE_SUBSCRIPTION_URL } from "@/lib/links";

/** The names of the phone stores. They are the same in every language. */
export const STORE_NAME: Record<StoreSource, string> = {
  apple: "App Store",
  google_play: "Google Play",
};

export type ManageAction =
  /** Opens the subscription page of the store that bills the user. */
  { kind: "store"; url: string } | { kind: "web_text" } | { kind: "none" };

export interface SubscriptionPresentation {
  plan: string;
  source: string | null;
  /** "Renews" or "Ends" with its date. Null after a failed payment: that renewal did not happen. */
  period: string | null;
  /**
   * The cloud reports a payment issue only for a compozy.com subscription. The account can have a
   * store subscription at the same time, so the text names compozy.com.
   */
  paymentIssue: string | null;
  manage: ManageAction;
}

export function isStoreSource(source: SubscriptionSource | undefined): source is StoreSource {
  return source === "apple" || source === "google_play";
}

function sourceLabel(source: SubscriptionSource, locale: Locale): string {
  if (source === "stripe") return "compozy.com";
  if (source === "complimentary") return m.mobile_billing_complimentary({}, { locale });
  return STORE_NAME[source];
}

function periodLine(
  { source, currentPeriodEnd, cancelAtPeriodEnd }: AccountSubscription,
  locale: Locale
): string | null {
  if (!currentPeriodEnd) return null;
  const date = new Date(currentPeriodEnd).toLocaleDateString(locale, {
    month: "short",
    day: "numeric",
    year: "numeric",
  });
  // Nobody pays for complimentary Pro, so it never renews.
  return cancelAtPeriodEnd || source === "complimentary"
    ? m.mobile_billing_ends({ date }, { locale })
    : m.mobile_billing_renews({ date }, { locale });
}

function manageAction(overview: AccountOverview): ManageAction {
  const subscription = overview.subscription;
  if (!subscription) return { kind: "none" };
  if (subscription.manage === "stripe_portal") return { kind: "web_text" };
  if (subscription.manage === "store" && isStoreSource(subscription.source)) {
    return { kind: "store", url: STORE_SUBSCRIPTION_URL[subscription.source] };
  }
  return { kind: "none" };
}

/** What Settings shows for the subscription of an account (US-004). */
export function presentSubscription(
  overview: AccountOverview,
  locale: Locale
): SubscriptionPresentation {
  const { subscription } = overview;
  const renewalFailed = overview.paymentIssue && subscription?.source === "stripe";
  return {
    plan: overview.plan === "pro" ? "Compozy Pro" : m.mobile_billing_free({}, { locale }),
    source: subscription && sourceLabel(subscription.source, locale),
    period: subscription && !renewalFailed ? periodLine(subscription, locale) : null,
    paymentIssue: overview.paymentIssue ? m.mobile_billing_payment_issue({}, { locale }) : null,
    manage: manageAction(overview),
  };
}
