import type { AuthorizeResult } from "compozy-bridge";

import { ProviderSignIn, type ProviderNative } from "../auth/provider-sign-in";
import { createRedirectWaiter } from "../auth/redirect";

const REDIRECT = "https://app.compozy.com/auth/callback";
const DEVICE = { name: "iPhone 17 Pro", model: "iPhone 17 Pro" };
const ENROLLED: AuthorizeResult = {
  kind: "enrolled",
  deviceId: "dev_01",
  account: { id: "acc_01", email: "pedro@example.com", plan: "pro", subscription: null },
};

function nativeFake(overrides: Partial<ProviderNative> = {}): jest.Mocked<ProviderNative> {
  return {
    beginAuthorize: jest.fn(async () => ({
      url: "https://cloud.compozy.com/v1/mobile/authorize?state=s1",
      state: "s1",
    })),
    openAuthSession: jest.fn(async () => ({
      type: "success" as const,
      url: `${REDIRECT}?code=mc_1&state=s1`,
    })),
    completeAuthorize: jest.fn(async () => ENROLLED),
    cancelAuthorize: jest.fn(async () => undefined),
    signInWithApple: jest.fn(async () => ENROLLED),
    submitReauthEmailCode: jest.fn(async () => undefined),
    ...overrides,
  } as jest.Mocked<ProviderNative>;
}

function service(native: ProviderNative, platform: "ios" | "android" = "ios") {
  return new ProviderSignIn({
    native,
    platform,
    device: () => DEVICE,
    waitForRedirect: () => ({
      result: Promise.resolve(`${REDIRECT}?code=mc_1&state=s1`),
      cancel: jest.fn(),
    }),
  });
}

describe("sign-in", () => {
  test("UT-040: a provider cancel ends the attempt and is not an error", async () => {
    const native = nativeFake({
      openAuthSession: jest.fn(async () => ({ type: "cancel" as const })),
    });
    const outcome = await service(native).signIn("github");
    expect(outcome).toEqual({ type: "cancel" });
    expect(native.cancelAuthorize).toHaveBeenCalled();
    expect(native.completeAuthorize).not.toHaveBeenCalled();
  });

  test("UT-040: cancelling the native Apple sheet is a cancel, not an error", async () => {
    const native = nativeFake({
      signInWithApple: jest.fn(async () => {
        throw Object.assign(new Error("Sign-in was cancelled."), { code: "auth_cancelled" });
      }),
    });
    await expect(service(native).signIn("apple")).resolves.toEqual({ type: "cancel" });
  });

  test("UT-041: a network failure keeps its error code", async () => {
    const native = nativeFake({
      completeAuthorize: jest.fn(async () => {
        throw Object.assign(new Error("Can't reach CompozyOS."), { code: "cloud_unreachable" });
      }),
    });
    const failure = await service(native)
      .signIn("google")
      .catch((error: { code: string }) => error);
    expect(failure).toMatchObject({ code: "cloud_unreachable" });
  });

  test("iOS Apple uses the native sheet; Android Apple uses the web flow with an ephemeral tab", async () => {
    const ios = nativeFake();
    await expect(service(ios, "ios").signIn("apple")).resolves.toMatchObject({
      type: "enrolled",
      deviceId: "dev_01",
    });
    expect(ios.signInWithApple).toHaveBeenCalledWith("enroll", DEVICE);
    expect(ios.beginAuthorize).not.toHaveBeenCalled();

    const android = nativeFake({
      openAuthSession: jest.fn(async () => ({ type: "opened" as const })),
    });
    await expect(service(android, "android").signIn("apple")).resolves.toMatchObject({
      type: "enrolled",
    });
    expect(android.beginAuthorize).toHaveBeenCalledWith("apple", "enroll");
    expect(android.openAuthSession).toHaveBeenCalledWith(expect.any(String), true);
    expect(android.completeAuthorize).toHaveBeenCalledWith(
      `${REDIRECT}?code=mc_1&state=s1`,
      DEVICE
    );
  });

  test("GitHub re-authentication returns the email-code step (Decision D7)", async () => {
    const native = nativeFake({
      completeAuthorize: jest.fn(async () => ({
        kind: "email_code" as const,
        sentTo: "p•••@example.com",
      })),
    });
    await expect(service(native).reauthenticate("github")).resolves.toEqual({
      type: "email_code",
      sentTo: "p•••@example.com",
    });
    expect(native.beginAuthorize).toHaveBeenCalledWith("github", "reauth");
  });
});

describe("Android redirect waiter", () => {
  function harness() {
    let urlListener: (url: string) => void = () => {};
    let stateListener: (state: string) => void = () => {};
    let timer: (() => void) | null = null;
    const waiter = createRedirectWaiter({
      redirectUri: REDIRECT,
      addUrlListener: listener => ((urlListener = listener), { remove: jest.fn() }),
      addAppStateListener: listener => ((stateListener = listener), { remove: jest.fn() }),
      setTimer: callback => ((timer = callback), 1),
      clearTimer: () => (timer = null),
    });
    return {
      pending: waiter(),
      url: (u: string) => urlListener(u),
      state: (s: string) => stateListener(s),
      fire: () => timer?.(),
    };
  }

  test("resolves with the App Link callback and ignores other links", async () => {
    const h = harness();
    h.state("background");
    h.url("https://app.compozy.com/other");
    h.url(`${REDIRECT}?code=mc_1&state=s1`);
    await expect(h.pending.result).resolves.toBe(`${REDIRECT}?code=mc_1&state=s1`);
  });

  test("returning to the app without a callback is a cancel", async () => {
    const h = harness();
    h.state("background");
    h.state("active");
    h.fire();
    await expect(h.pending.result).resolves.toBeNull();
  });
});
