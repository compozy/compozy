import type { NativeSessionState, SessionChangeEvent } from "compozy-bridge";

import { createMemoryStore } from "@/data/key-value-store";

import { createCloudAuth, type CloudAuthDeps } from "../auth/cloud-auth";

const SIGNED_IN: NativeSessionState = {
  signedIn: true,
  deviceId: "dev_01",
  accountId: "acc_01",
  account: { id: "acc_01", email: "maya@example.com", plan: "free", subscription: null },
};

const SIGNED_OUT: NativeSessionState = {
  signedIn: false,
  deviceId: null,
  accountId: null,
  account: null,
};

const nativeError = (code: string) => Object.assign(new Error("Native failure."), { code });

function setup(overrides: Partial<CloudAuthDeps> = {}) {
  let emit: (event: SessionChangeEvent) => void = () => undefined;
  const calls: string[] = [];
  const deps = {
    provider: { signIn: jest.fn(async () => ({ type: "cancel" as const })) },
    getSession: jest.fn(async () => SIGNED_IN),
    signOut: jest.fn(async () => {
      calls.push("signOut");
      return { revoked: true };
    }),
    onSessionChange: (listener: typeof emit) => {
      emit = listener;
    },
    cloudFetch: jest.fn(async () => new Response("{}", { status: 503 })),
    store: createMemoryStore(),
    openStore: jest.fn(async () => undefined),
    nextForeground: jest.fn(async () => undefined),
    deleteLocalData: jest.fn(() => {
      calls.push("deleteLocalData");
    }),
    ...overrides,
  } satisfies CloudAuthDeps;
  const change = (event: SessionChangeEvent) => emit(event);
  return { auth: createCloudAuth(deps), deps, calls, change };
}

describe("restore and refresh", () => {
  test("US-001.AC-4: a relaunch opens without a cloud call and keeps the last known plan", async () => {
    const store = createMemoryStore();
    const answer = JSON.stringify({ plan: "pro", provider: "github", email: "maya@example.com" });
    const first = setup({ store, cloudFetch: async () => new Response(answer, { status: 200 }) });
    await expect(first.auth.restore()).resolves.toMatchObject({ plan: "free", provider: null });
    await expect(first.auth.refresh()).resolves.toMatchObject({ plan: "pro", provider: "github" });

    const relaunched = setup({ store });
    await expect(relaunched.auth.restore()).resolves.toEqual({
      accountId: "acc_01",
      deviceId: "dev_01",
      email: "maya@example.com",
      plan: "pro",
      provider: "github",
    });
    expect(relaunched.deps.cloudFetch).not.toHaveBeenCalled();
    // The cloud does not answer: the app keeps what it has.
    await expect(relaunched.auth.refresh()).resolves.toBeNull();
  });

  test("a restart before the first unlock waits for the user, and does not sign out", async () => {
    const getSession = jest.fn(async () => SIGNED_IN);
    getSession.mockRejectedValueOnce(nativeError("credentials_locked"));
    const { auth, deps } = setup({ getSession });
    await expect(auth.restore()).resolves.toMatchObject({ deviceId: "dev_01" });
    expect(deps.nextForeground).toHaveBeenCalledTimes(1);
    expect(deps.openStore).toHaveBeenCalledTimes(2);
  });

  test("the account answer of an ended session is dropped", async () => {
    const { auth } = setup({
      cloudFetch: async () => {
        await auth.signOut();
        return new Response(JSON.stringify({ plan: "pro" }), { status: 200 });
      },
    });
    await auth.restore();
    await expect(auth.refresh()).resolves.toBeNull();
  });
});

describe("sign-in", () => {
  test("keeps the chosen provider, because the enrollment answer does not name it", async () => {
    const { id, email } = { id: "acc_02", email: "leo@example.com" };
    const { auth } = setup({
      provider: {
        signIn: async () => ({
          type: "enrolled",
          deviceId: "dev_02",
          account: { id, email, plan: "pro", subscription: null },
        }),
      },
    });
    await expect(auth.signIn("google")).resolves.toEqual({
      kind: "signed_in",
      session: { accountId: id, deviceId: "dev_02", email, plan: "pro", provider: "google" },
    });
  });

  describe("with local data on the phone", () => {
    const enroll = (id: string) => ({
      signIn: async () => ({
        type: "enrolled" as const,
        deviceId: "dev_02",
        account: { id, email: "leo@example.com", plan: "free" as const, subscription: null },
      }),
    });
    const ownedBy = (account: string | null) => {
      const store = createMemoryStore();
      if (account !== null) store.set("session.account", account);
      return store;
    };

    test.each([
      ["another account", JSON.stringify({ id: "acc_01" })],
      ["no known account", null],
      ["an unreadable account", "{"],
    ])("deletes the data of %s before the new account opens", async (_name, owner) => {
      const steps: string[] = [];
      const store = ownedBy(owner);
      const { auth } = setup({
        provider: enroll("acc_02"),
        deleteLocalData: jest.fn(() => {
          steps.push("delete");
        }),
        openStore: jest.fn(async () => {
          steps.push("open");
        }),
        store: {
          getString: store.getString,
          set: (key, value) => {
            steps.push("write");
            store.set(key, value);
          },
        },
      });
      await expect(auth.signIn("google")).resolves.toMatchObject({ kind: "signed_in" });
      // The deletion closes the store, so the new account is written after it opens again.
      expect(steps).toEqual(["delete", "open", "write"]);
      expect(JSON.parse(store.getString("session.account")!)).toMatchObject({ id: "acc_02" });
    });

    test("keeps the data when the same account signs in again", async () => {
      const store = ownedBy(JSON.stringify({ id: "acc_02" }));
      const { auth, deps } = setup({ provider: enroll("acc_02"), store });
      await expect(auth.signIn("google")).resolves.toMatchObject({ kind: "signed_in" });
      expect(deps.deleteLocalData).not.toHaveBeenCalled();
    });

    test("finishes the deletion at the next start when the app stopped after the enrollment", async () => {
      const store = ownedBy(JSON.stringify({ id: "acc_old", email: "leo@example.com" }));
      const { auth, deps } = setup({ store });
      await expect(auth.restore()).resolves.toMatchObject({
        accountId: "acc_01",
        email: "maya@example.com",
      });
      expect(deps.deleteLocalData).toHaveBeenCalledTimes(1);
      // No cloud read ran, and the data of the new account already has its owner.
      expect(JSON.parse(store.getString("session.account")!)).toMatchObject({ id: "acc_01" });
    });
  });

  test.each([
    ["cloud_unreachable", "offline"],
    ["account_suspended", "account_suspended"],
    ["rate_limited", "rate_limited"],
    ["invalid_grant", "unknown"],
  ])("maps the error %s to %s (UT-041)", async (code, error) => {
    const { auth } = setup({ provider: { signIn: () => Promise.reject(nativeError(code)) } });
    await expect(auth.signIn("google")).resolves.toEqual({ kind: "error", error });
  });
});

describe("sign-out (UT-053)", () => {
  test("revokes through native code first, then deletes local data", async () => {
    const { auth, calls } = setup();
    await expect(auth.signOut()).resolves.toEqual({ revoked: true });
    expect(calls).toEqual(["signOut", "deleteLocalData"]);
  });

  test.each([
    ["the revoke fails", async () => ({ revoked: false })],
    ["native code fails", () => Promise.reject(nativeError("keychain_failed"))],
  ])("still deletes local data when %s", async (_name, signOut) => {
    const { auth, deps } = setup({ signOut });
    await expect(auth.signOut()).resolves.toEqual({ revoked: false });
    expect(deps.deleteLocalData).toHaveBeenCalledTimes(1);
  });

  test("a start without an account finishes a sign-out that stopped halfway", async () => {
    const ended = setup({ getSession: async () => SIGNED_OUT });
    await expect(ended.auth.restore()).resolves.toBeNull();
    expect(ended.deps.deleteLocalData).toHaveBeenCalledTimes(1);

    // An unknown state is not a sign-out, so the data stays.
    const unknown = setup({ getSession: () => Promise.reject(nativeError("keychain_failed")) });
    await expect(unknown.auth.restore()).resolves.toBeNull();
    expect(unknown.deps.deleteLocalData).not.toHaveBeenCalled();
  });

  test("US-007.AC-2: a remote revocation deletes local data and tells the app", async () => {
    const { auth, deps, change } = setup();
    const onRevoked = jest.fn();
    auth.onRevoked(onRevoked);
    await auth.restore();
    change({ signedIn: false, reason: "signed_out" });
    expect(onRevoked).not.toHaveBeenCalled();
    change({ signedIn: false, reason: "revoked" });
    expect(onRevoked).toHaveBeenCalledTimes(1);
    expect(deps.deleteLocalData).toHaveBeenCalledTimes(1);
  });
});
