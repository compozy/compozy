import type {
  AccountApi,
  AccountDevice,
  AccountOverview,
  DeleteAccountOutcome,
  ReauthOutcome,
} from "./account";
import {
  fixtureDevices,
  fixtureFreeOverview,
  fixtureOverviews,
  fixtureProducts,
} from "./account-fixtures";
import type { BillingApi, StoreApi, StorePurchaseOutcome, StoreRestoreOutcome } from "./billing";
import type { PlanName } from "./types";

/** The only code that the fixture email step accepts. */
export const FIXTURE_REAUTH_CODE = "123456";

export interface FixtureAccountOptions {
  overview?: AccountOverview;
  devices?: AccountDevice[];
  /** Result of the provider step. By default GitHub sends an email code and the others are fresh. */
  reauth?: ReauthOutcome;
  /** Result of `DELETE /v1/account`. By default it accepts the account email only. */
  deletion?: DeleteAccountOutcome;
  purchase?: StorePurchaseOutcome;
  restore?: StoreRestoreOutcome;
  /**
   * `store-sync` calls until the cloud confirms a purchase. `Infinity` never confirms it, which
   * shows the 2-minute timeout.
   */
  confirmAfterSyncs?: number;
}

interface FixtureAccountDeps {
  email: string;
  latencyMs: number;
  onDeleted(): void;
}

const delay = (ms: number) => new Promise<void>(resolve => setTimeout(resolve, ms));

/** One in-memory account: its devices, its deletion, its plan, and the store that sells the plan. */
export function createFixtureAccount(
  options: FixtureAccountOptions,
  { email, latencyMs, onDeleted }: FixtureAccountDeps
): { account: AccountApi; billing: BillingApi; store: StoreApi; currentPlan(): PlanName } {
  let overview = options.overview ?? fixtureFreeOverview;
  let devices = options.devices ?? fixtureDevices;
  let owned = false;
  let syncsLeft = options.confirmAfterSyncs ?? 2;

  const account: AccountApi = {
    async get() {
      await delay(latencyMs);
      return overview;
    },
    async devices() {
      await delay(latencyMs);
      return devices;
    },
    async revokeDevice(deviceId) {
      await delay(latencyMs);
      devices = devices.filter(device => device.id !== deviceId);
    },
    async reauthenticate(provider, events) {
      await delay(latencyMs);
      if (options.reauth?.kind === "cancelled") return options.reauth;
      events?.onProviderReturned?.();
      await delay(latencyMs);
      if (options.reauth) return options.reauth;
      if (provider !== "github") return { kind: "fresh" };
      return { kind: "email_code", sentTo: `${email[0]}•••@${email.split("@").at(-1)}` };
    },
    async submitReauthCode(code) {
      await delay(latencyMs);
      return code === FIXTURE_REAUTH_CODE
        ? { kind: "fresh" }
        : { kind: "error", error: "invalid_code" };
    },
    async deleteAccount(confirmEmail) {
      await delay(latencyMs);
      if (options.deletion) {
        if (options.deletion.kind === "deleting") onDeleted();
        return options.deletion;
      }
      if (confirmEmail.trim().toLowerCase() !== email.toLowerCase()) {
        return { kind: "error", error: "email_mismatch" };
      }
      onDeleted();
      const source = overview.subscription?.source;
      return {
        kind: "deleting",
        storeSubscription: source === "apple" || source === "google_play" ? source : null,
      };
    },
  };

  const billing: BillingApi = {
    async purchaseIntent() {
      await delay(latencyMs);
      return overview.plan === "pro" && overview.subscription
        ? { allowed: false, source: overview.subscription.source }
        : { allowed: true };
    },
    async sync() {
      await delay(latencyMs);
      if (owned && overview.plan === "free") {
        syncsLeft -= 1;
        if (syncsLeft <= 0) overview = fixtureOverviews.apple;
      }
      return overview;
    },
  };

  const store: StoreApi = {
    async products() {
      await delay(latencyMs);
      return fixtureProducts;
    },
    async purchase() {
      await delay(latencyMs);
      const outcome = options.purchase ?? { kind: "purchased" };
      owned = outcome.kind === "purchased";
      return outcome;
    },
    async restore() {
      await delay(latencyMs);
      const outcome = options.restore ?? { kind: "none" };
      owned = outcome.kind === "restored";
      return outcome;
    },
    async ownsPro() {
      return owned;
    },
  };

  return { account, billing, store, currentPlan: () => overview.plan };
}
