import type { AccountDevice, AccountOverview, AccountSubscription } from "./account";
import type { StoreProduct } from "./billing";
import { FIXTURE_NOW, fixtureSession } from "./fixtures";

function minutesAgo(minutes: number): string {
  return new Date(FIXTURE_NOW.getTime() - minutes * 60_000).toISOString();
}

export const fixtureFreeOverview: AccountOverview = {
  plan: "free",
  paymentIssue: false,
  subscription: null,
};

function pro(subscription: Partial<AccountSubscription>, paymentIssue = false): AccountOverview {
  return {
    plan: "pro",
    paymentIssue,
    subscription: {
      source: "apple",
      interval: "year",
      currentPeriodEnd: "2027-12-21T15:00:00Z",
      cancelAtPeriodEnd: false,
      manage: "store",
      ...subscription,
    },
  };
}

/** One account for each subscription state of M12. */
export const fixtureOverviews = {
  free: fixtureFreeOverview,
  apple: pro({}),
  appleCanceled: pro({ cancelAtPeriodEnd: true, interval: "month" }),
  googlePlay: pro({
    source: "google_play",
    interval: "month",
    currentPeriodEnd: "2027-01-21T15:00:00Z",
  }),
  stripe: pro({ source: "stripe", manage: "stripe_portal" }),
  /** The cloud reports a payment issue only for Stripe (`BillingStatus` in the cloud). */
  stripePaymentIssue: pro({ source: "stripe", manage: "stripe_portal" }, true),
  complimentary: pro({
    source: "complimentary",
    interval: null,
    currentPeriodEnd: "2027-12-21T15:00:00Z",
    manage: "none",
  }),
} satisfies Record<string, AccountOverview>;

export const fixtureDevices: AccountDevice[] = [
  {
    id: fixtureSession.deviceId,
    name: "iPhone 17 Pro",
    kind: "mobile",
    lastSeenAt: minutesAgo(0),
    thisDevice: true,
    platform: "ios",
    model: "iPhone 17 Pro",
  },
  {
    id: "dev_01JFB7Q2X8WD",
    name: "Pixel 10",
    kind: "mobile",
    lastSeenAt: minutesAgo(60 * 26),
    thisDevice: false,
    platform: "android",
    model: "Pixel 10",
  },
  {
    id: "dev_01JF8Z6X2N4Q",
    name: "Studio MacBook Pro",
    kind: "desktop",
    lastSeenAt: minutesAgo(3),
    thisDevice: false,
    platform: null,
    model: null,
  },
  {
    id: "dev_01JF9C1V5H0K",
    name: "build-01",
    kind: "cli",
    lastSeenAt: minutesAgo(60 * 5),
    thisDevice: false,
    platform: null,
    model: null,
  },
  {
    id: "dev_01JFD4T8R3MB",
    name: "Chrome on Windows",
    kind: "browser",
    lastSeenAt: minutesAgo(60 * 24 * 9),
    thisDevice: false,
    platform: null,
    model: null,
  },
];

/** Prices for the gallery and tests only. The app shows the price that the store returns. */
export const fixtureProducts: StoreProduct[] = [
  {
    id: "compozy_pro_annual",
    period: "annual",
    price: 79.99,
    priceText: "$79.99",
    pricePerMonthText: "$6.67",
  },
  {
    id: "compozy_pro_monthly",
    period: "monthly",
    price: 9.99,
    priceText: "$9.99",
    pricePerMonthText: null,
  },
];

/** A long localized price, to check that the plan cards wrap. */
export const fixtureLocalizedProducts: StoreProduct[] = [
  {
    id: "compozy_pro_annual",
    period: "annual",
    price: 449.9,
    priceText: "R$ 449,90",
    pricePerMonthText: "R$ 37,49",
  },
  {
    id: "compozy_pro_monthly",
    period: "monthly",
    price: 54.9,
    priceText: "R$ 54,90",
    pricePerMonthText: null,
  },
];
