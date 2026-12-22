import { fireEvent, render, screen } from "@testing-library/react-native";

import { fixtureProducts } from "@/data/account-fixtures";
import { fixtureFreeSession, fixtureSession } from "@/data/fixtures";
import { PaywallView } from "@/features/billing/paywall-view";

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
