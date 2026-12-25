import { createRevenueCatStore } from "../billing/revenuecat-store";

const plan = (identifier: string, price: number) => ({
  product: {
    identifier,
    price,
    priceString: `$${price}`,
    pricePerMonthString: "$6.67",
  },
});

const customer = (pro: boolean) => ({ entitlements: { active: pro ? { pro: {} } : {} } });

function setup({ apiKey = "test_key" }: { apiKey?: string | null } = {}) {
  const sdk = {
    LOG_LEVEL: { ERROR: "ERROR" },
    setLogLevel: jest.fn(async () => undefined),
    configure: jest.fn(),
    logIn: jest.fn(async () => undefined),
    logOut: jest.fn(),
    getOfferings: jest.fn(async () => ({
      current: {
        annual: plan("compozy_pro_annual", 79.99),
        monthly: plan("compozy_pro_monthly", 9.99),
      },
    })),
    purchasePackage: jest.fn(async (_plan: unknown) => ({ customerInfo: customer(true) })),
    restorePurchases: jest.fn(async () => customer(false)),
    invalidateCustomerInfoCache: jest.fn(async () => undefined),
    getCustomerInfo: jest.fn(async () => customer(false)),
  };
  const load = jest.fn(async () => ({ default: sdk }));
  const store = createRevenueCatStore({
    apiKey: apiKey ?? undefined,
    // The test needs only the part of the SDK that the store calls.
    load: load as unknown as Parameters<typeof createRevenueCatStore>[0]["load"],
  });
  return { sdk, load, store };
}

describe("RevenueCat store", () => {
  it("Should start with the account ID and change it through logIn", async () => {
    const { sdk, store } = setup();
    await Promise.all([store.products("acc_1"), store.ownsPro("acc_1")]);
    await store.ownsPro("acc_2");
    expect(sdk.configure).toHaveBeenCalledTimes(1);
    expect(sdk.configure).toHaveBeenCalledWith({ apiKey: "test_key", appUserID: "acc_1" });
    expect(sdk.logIn).toHaveBeenCalledTimes(1);
    expect(sdk.logIn).toHaveBeenCalledWith("acc_2");
    expect(sdk.logOut).not.toHaveBeenCalled();
  });

  it("Should not load the native module without a key", async () => {
    const { load, store } = setup({ apiKey: null });
    await expect(store.products("acc_1")).rejects.toThrow("key is not set");
    expect(load).not.toHaveBeenCalled();
  });

  it("Should show the store prices, annual first, and buy the selected package", async () => {
    const { sdk, store } = setup();
    const products = await store.products("acc_1");
    expect(products.map(({ id, priceText }) => [id, priceText])).toEqual([
      ["compozy_pro_annual", "$79.99"],
      ["compozy_pro_monthly", "$9.99"],
    ]);
    await expect(store.purchase("acc_1", products[1]!)).resolves.toEqual({ kind: "purchased" });
    expect(sdk.purchasePackage.mock.calls[0]?.[0]).toMatchObject({
      product: { identifier: "compozy_pro_monthly" },
    });
  });

  it.each([
    [{ code: "1" }, { kind: "cancelled" }],
    [{ code: "0", userCancelled: true }, { kind: "cancelled" }],
    [{ code: "20" }, { kind: "pending" }],
    [{ code: "6" }, { kind: "already_owned" }],
    [{ code: "7" }, { kind: "other_account" }],
    [{ code: "3" }, { kind: "failed", reason: "not_allowed" }],
    [{ code: "10" }, { kind: "failed", reason: "offline" }],
    [{ code: "2" }, { kind: "failed", reason: "unknown" }],
  ])("Should map the purchase error %j to %j", async (error, outcome) => {
    const { sdk, store } = setup();
    const [product] = await store.products("acc_1");
    sdk.purchasePackage.mockRejectedValue(error);
    await expect(store.purchase("acc_1", product!)).resolves.toEqual(outcome);
  });

  it("Should not report Pro from the cache after the subscription ends", async () => {
    const { sdk, store } = setup();
    let cached: ReturnType<typeof customer> | null = customer(true);
    sdk.invalidateCustomerInfoCache.mockImplementation(async () => {
      cached = null;
      return undefined;
    });
    sdk.getCustomerInfo.mockImplementation(async () => cached ?? customer(false));
    await expect(store.ownsPro("acc_1")).resolves.toBe(false);
  });

  it("Should report a restore by the pro entitlement", async () => {
    const { sdk, store } = setup();
    await expect(store.restore("acc_1")).resolves.toEqual({ kind: "none" });
    sdk.restorePurchases.mockResolvedValue(customer(true));
    await expect(store.restore("acc_1")).resolves.toEqual({ kind: "restored" });
    sdk.restorePurchases.mockRejectedValue({ code: "7" });
    await expect(store.restore("acc_1")).resolves.toEqual({ kind: "other_account" });
  });
});
