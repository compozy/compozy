import type { AuthProvider, PlanName } from "./types";

/** Where the Pro plan comes from (`subscription.source`). */
export type SubscriptionSource = "stripe" | "apple" | "google_play" | "complimentary";

/** The two sources that a phone store bills. */
export type StoreSource = Extract<SubscriptionSource, "apple" | "google_play">;

/** Where the owner manages the subscription (`subscription.manage`). */
export type SubscriptionManage = "stripe_portal" | "store" | "none";

export interface AccountSubscription {
  source: SubscriptionSource;
  interval: "month" | "year" | null;
  /** ISO time of the next renewal, or of the end when the subscription is canceled. */
  currentPeriodEnd: string | null;
  cancelAtPeriodEnd: boolean;
  manage: SubscriptionManage;
}

/** The part of the cloud `AccountSummary` that the phone reads. */
export interface AccountOverview {
  plan: PlanName;
  /** The last compozy.com payment failed. The cloud does not report a store payment issue. */
  paymentIssue: boolean;
  subscription: AccountSubscription | null;
}

export type AccountDeviceKind = "desktop" | "cli" | "browser" | "mobile";

export interface AccountDevice {
  id: string;
  name: string;
  kind: AccountDeviceKind;
  /** ISO time. */
  lastSeenAt: string;
  thisDevice: boolean;
  /** Set for phones only. */
  platform: "ios" | "android" | null;
  model: string | null;
}

/** Errors that every account call can return. */
type CommonAccountError = "offline" | "rate_limited" | "unknown";

/** Result of one provider re-authentication. The server decides whether it is fresh. */
export type ReauthOutcome =
  | { kind: "fresh" }
  /** GitHub accounts: the server sent a 6-digit code to the account email (Decision D7). */
  | { kind: "email_code"; sentTo: string }
  | { kind: "cancelled" }
  | {
      kind: "error";
      error:
        | CommonAccountError
        /** `reauth_account_mismatch`: the user signed in with another account. */
        | "account_mismatch"
        /** `fresh_auth_required`: the provider did not prove a new sign-in. */
        | "not_fresh";
    };

export type ReauthCodeOutcome =
  | { kind: "fresh" }
  /** `invalid_code`: the code is wrong or expired, or its 5 attempts are used. */
  | { kind: "error"; error: CommonAccountError | "invalid_code" };

export type DeleteAccountOutcome =
  /** `storeSubscription`: this store keeps billing the owner after the deletion. */
  | { kind: "deleting"; storeSubscription: StoreSource | null }
  | {
      kind: "error";
      error:
        | CommonAccountError
        /** `fresh_auth_required`: the re-authentication is older than 10 minutes. */
        | "not_fresh"
        /** `confirm_email_mismatch`. */
        | "email_mismatch";
    };

export interface AccountApi {
  /** `GET /v1/account`. Rejects when the cloud does not answer. */
  get(): Promise<AccountOverview>;
  /** `GET /v1/devices`. Rejects when the cloud does not answer. */
  devices(): Promise<AccountDevice[]>;
  /** `DELETE /v1/devices/{id}`, for other phones only (Decision D6). Rejects when it fails. */
  revokeDevice(deviceId: string): Promise<void>;
  /**
   * Opens the provider and proves a new sign-in to the server: `POST /v1/mobile/reauth`, or
   * `POST /v1/mobile/sign-in/apple` with `X-Compozy-Purpose: reauth` for Apple on iOS. It adds no
   * device. `onProviderReturned` fires when the provider closes with a result.
   */
  reauthenticate(
    provider: AuthProvider,
    events?: { onProviderReturned?(): void }
  ): Promise<ReauthOutcome>;
  /** `POST /v1/mobile/reauth/email-code`. */
  submitReauthCode(code: string): Promise<ReauthCodeOutcome>;
  /**
   * `DELETE /v1/account` with `confirm_email`. After `deleting`, the data source has also deleted
   * the keys, tokens, bridge grants, and cache of this phone. The server revoked its credentials,
   * so no device revoke follows.
   */
  deleteAccount(confirmEmail: string): Promise<DeleteAccountOutcome>;
}
