import type { AccountApi } from "@/data/account";

import type { ProviderSignIn } from "../auth/provider-sign-in";
import { cloudErrorCode, cloudRequest, commonErrorCode, type CloudFetch } from "../cloud-request";
import {
  toAccountDevice,
  toAccountOverview,
  toStoreSource,
  type WireAccount,
  type WireDevice,
} from "./account-wire";

export interface CloudAccountDeps {
  cloudFetch: CloudFetch;
  provider: Pick<ProviderSignIn, "reauthenticate" | "submitEmailCode">;
  /** Deletes the keys, tokens, grants, and cache of this phone, as sign-out does. */
  deleteLocalAccount(): Promise<unknown>;
}

/** The signed-in account over Compozy Cloud: plan, devices, re-authentication, and deletion. */
export function createCloudAccount(deps: CloudAccountDeps): AccountApi {
  const { cloudFetch, provider } = deps;
  return {
    async get() {
      return toAccountOverview(await cloudRequest<WireAccount>(cloudFetch, "GET", "/v1/account"));
    },

    async devices() {
      const { devices } = await cloudRequest<{ devices?: WireDevice[] | null }>(
        cloudFetch,
        "GET",
        "/v1/devices"
      );
      return (devices ?? []).map(toAccountDevice);
    },

    async revokeDevice(deviceId) {
      await cloudRequest(cloudFetch, "DELETE", `/v1/devices/${encodeURIComponent(deviceId)}`);
    },

    async reauthenticate(name, events) {
      try {
        const outcome = await provider.reauthenticate(name, {
          onFinishing: () => events?.onProviderReturned?.(),
        });
        if (outcome.type === "cancel") return { kind: "cancelled" };
        if (outcome.type === "email_code") return { kind: "email_code", sentTo: outcome.sentTo };
        return { kind: "fresh" };
      } catch (cause) {
        const code = cloudErrorCode(cause);
        if (code === "reauth_account_mismatch") return { kind: "error", error: "account_mismatch" };
        if (code === "fresh_auth_required") return { kind: "error", error: "not_fresh" };
        return { kind: "error", error: commonErrorCode(code) };
      }
    },

    async submitReauthCode(code) {
      try {
        await provider.submitEmailCode(code);
        return { kind: "fresh" };
      } catch (cause) {
        const error = cloudErrorCode(cause);
        // The email-code route uses this code for a wrong, an expired, and a used-up code.
        if (error === "fresh_auth_required") return { kind: "error", error: "invalid_code" };
        return { kind: "error", error: commonErrorCode(error) };
      }
    },

    async deleteAccount(confirmEmail) {
      let store: unknown;
      try {
        const result = await cloudRequest<{ store_subscription_active?: string }>(
          cloudFetch,
          "DELETE",
          "/v1/account",
          { confirm_email: confirmEmail }
        );
        store = result.store_subscription_active;
      } catch (cause) {
        const code = cloudErrorCode(cause);
        if (code === "fresh_auth_required") return { kind: "error", error: "not_fresh" };
        if (code === "confirm_email_mismatch") return { kind: "error", error: "email_mismatch" };
        return { kind: "error", error: commonErrorCode(code) };
      }
      // The server accepted the deletion, so a cleanup error cannot change the result.
      await deps.deleteLocalAccount().catch(() => undefined);
      return { kind: "deleting", storeSubscription: toStoreSource(store) };
    },
  };
}
