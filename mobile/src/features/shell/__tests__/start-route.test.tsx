import { act, fireEvent, render, screen } from "@testing-library/react-native";
import { router, Slot, type Href } from "expo-router";
import { renderRouter } from "expo-router/testing-library";
import { useSyncExternalStore } from "react";

import { fixtureProducts } from "@/data/account-fixtures";
import { fixtureFreeSession, fixtureSession } from "@/data/fixtures";
import type { SessionState } from "@/features/auth/session-context";
import { PaywallView } from "@/features/billing/paywall-view";

import { RootStack } from "../root-stack";
import { startRoute } from "../start-route";
import { needsYouBadge, visibleTabs } from "../tabs";

describe("app start", () => {
  it("Should open the paywall at each launch of a Free account (UT-042)", () => {
    expect(startRoute({ status: "signed_in", session: fixtureFreeSession })).toBe("/paywall");
    expect(startRoute({ status: "signed_in", session: fixtureFreeSession, restored: true })).toBe(
      "/paywall"
    );
  });

  it("Should let a Free account open Account without a purchase (UT-042)", async () => {
    const onAccount = jest.fn();
    const onSubscribe = jest.fn();
    await render(
      <PaywallView
        state={{
          view: "plans",
          plans: { status: "ready", products: fixtureProducts },
          busy: null,
          notice: null,
        }}
        onSubscribe={onSubscribe}
        onRestore={jest.fn()}
        onReloadPlans={jest.fn()}
        onCheckAgain={jest.fn()}
        onSeePlans={jest.fn()}
        onContinue={jest.fn()}
        onAccount={onAccount}
        onSupport={jest.fn()}
      />
    );
    await fireEvent.press(screen.getByRole("button", { name: "Account" }));
    expect(onAccount).toHaveBeenCalledTimes(1);
    expect(onSubscribe).not.toHaveBeenCalled();
  });

  it("Should route the other session states", () => {
    expect(startRoute({ status: "loading" })).toBeNull();
    expect(startRoute({ status: "signed_out" })).toBe("/sign-in");
    expect(startRoute({ status: "signed_in", session: fixtureSession })).toBe("/computers");
  });
});

/** The real guards of the app, with screens that draw nothing. `index` does not redirect here. */
async function renderGuards(first: SessionState, initialUrl: string) {
  let state = first;
  const listeners = new Set<() => void>();
  const subscribe = (listener: () => void) => {
    listeners.add(listener);
    return () => listeners.delete(listener);
  };
  function Layout() {
    const current = useSyncExternalStore(subscribe, () => state);
    const appOpen = current.status === "signed_in" && current.session.plan === "pro";
    return <RootStack state={current} appOpen={appOpen} />;
  }
  const empty = () => null;
  const index = jest.fn(empty);
  const app = await renderRouter(
    {
      _layout: Layout,
      index,
      "sign-in": empty,
      paywall: empty,
      language: empty,
      "(tabs)/_layout": () => <Slot />,
      "(tabs)/computers": empty,
      "allow-notifications": empty,
      session: empty,
      "session-details": empty,
      "session-changes": empty,
      "new-session": empty,
      "session-runtime": empty,
      "session-actions": empty,
      "session-rename": empty,
      "session-later": empty,
      "session-labels": empty,
      account: empty,
      "delete-account": empty,
    },
    { initialUrl }
  );
  return {
    app,
    index,
    change: (next: SessionState) =>
      act(async () => {
        state = next;
        for (const listener of listeners) listener();
      }),
  };
}

describe("loss of access to the open screen", () => {
  // `renderRouter` starts the fake timers.
  afterEach(() => jest.useRealTimers());

  const pro: SessionState = { status: "signed_in", session: fixtureSession };
  const free: SessionState = { status: "signed_in", session: fixtureFreeSession };

  // `index` draws nothing, and iOS can keep it on the screen when a sheet closes at the same time.
  it.each<[string, SessionState, string, string | null, SessionState, string]>([
    [
      "a sign-out from the account sheet",
      pro,
      "/computers",
      "/account",
      { status: "signed_out", reason: "user" },
      "/sign-in",
    ],
    [
      "a sign-out from the account sheet above the paywall",
      free,
      "/paywall",
      "/account",
      { status: "signed_out", reason: "user" },
      "/sign-in",
    ],
    [
      "a revocation with a session sheet open",
      pro,
      "/computers",
      "/session-actions",
      { status: "signed_out", reason: "revoked" },
      "/sign-in",
    ],
    [
      "a revocation with no sheet open",
      pro,
      "/computers",
      null,
      { status: "signed_out", reason: "revoked" },
      "/sign-in",
    ],
    [
      "a deletion of the account",
      pro,
      "/computers",
      "/delete-account",
      { status: "signed_out", reason: "deleted" },
      "/sign-in",
    ],
    [
      "the end of the Pro plan with a session sheet open",
      pro,
      "/computers",
      "/session-actions",
      free,
      "/paywall",
    ],
    ["the end of the Pro plan with no sheet open", pro, "/computers", null, free, "/paywall"],
  ])("Should replace the whole stack without index after %s", async (...row) => {
    const [, first, start, open, next, expected] = row;
    const { app, index, change } = await renderGuards(first, start);
    if (open) await act(async () => router.push(open as Href));
    expect(app.getPathname()).toBe(open ?? start);

    await change(next);

    expect(app.getPathname()).toBe(expected);
    expect(router.canGoBack()).toBe(false);
    expect(index).not.toHaveBeenCalled();
  });
});

describe("tab bar", () => {
  it("Should show Needs you only when its feature is on", () => {
    const names = (needsYou: boolean) => visibleTabs({ needsYou }, "en").map(tab => tab.name);
    expect(names(false)).toEqual(["sessions", "computers", "settings"]);
    expect(names(true)).toEqual(["sessions", "needs-you", "computers", "settings"]);
  });

  it("Should hide the badge at 0 and limit it to 99+", () => {
    expect([0, 1, 99, 100].map(needsYouBadge)).toEqual([undefined, "1", "99", "99+"]);
  });
});
