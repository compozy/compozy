import { waitFor } from "@testing-library/react-native";

import { createMemoryStore } from "@/data/key-value-store";
import { AppLock } from "@/features/lock/app-lock-service";

import { createE2EClock, isClockSkewLink, parseClockSkew } from "../e2e-clock";

describe("E2E clock override (E2E-008 support)", () => {
  test("only an E2E build applies the clock-skew link, and only after a background time", async () => {
    let real = 1_000_000;
    const clock = createE2EClock(() => real, true);
    const lock = new AppLock({
      store: createMemoryStore(),
      setSecureRecents: jest.fn(),
      now: clock.now,
      biometrics: { capability: async () => "biometric", authenticate: async () => "success" },
    });

    const appState = (state: "inactive" | "background" | "active") => {
      clock.handleAppState(state);
      lock.handleAppState(state);
    };
    lock.start({ restored: false });

    expect(clock.handleLink("compozy://e2e/clock-skew?ms=300000")).toBe(true);
    // The system can make the app inactive while it delivers the link.
    appState("inactive");
    appState("active");
    expect(clock.now()).toBe(real);
    appState("background");
    real += 3000;
    appState("active");
    // The lock shows when the phone answers what checks it has.
    await waitFor(() => expect(lock.getSnapshot().overlay).toBe("lock"));

    const production = createE2EClock(() => 0, false);
    expect(production.handleLink("compozy://e2e/clock-skew?ms=300000")).toBe(false);
    production.handleAppState("background");
    production.handleAppState("active");
    expect(production.now()).toBe(0);
  });

  test("ignores other links and out-of-range values", () => {
    expect(parseClockSkew("compozy://e2e/clock-skew?ms=300000")).toBe(300_000);
    expect(parseClockSkew("compozy:///e2e/clock-skew/?ms=1")).toBe(1);
    expect(parseClockSkew("https://app.compozy.com/auth/callback?code=x")).toBeNull();
    expect(parseClockSkew("compozy://e2e/clock-skew?ms=-5")).toBeNull();
    expect(parseClockSkew("compozy://e2e/clock-skew?ms=abc")).toBeNull();
    expect(parseClockSkew("compozy://e2e/clock-skew")).toBeNull();
    expect(isClockSkewLink("compozy://e2e/clock-skew")).toBe(true);
    expect(isClockSkewLink("compozy://sessions/ses_1")).toBe(false);
  });
});
