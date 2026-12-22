import type { AccountOverview, SubscriptionSource } from "./account";

/** Answer of `POST /v1/billing/store-purchase-intent`. */
export type PurchaseIntent =
  | { allowed: true }
  /** `already_pro`: the account has Pro from this source, so the store sheet must not open. */
  | { allowed: false; source: SubscriptionSource };

/** The cloud side of a store purchase. Only the cloud decides that an account has Pro. */
export interface BillingApi {
  /** `POST /v1/billing/store-purchase-intent`. Runs before each store sheet. Rejects offline. */
  purchaseIntent(): Promise<PurchaseIntent>;
  /**
   * `POST /v1/billing/store-sync`. The cloud reads the store subscription of the account and
   * returns the account. Rejects when the cloud or the store service does not answer.
   */
  sync(): Promise<AccountOverview>;
}

export type BillingPeriod = "monthly" | "annual";

/** A subscription as the store describes it. Every price text comes from the store. */
export interface StoreProduct {
  id: string;
  period: BillingPeriod;
  /** Price in the store currency. Use it to compare plans, never to show a price. */
  price: number;
  /** Localized price of one period, for example "$79.99". */
  priceText: string;
  /** Localized price of one month of an annual plan. Null when the store does not give it. */
  pricePerMonthText: string | null;
}

export type StorePurchaseOutcome =
  /** The store charged the user. The cloud still has to confirm Pro. */
  | { kind: "purchased" }
  | { kind: "cancelled" }
  /** Parental approval or a slow payment method. The store confirms it later. */
  | { kind: "pending" }
  /** This store account already pays for the product. A restore connects it. */
  | { kind: "already_owned" }
  /** The store subscription belongs to another CompozyOS account. */
  | { kind: "other_account" }
  | { kind: "failed"; reason: "offline" | "not_allowed" | "unknown" };

export type StoreRestoreOutcome =
  | { kind: "restored" }
  | { kind: "none" }
  | { kind: "other_account" }
  | { kind: "failed"; reason: "offline" | "unknown" };

/**
 * The App Store or Google Play, through RevenueCat. Every call names the CompozyOS account, so no
 * purchase is anonymous.
 */
export interface StoreApi {
  /** The Pro plans on sale. Rejects when the store gives none. */
  products(accountId: string): Promise<StoreProduct[]>;
  /** Opens the store sheet. */
  purchase(accountId: string, product: StoreProduct): Promise<StorePurchaseOutcome>;
  restore(accountId: string): Promise<StoreRestoreOutcome>;
  /**
   * True when the store says that this account owns Pro. The app uses it only to continue a
   * purchase after a restart. It never turns Pro on.
   */
  ownsPro(accountId: string): Promise<boolean>;
}
