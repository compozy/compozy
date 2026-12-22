import type { BillingApi } from "@/data/billing";

import { toAccountOverview, toSubscriptionSource, type WireAccount } from "../account/account-wire";
import { cloudRequest, CloudRequestError, type CloudFetch } from "../cloud-request";

/** `StorePurchaseIntent` in `internal/remoteproto/billing_store.go`. */
interface WirePurchaseIntent {
  allowed: boolean;
  source?: string;
}

/** The cloud side of a store purchase (Business Rule 11). */
export function createCloudBilling(cloudFetch: CloudFetch): BillingApi {
  return {
    async purchaseIntent() {
      const intent = await cloudRequest<WirePurchaseIntent>(
        cloudFetch,
        "POST",
        "/v1/billing/store-purchase-intent"
      );
      if (intent.allowed === true) return { allowed: true };
      const source = toSubscriptionSource(intent.source);
      if (!source) throw new CloudRequestError("invalid_response", 200);
      return { allowed: false, source };
    },

    async sync() {
      return toAccountOverview(
        await cloudRequest<WireAccount>(cloudFetch, "POST", "/v1/billing/store-sync")
      );
    },
  };
}
