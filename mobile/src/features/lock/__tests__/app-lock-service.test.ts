import { createMemoryStore } from "@/data/key-value-store";
import type { BiometricCapability, BiometricResult } from "@/data/types";

import { AppLock } from "../app-lock-service";

const MINUTE = 60_000;

/** The system check returns `results` in order, then a failure. */
function setup(
  results: Array<BiometricResult | Error> = [],
  capability: BiometricCapability = "biometric"
) {
  let now = 1_000_000;
  const store = createMemoryStore();
  const setSecureRecents = jest.fn();
  const authenticate = jest.fn(async (): Promise<BiometricResult> => {
    const result = results.shift() ?? "failed";
    if (result instanceof Error) throw result;
    return result;
  });
  /** A new process: it keeps the store and loses everything in memory. */
  const launch = async (restored: boolean, background = false) => {
    const lock = new AppLock({
      store,
      setSecureRecents,
      now: () => now,
      biometrics: { capability: async () => capability, authenticate },
    });
    lock.start({ restored, background });
    // The lock reads the capability of the phone first.
    await new Promise(resolve => setTimeout(resolve, 0));
    return lock;
  };
  return { launch, store, authenticate, setSecureRecents, advance: (ms: number) => (now += ms) };
}

const overlay = (lock: AppLock) => lock.getSnapshot().overlay;

describe("AppLock", () => {
  it("Should cover the app switcher and lock after 5 minutes away (UT-046)", async () => {
    const { launch, advance } = setup(["success"]);
    const lock = await launch(false);
    expect(overlay(lock)).toBe("none");
    lock.handleAppState("inactive");
    expect(overlay(lock)).toBe("cover");
    lock.handleAppState("background");
    advance(5 * MINUTE - 1000);
    lock.handleAppState("active");
    expect(overlay(lock)).toBe("none");

    lock.handleAppState("background");
    advance(5 * MINUTE);
    lock.handleAppState("active");
    expect(overlay(lock)).toBe("lock");
    await lock.unlock();
    expect(overlay(lock)).toBe("none");
  });

  it("Should keep a locked app locked after the user closes it and opens it again", async () => {
    const { launch, advance } = setup();
    const first = await launch(false);
    first.handleAppState("background");
    advance(MINUTE);
    const quick = await launch(true);
    expect(overlay(quick)).toBe("none");

    quick.handleAppState("background");
    advance(5 * MINUTE);
    quick.handleAppState("active");
    expect(overlay(quick)).toBe("lock");
    quick.handleAppState("background");
    advance(1000);
    expect(overlay(await launch(true))).toBe("lock");
  });

  it("Should count the time away while a push runs the app in the background", async () => {
    const { launch, advance } = setup();
    const first = await launch(false);
    first.handleAppState("background");
    advance(MINUTE);
    // The system ended the app, and a push starts it. The user returns much later.
    const woken = await launch(true, true);
    expect(overlay(woken)).toBe("none");
    advance(5 * MINUTE);
    woken.handleAppState("active");
    expect(overlay(woken)).toBe("lock");
  });

  it("Should ask before a decision only when the last check is older than 1 minute (UT-047)", async () => {
    const { launch, advance, authenticate } = setup(["success", "success", "cancelled"]);
    const lock = await launch(false);
    await expect(lock.confirm("Allow once")).resolves.toBe(true);
    advance(59_000);
    await expect(lock.confirm("Allow once")).resolves.toBe(true);
    expect(authenticate).toHaveBeenCalledTimes(1);
    advance(2_000);
    await expect(lock.confirm("Allow once")).resolves.toBe(true);
    expect(authenticate).toHaveBeenCalledTimes(2);
    // Account deletion asks every time.
    await expect(lock.confirm("Delete account", { always: true })).resolves.toBe(false);
    expect(authenticate).toHaveBeenCalledTimes(3);
  });

  it("Should turn off only after a successful check, and on without one (UT-048)", async () => {
    const { launch, authenticate, setSecureRecents } = setup(["cancelled", "failed", "success"]);
    const lock = await launch(false);
    for (const enabled of [true, true, false]) {
      await lock.setEnabled(false);
      expect(lock.getSnapshot().enabled).toBe(enabled);
    }
    expect(setSecureRecents).toHaveBeenLastCalledWith(false);
    expect((await launch(true)).getSnapshot()).toMatchObject({ enabled: false, overlay: "none" });

    await lock.setEnabled(true);
    expect(lock.getSnapshot().enabled).toBe(true);
    expect(authenticate).toHaveBeenCalledTimes(3);
  });

  it("Should count a broken system prompt as a failed attempt", async () => {
    const { launch } = setup([new Error("no activity")]);
    const lock = await launch(true);
    await lock.unlock();
    expect(lock.getSnapshot()).toMatchObject({
      overlay: "lock",
      checking: false,
      screen: { kind: "prompt", failures: 1 },
    });
  });

  it("Should not lock, or ask before a decision, on a phone that has no screen lock", async () => {
    const { launch, authenticate } = setup([], "none");
    const lock = await launch(true);
    expect(lock.getSnapshot()).toMatchObject({ available: false, overlay: "none" });
    await expect(lock.confirm("Allow once")).resolves.toBe(true);
    expect(authenticate).not.toHaveBeenCalled();
  });

  it("Should start the next account with app lock on, and never cover the sign-in screen", async () => {
    const { launch, advance } = setup(["success"]);
    const lock = await launch(false);
    await lock.setEnabled(false);
    lock.stop();
    lock.handleAppState("background");
    expect(overlay(lock)).toBe("none");
    advance(10 * MINUTE);
    lock.handleAppState("active");
    lock.start({ restored: false });
    expect(lock.getSnapshot()).toMatchObject({ enabled: true, overlay: "none" });
    expect(lock.needsRecheck()).toBe(true);
  });

  it("Should keep the stored values while the session of the launch still loads", async () => {
    const { launch, store } = setup(["success"]);
    await (await launch(false)).setEnabled(false);
    const lock = new AppLock({
      store,
      setSecureRecents: jest.fn(),
      now: () => 0,
      biometrics: { capability: async () => "biometric", authenticate: async () => "failed" },
    });
    lock.stop();
    lock.start({ restored: true });
    expect(lock.getSnapshot().enabled).toBe(false);
  });
});
