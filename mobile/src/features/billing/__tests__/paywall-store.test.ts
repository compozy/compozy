import { AppState, type AppStateStatus } from "react-native";

import type { AccountOverview } from "@/data/account";
import { fixtureFreeOverview, fixtureOverviews, fixtureProducts } from "@/data/account-fixtures";
import type { StorePurchaseOutcome, StoreRestoreOutcome } from "@/data/billing";

import { annualSaving } from "../paywall-state";
import {
  FINISHING_POLL_MS,
  FINISHING_SLOW_MS,
  FINISHING_TIMEOUT_MS,
  holdsPaywall,
  PaywallStore,
} from "../paywall-store";

const PLAN = fixtureProducts[0]!;

let emitAppState: (state: AppStateStatus) => void;

beforeEach(() => {
  jest.useFakeTimers();
  jest.spyOn(AppState, "addEventListener").mockImplementation((_type, listener) => {
    emitAppState = listener as typeof emitAppState;
    return { remove: jest.fn() };
  });
});

afterEach(() => {
  jest.restoreAllMocks();
  jest.useRealTimers();
});

/** Runs the promise callbacks that are due now. */
const settle = () => jest.advanceTimersByTimeAsync(0);

async function openPaywall(
  options: {
    purchase?: StorePurchaseOutcome;
    restore?: StoreRestoreOutcome;
    ownsPro?: boolean;
  } = {}
) {
  const deps = {
    accountId: "acc_1",
    account: { get: jest.fn(async (): Promise<AccountOverview> => fixtureFreeOverview) },
    billing: {
      purchaseIntent: jest.fn(
        async (): Promise<{ allowed: true } | { allowed: false; source: "stripe" }> => ({
          allowed: true,
        })
      ),
      sync: jest.fn(async (): Promise<AccountOverview> => fixtureFreeOverview),
    },
    store: {
      products: jest.fn(async () => fixtureProducts),
      purchase: jest.fn(async () => options.purchase ?? ({ kind: "purchased" } as const)),
      restore: jest.fn(async () => options.restore ?? ({ kind: "none" } as const)),
      ownsPro: jest.fn(async () => options.ownsPro ?? false),
    },
    onPro: jest.fn(),
  };
  const store = new PaywallStore(deps);
  store.start();
  await settle();
  return { store, deps };
}

describe("paywall purchase", () => {
  it("Should ask the cloud before it opens the store sheet", async () => {
    const { store, deps } = await openPaywall();
    deps.billing.purchaseIntent.mockRejectedValueOnce(new Error("offline"));
    await store.subscribeTo(PLAN);
    expect(deps.store.purchase).not.toHaveBeenCalled();
    expect(store.getSnapshot()).toMatchObject({ view: "plans", busy: null, notice: "offline" });
  });

  it("Should open the app and not the store when the account already has Pro", async () => {
    const { store, deps } = await openPaywall();
    deps.billing.purchaseIntent.mockResolvedValueOnce({ allowed: false, source: "stripe" });
    deps.account.get.mockResolvedValueOnce(fixtureOverviews.stripe);
    await store.subscribeTo(PLAN);
    expect(deps.store.purchase).not.toHaveBeenCalled();
    expect(deps.onPro).toHaveBeenCalledWith(fixtureOverviews.stripe);
    expect(holdsPaywall(store.getSnapshot())).toBe(false);
  });

  it("Should keep the plans with no error after a cancel", async () => {
    const { store } = await openPaywall({ purchase: { kind: "cancelled" } });
    await store.subscribeTo(PLAN);
    expect(store.getSnapshot()).toMatchObject({ view: "plans", busy: null, notice: null });
  });

  it("Should set pending and check again on foreground (UT-043)", async () => {
    const { store, deps } = await openPaywall({ purchase: { kind: "pending" } });
    await store.subscribeTo(PLAN);
    expect(store.getSnapshot()).toEqual({ view: "pending", checking: false });
    expect(deps.billing.sync).not.toHaveBeenCalled();

    emitAppState("active");
    await settle();
    expect(deps.billing.sync).toHaveBeenCalledTimes(1);
    expect(store.getSnapshot()).toEqual({ view: "pending", checking: false });

    deps.billing.sync.mockResolvedValue(fixtureOverviews.apple);
    emitAppState("active");
    await settle();
    expect(store.getSnapshot()).toEqual({ view: "success", closing: false });
    expect(deps.onPro).toHaveBeenCalledWith(fixtureOverviews.apple);
  });

  it("Should keep You have Pro on the screen until the user continues", async () => {
    const { store, deps } = await openPaywall();
    deps.billing.sync.mockResolvedValue(fixtureOverviews.apple);
    await store.subscribeTo(PLAN);
    await settle();
    expect(store.getSnapshot()).toEqual({ view: "success", closing: false });
    expect(holdsPaywall(store.getSnapshot())).toBe(true);
    store.finishSuccess();
    expect(holdsPaywall(store.getSnapshot())).toBe(false);
  });
});

describe("paywall finishing", () => {
  it("Should poll until 120 s, show the timeout, and never buy again (UT-044)", async () => {
    const { store, deps } = await openPaywall();
    await store.subscribeTo(PLAN);
    expect(store.getSnapshot()).toEqual({ view: "finishing", slow: false });

    await jest.advanceTimersByTimeAsync(FINISHING_SLOW_MS);
    expect(store.getSnapshot()).toEqual({ view: "finishing", slow: true });

    await jest.advanceTimersByTimeAsync(FINISHING_TIMEOUT_MS - FINISHING_SLOW_MS - 1);
    expect(store.getSnapshot()).toEqual({ view: "finishing", slow: true });
    expect(deps.billing.sync.mock.calls.length).toBeGreaterThan(
      FINISHING_TIMEOUT_MS / FINISHING_POLL_MS - 2
    );

    await jest.advanceTimersByTimeAsync(1);
    expect(store.getSnapshot()).toEqual({ view: "timeout", checking: false });

    const polls = deps.billing.sync.mock.calls.length;
    await jest.advanceTimersByTimeAsync(FINISHING_TIMEOUT_MS);
    expect(deps.billing.sync).toHaveBeenCalledTimes(polls);

    await store.subscribeTo(PLAN);
    await store.checkAgain();
    expect(store.getSnapshot()).toEqual({ view: "timeout", checking: false });
    expect(deps.store.purchase).toHaveBeenCalledTimes(1);
  });

  it("Should read the account when the store service does not answer the cloud", async () => {
    const { store, deps } = await openPaywall();
    deps.billing.sync.mockRejectedValue(new Error("store_sync_failed"));
    deps.account.get.mockResolvedValue(fixtureOverviews.apple);
    await store.subscribeTo(PLAN);
    await settle();
    expect(store.getSnapshot()).toEqual({ view: "success", closing: false });
  });

  it("Should continue a charged purchase after a restart and show no plans", async () => {
    const { store, deps } = await openPaywall({ ownsPro: true });
    expect(store.getSnapshot()).toEqual({ view: "finishing", slow: false });
    await store.subscribeTo(PLAN);
    expect(deps.store.purchase).not.toHaveBeenCalled();
  });

  it("Should stop the checks when the paywall closes", async () => {
    const { store, deps } = await openPaywall();
    await store.subscribeTo(PLAN);
    store.stop();
    const polls = deps.billing.sync.mock.calls.length;
    deps.billing.sync.mockResolvedValue(fixtureOverviews.apple);
    await jest.advanceTimersByTimeAsync(FINISHING_TIMEOUT_MS);
    expect(deps.billing.sync).toHaveBeenCalledTimes(polls);
    expect(deps.onPro).not.toHaveBeenCalled();
  });
});

describe("paywall restore", () => {
  it.each([
    [{ kind: "none" }, "restore_none"],
    [{ kind: "other_account" }, "other_account"],
    [{ kind: "failed", reason: "offline" }, "offline"],
    [{ kind: "failed", reason: "unknown" }, "restore_failed"],
  ] as const)("Should report %j as %s", async (restore, notice) => {
    const { store } = await openPaywall({ restore });
    await store.restore();
    expect(store.getSnapshot()).toMatchObject({ view: "plans", busy: null, notice });
  });

  it("Should restore a plan that this store account already pays", async () => {
    const { store, deps } = await openPaywall({
      purchase: { kind: "already_owned" },
      restore: { kind: "restored" },
    });
    deps.billing.sync.mockResolvedValue(fixtureOverviews.apple);
    await store.subscribeTo(PLAN);
    await settle();
    expect(deps.store.restore).toHaveBeenCalledWith("acc_1");
    expect(store.getSnapshot()).toEqual({ view: "success", closing: false });
  });
});

describe("annual saving", () => {
  it("Should compare a year on both plans with the store prices", () => {
    expect(annualSaving(fixtureProducts)).toBe(33);
    expect(annualSaving(fixtureProducts.slice(0, 1))).toBeNull();
    const annualAtFullPrice = fixtureProducts.map(product =>
      product.period === "annual" ? { ...product, price: 9.99 * 12 } : product
    );
    expect(annualSaving(annualAtFullPrice)).toBeNull();
  });
});
