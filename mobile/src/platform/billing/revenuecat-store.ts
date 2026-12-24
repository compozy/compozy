import type { CustomerInfo, PurchasesPackage } from "react-native-purchases";

import type {
  BillingPeriod,
  StoreApi,
  StoreProduct,
  StorePurchaseOutcome,
  StoreRestoreOutcome,
} from "@/data/billing";

type RevenueCatModule = typeof import("react-native-purchases");

/** The RevenueCat entitlement that the store products unlock. */
const PRO_ENTITLEMENT = "pro";

/** `PURCHASES_ERROR_CODE` values. The enum is a runtime import, and this file loads the SDK late. */
const ERROR = {
  cancelled: "1",
  notAllowed: "3",
  alreadyPurchased: "6",
  receiptInUse: "7",
  network: "10",
  receiptInUseBySubscriber: "13",
  pending: "20",
  offline: "35",
} as const;

export interface RevenueCatStoreDeps {
  /** The public SDK key of this platform. Without it, the store has no plans. */
  apiKey: string | undefined;
  /** Loads the native module. Expo Go does not contain it, so nothing loads it at start. */
  load(): Promise<RevenueCatModule>;
}

function readError(cause: unknown): { code: string; cancelled: boolean } {
  const error = (cause ?? {}) as { code?: unknown; userCancelled?: unknown };
  const code = typeof error.code === "string" ? error.code : "";
  return { code, cancelled: error.userCancelled === true || code === ERROR.cancelled };
}

function isOffline(code: string): boolean {
  return code === ERROR.network || code === ERROR.offline;
}

function isOtherAccount(code: string): boolean {
  return code === ERROR.receiptInUse || code === ERROR.receiptInUseBySubscriber;
}

function hasPro(info: CustomerInfo): boolean {
  return info.entitlements.active[PRO_ENTITLEMENT] !== undefined;
}

function toProduct({ product }: PurchasesPackage, period: BillingPeriod): StoreProduct {
  return {
    id: product.identifier,
    period,
    price: product.price,
    priceText: product.priceString,
    pricePerMonthText: period === "annual" ? product.pricePerMonthString : null,
  };
}

/**
 * The App Store and Google Play through RevenueCat. The SDK starts with the CompozyOS account ID,
 * so it never creates an anonymous customer. The app never calls the SDK `logOut`, because that
 * call creates one. The next account replaces the last one through `logIn`.
 */
export function createRevenueCatStore({ apiKey, load }: RevenueCatStoreDeps): StoreApi {
  let packages = new Map<string, PurchasesPackage>();
  let activeAccount: string | null = null;
  let connecting: Promise<unknown> = Promise.resolve();

  async function switchTo(accountId: string): Promise<RevenueCatModule["default"]> {
    if (!apiKey) throw new Error("The RevenueCat public SDK key is not set.");
    const { default: Purchases } = await load();
    if (activeAccount === accountId) return Purchases;
    if (activeAccount === null) {
      // Lower levels print receipts and customer data.
      await Purchases.setLogLevel(Purchases.LOG_LEVEL.ERROR);
      Purchases.configure({ apiKey, appUserID: accountId });
    } else {
      await Purchases.logIn(accountId);
    }
    activeAccount = accountId;
    return Purchases;
  }

  /** Runs one account change at a time, so a call never uses the customer of another account. */
  function connect(accountId: string): Promise<RevenueCatModule["default"]> {
    const next = connecting.then(() => switchTo(accountId));
    connecting = next.catch(() => undefined);
    return next;
  }

  async function loadProducts(accountId: string): Promise<StoreProduct[]> {
    const Purchases = await connect(accountId);
    const { current } = await Purchases.getOfferings();
    const plans: [PurchasesPackage | null | undefined, BillingPeriod][] = [
      [current?.annual, "annual"],
      [current?.monthly, "monthly"],
    ];
    const products: StoreProduct[] = [];
    packages = new Map();
    for (const [plan, period] of plans) {
      if (!plan) continue;
      packages.set(plan.product.identifier, plan);
      products.push(toProduct(plan, period));
    }
    if (products.length === 0) throw new Error("The store returned no Pro plan.");
    return products;
  }

  return {
    products: loadProducts,

    async purchase(accountId, product): Promise<StorePurchaseOutcome> {
      try {
        const Purchases = await connect(accountId);
        const plan = packages.get(product.id);
        if (!plan) return { kind: "failed", reason: "unknown" };
        await Purchases.purchasePackage(plan);
        return { kind: "purchased" };
      } catch (cause) {
        const { code, cancelled } = readError(cause);
        if (cancelled) return { kind: "cancelled" };
        if (code === ERROR.pending) return { kind: "pending" };
        if (code === ERROR.alreadyPurchased) return { kind: "already_owned" };
        if (isOtherAccount(code)) return { kind: "other_account" };
        if (code === ERROR.notAllowed) return { kind: "failed", reason: "not_allowed" };
        return { kind: "failed", reason: isOffline(code) ? "offline" : "unknown" };
      }
    },

    async restore(accountId): Promise<StoreRestoreOutcome> {
      try {
        const Purchases = await connect(accountId);
        return { kind: hasPro(await Purchases.restorePurchases()) ? "restored" : "none" };
      } catch (cause) {
        const { code, cancelled } = readError(cause);
        // The user closed the store sign-in, so nothing was restored.
        if (cancelled) return { kind: "none" };
        if (isOtherAccount(code)) return { kind: "other_account" };
        return { kind: "failed", reason: isOffline(code) ? "offline" : "unknown" };
      }
    },

    async ownsPro(accountId) {
      const Purchases = await connect(accountId);
      // The SDK can answer from its cache, which still shows Pro after the subscription ends.
      await Purchases.invalidateCustomerInfoCache();
      return hasPro(await Purchases.getCustomerInfo());
    },
  };
}
