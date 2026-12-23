import { fireEvent, render, screen } from "@testing-library/react-native";

import type { AccountOverview } from "@/data/account";
import { fixtureLocalizedProducts, fixtureOverviews } from "@/data/account-fixtures";
import { fixtureSession } from "@/data/fixtures";
import { AccountCard } from "@/features/account/account-card";

import { renewalTerms } from "../paywall-state";
import { presentSubscription } from "../subscription-model";
import { SubscriptionSection } from "../subscription-section";

async function renderSection(overview: AccountOverview) {
  const onManage = jest.fn();
  await render(
    <SubscriptionSection
      state={{ status: "ready", overview }}
      onManage={onManage}
      onRestore={jest.fn()}
      onRetry={jest.fn()}
    />
  );
  return onManage;
}

describe("subscription section", () => {
  it.each([
    ["apple", "https://apps.apple.com/account/subscriptions"],
    ["googlePlay", "https://play.google.com/store/account/subscriptions"],
  ] as const)("Should open the store page for a %s subscription (UT-045)", async (key, url) => {
    const onManage = await renderSection(fixtureOverviews[key]);
    await fireEvent.press(screen.getByRole("button", { name: "Manage subscription" }));
    expect(onManage).toHaveBeenCalledWith(url);
    expect(screen.queryByText(/on compozy.com/)).toBeNull();
  });

  it("Should show text with no link for a compozy.com subscription (UT-045)", async () => {
    await renderSection(fixtureOverviews.stripe);
    expect(screen.getByText("Manage this subscription on compozy.com")).toBeOnTheScreen();
    expect(screen.queryByRole("link")).toBeNull();
    expect(screen.queryByRole("button", { name: /manage/i })).toBeNull();
  });

  it("Should report a failed payment", async () => {
    await renderSection(fixtureOverviews.stripePaymentIssue);
    expect(
      screen.getByRole("alert", { name: /last payment on compozy.com failed/i })
    ).toBeVisible();
    expect(screen.queryByText(/Renews/)).toBeNull();
  });

  it("Should show no way to manage complimentary Pro", async () => {
    await renderSection(fixtureOverviews.complimentary);
    expect(screen.getByText("Complimentary")).toBeOnTheScreen();
    expect(screen.queryByText(/manage/i)).toBeNull();
  });
});

describe("plan in the account card", () => {
  const renderCard = (overview: AccountOverview) =>
    render(
      <AccountCard
        session={fixtureSession}
        overview={{ status: "ready", overview }}
        onPress={jest.fn()}
      />
    );

  it.each([
    ["apple", /^Renews .*2027$/],
    ["appleCanceled", /^Ends .*2027$/],
    ["complimentary", /^Ends .*2027$/],
  ] as const)("Should show the period of the %s subscription", async (key, period) => {
    await renderCard(fixtureOverviews[key]);
    expect(screen.getByText("Compozy Pro")).toBeOnTheScreen();
    expect(screen.getByText(period)).toBeOnTheScreen();
  });

  it("Should not promise a renewal after a failed payment", async () => {
    await renderCard(fixtureOverviews.stripePaymentIssue);
    expect(screen.getByText("Compozy Pro")).toBeOnTheScreen();
    expect(screen.queryByText(/Renews|Ends/)).toBeNull();
  });

  it("Should write the period as a Portuguese sentence with a Portuguese date", () => {
    const { apple, appleCanceled } = fixtureOverviews;
    expect(presentSubscription(apple, "pt-BR").period).toMatch(/^Renova em \d+ de .* de 2027$/);
    expect(presentSubscription(appleCanceled, "pt-BR").period).toMatch(
      /^Termina em \d+ de .* de 2027$/
    );
  });
});

describe("renewal terms", () => {
  it.each([
    ["ios", "pelo menos 24 horas antes do fim do período"],
    ["android", "Google Play → Pagamentos e assinaturas"],
  ])("Should keep the store price and how to cancel in Portuguese on %s", (platform, cancel) => {
    for (const product of fixtureLocalizedProducts) {
      const terms = renewalTerms(product, platform, "pt-BR");
      const unit = product.period === "annual" ? "ano" : "mês";
      expect(terms).toContain(`${product.priceText} por ${unit}.`);
      expect(terms).toContain("renovada automaticamente até você cancelar");
      expect(terms).toContain(cancel);
    }
  });
});
