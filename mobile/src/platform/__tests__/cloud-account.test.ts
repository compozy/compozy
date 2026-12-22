import { BridgeError } from "compozy-bridge";

import { createCloudAccount } from "../account/cloud-account";
import { createCloudBilling } from "../billing/cloud-billing";

const answer = (status: number, body?: unknown) =>
  new Response(body === undefined ? null : JSON.stringify(body), { status });

function setup(response: () => Response | Promise<Response>) {
  const cloudFetch = jest.fn(async (_path: string, _init?: RequestInit) => response());
  const provider = { reauthenticate: jest.fn(), submitEmailCode: jest.fn() };
  const deleteLocalAccount = jest.fn(async () => undefined);
  return {
    cloudFetch,
    provider,
    deleteLocalAccount,
    account: createCloudAccount({ cloudFetch, provider, deleteLocalAccount }),
    billing: createCloudBilling(cloudFetch),
  };
}

const refused = (code: string) => new BridgeError(code, "refused");

describe("cloud account", () => {
  it("Should read the plan and the subscription", async () => {
    const { account, cloudFetch } = setup(() =>
      answer(200, {
        plan: "pro",
        payment_issue: true,
        subscription: {
          source: "apple",
          interval: "year",
          current_period_end: "2027-12-21T15:00:00Z",
          cancel_at_period_end: false,
          manage: "store",
        },
      })
    );
    await expect(account.get()).resolves.toEqual({
      plan: "pro",
      paymentIssue: true,
      subscription: {
        source: "apple",
        interval: "year",
        currentPeriodEnd: "2027-12-21T15:00:00Z",
        cancelAtPeriodEnd: false,
        manage: "store",
      },
    });
    expect(cloudFetch).toHaveBeenCalledWith("/v1/account", { method: "GET" });
  });

  it("Should delete the local account only after the server accepts the deletion", async () => {
    const accepted = setup(() =>
      answer(202, { state: "deleting", store_subscription_active: "google_play" })
    );
    await expect(accepted.account.deleteAccount("maya@studio.dev")).resolves.toEqual({
      kind: "deleting",
      storeSubscription: "google_play",
    });
    expect(accepted.cloudFetch).toHaveBeenCalledWith(
      "/v1/account",
      expect.objectContaining({
        method: "DELETE",
        body: JSON.stringify({ confirm_email: "maya@studio.dev" }),
      })
    );
    expect(accepted.deleteLocalAccount).toHaveBeenCalledTimes(1);

    const mismatch = setup(() => answer(400, { code: "confirm_email_mismatch", error: "" }));
    await expect(mismatch.account.deleteAccount("x@y.z")).resolves.toEqual({
      kind: "error",
      error: "email_mismatch",
    });
    const stale = setup(() => answer(403, { code: "fresh_auth_required", error: "" }));
    await expect(stale.account.deleteAccount("maya@studio.dev")).resolves.toEqual({
      kind: "error",
      error: "not_fresh",
    });
    expect(mismatch.deleteLocalAccount).not.toHaveBeenCalled();
    expect(stale.deleteLocalAccount).not.toHaveBeenCalled();
  });

  it.each([
    ["reauth_account_mismatch", "account_mismatch"],
    ["fresh_auth_required", "not_fresh"],
    ["cloud_unreachable", "offline"],
    ["rate_limited", "rate_limited"],
    ["apple_token_invalid", "unknown"],
  ])("Should map the re-authentication code %s to %s", async (code, error) => {
    const { account, provider } = setup(() => answer(200));
    provider.reauthenticate.mockRejectedValue(refused(code));
    await expect(account.reauthenticate("google")).resolves.toEqual({ kind: "error", error });
  });

  it("Should read fresh_auth_required as a wrong code in the email step", async () => {
    const { account, provider } = setup(() => answer(200));
    provider.submitEmailCode.mockRejectedValue(refused("fresh_auth_required"));
    await expect(account.submitReauthCode("000000")).resolves.toEqual({
      kind: "error",
      error: "invalid_code",
    });
  });

  it("Should reject a failed revoke", async () => {
    const { account, cloudFetch } = setup(() =>
      answer(403, { code: "device_kind_not_allowed", error: "" })
    );
    await expect(account.revokeDevice("dev_2")).rejects.toMatchObject({
      code: "device_kind_not_allowed",
    });
    expect(cloudFetch).toHaveBeenCalledWith("/v1/devices/dev_2", { method: "DELETE" });
  });
});

describe("cloud billing", () => {
  it("Should name the source that already holds Pro", async () => {
    const { billing } = setup(() =>
      answer(200, { allowed: false, reason: "already_pro", source: "stripe" })
    );
    await expect(billing.purchaseIntent()).resolves.toEqual({ allowed: false, source: "stripe" });
  });

  it("Should reject an answer that does not allow the purchase clearly", async () => {
    const { billing } = setup(() => answer(200, {}));
    await expect(billing.purchaseIntent()).rejects.toMatchObject({ code: "invalid_response" });
  });

  it("Should reject a failed store sync", async () => {
    const { billing } = setup(() => answer(500, { code: "store_sync_failed", error: "" }));
    await expect(billing.sync()).rejects.toMatchObject({ code: "store_sync_failed" });
  });
});
