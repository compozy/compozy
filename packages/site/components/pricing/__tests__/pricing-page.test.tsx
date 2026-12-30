import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import type { AnchorHTMLAttributes, ReactNode } from "react";
import { renderToString } from "react-dom/server";
import { afterEach, describe, expect, it, vi } from "vitest";

import { LocaleProvider } from "@compozy/i18n/react";
import { pricingFaq } from "@/components/pricing/pricing-data";
import { PricingPageContent } from "@/components/pricing/pricing-page";

vi.mock("next/link", () => ({
  default: ({
    href,
    children,
    ...props
  }: { href: string; children: ReactNode } & Omit<
    AnchorHTMLAttributes<HTMLAnchorElement>,
    "href"
  >) => (
    <a href={href} {...props}>
      {children}
    </a>
  ),
}));

afterEach(() => cleanup());

describe("PricingPageContent", () => {
  it("localizes the prices and keeps the upgrade interval and download destination", () => {
    render(
      <LocaleProvider locale="pt-BR">
        <PricingPageContent />
      </LocaleProvider>
    );
    expect(screen.getByText("US$ 6,67")).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Mensal" }));
    expect(screen.getByText("US$ 9,99")).toBeDefined();
    for (const link of screen.getAllByRole("link", { name: "Assinar o Pro" })) {
      expect(link.getAttribute("href")).toBe(
        "https://cloud.compozy.com/billing/upgrade?interval=month"
      );
    }
    for (const link of screen.getAllByRole("link", { name: "Baixar" })) {
      expect(link.getAttribute("href")).toBe("/pt-BR/download");
    }
  });
  it("defaults to annual billing, shows the tax note, and links Get Pro to cloud upgrade", () => {
    render(<PricingPageContent />);

    expect(screen.getByRole("button", { name: /Annual/ }).getAttribute("aria-pressed")).toBe(
      "true"
    );
    expect(screen.getByText("Save 33%")).toBeDefined();
    expect(screen.getByText("USD 6.67")).toBeDefined();
    expect(screen.getByText("/month, billed yearly")).toBeDefined();
    expect(screen.getByText("USD 79.99/year")).toBeDefined();
    expect(
      screen.getByText("Prices in USD. Plus applicable taxes, calculated at checkout.")
    ).toBeDefined();

    const getProLinks = screen.getAllByRole("link", { name: "Get Pro" });
    expect(getProLinks.length).toBeGreaterThan(0);
    for (const link of getProLinks) {
      expect(link.getAttribute("href")).toBe(
        "https://cloud.compozy.com/billing/upgrade?interval=year"
      );
    }

    const downloadLinks = screen.getAllByRole("link", { name: "Download" });
    for (const link of downloadLinks) {
      expect(link.getAttribute("href")).toBe("/download");
    }
  });

  it("switches to monthly billing and updates the Pro price and checkout interval", () => {
    render(<PricingPageContent />);

    fireEvent.click(screen.getByRole("button", { name: "Monthly" }));

    expect(screen.getByRole("button", { name: "Monthly" }).getAttribute("aria-pressed")).toBe(
      "true"
    );
    expect(screen.getByText("USD 9.99")).toBeDefined();
    expect(screen.getByText("/month")).toBeDefined();

    for (const link of screen.getAllByRole("link", { name: "Get Pro" })) {
      expect(link.getAttribute("href")).toBe(
        "https://cloud.compozy.com/billing/upgrade?interval=month"
      );
    }
  });

  it("renders the Free vs Pro comparison and expands FAQ answers with docs and refund links", () => {
    render(<PricingPageContent />);

    const comparison = document.getElementById("comparison");
    expect(comparison).not.toBeNull();
    const table = within(comparison as HTMLElement).getByRole("table");
    expect(within(table).getByRole("columnheader", { name: "Free" })).toBeDefined();
    expect(within(table).getByRole("columnheader", { name: "Pro" })).toBeDefined();
    expect(
      within(table)
        .getByRole("link", { name: "Hosted route from any network" })
        .getAttribute("href")
    ).toBe("/docs/computers");
    expect(
      within(table).getByRole("link", { name: "Billing and refunds" }).getAttribute("href")
    ).toBe("/docs/account/billing");

    fireEvent.click(screen.getByText("Why does CompozyOS ask me to sign in?"));
    expect(
      screen.getByRole("link", { name: /Why CompozyOS asks you to sign in/ }).getAttribute("href")
    ).toBe("/docs/account/sign-in");

    fireEvent.click(screen.getByText("What is the refund policy?"));
    expect(screen.getByRole("link", { name: /Read the refund policy/ }).getAttribute("href")).toBe(
      "/legal/refunds"
    );
  });

  it.each(["en", "pt-BR"] as const)(
    "serves every %s FAQ answer, link, and monthly price in the HTML",
    locale => {
      const page = document.createElement("div");
      page.innerHTML = renderToString(
        <LocaleProvider locale={locale}>
          <PricingPageContent />
        </LocaleProvider>
      );
      expect(page.textContent).toContain(locale === "en" ? "USD 9.99/month" : "US$ 9,99/mês");
      for (const item of pricingFaq(locale)) {
        const entry = page.querySelector<HTMLElement>(`#faq-${item.id}`);
        if (!entry) throw new Error(`The page has no #faq-${item.id}`);
        for (const text of [item.question, ...item.answer])
          expect(entry.textContent).toContain(text);
        if (item.link) {
          expect(within(entry).getByText(item.link.label).closest("a")).not.toBeNull();
        }
      }
    }
  );
});
