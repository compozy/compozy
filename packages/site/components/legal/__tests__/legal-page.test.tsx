import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import type { AnchorHTMLAttributes, ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { LocaleProvider } from "@compozy/i18n/react";
import { abuseReport } from "@/components/legal/abuse-content";
import { legalDocuments } from "@/components/legal/legal-content";
import { LegalPage } from "@/components/legal/legal-page";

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

describe("LegalPage", () => {
  it("keeps the abuse report and terms fragment linked in Portuguese", () => {
    render(
      <LocaleProvider locale="pt-BR">
        <LegalPage docId="abuse" locale="pt-BR" />
      </LocaleProvider>
    );
    expect(
      screen.getByRole("heading", { level: 1, name: "Denunciar abuso em rota hospedada" })
    ).toBeDefined();
    expect(screen.getByRole("link", { name: "Termos de Serviço" }).getAttribute("href")).toBe(
      "/pt-BR/legal/terms#acceptable-use-and-suspension"
    );
    expect(screen.getByRole("link", { name: "abuse@compozy.com" }).getAttribute("href")).toBe(
      "mailto:abuse@compozy.com"
    );
  });
  it("renders Terms of Service with legal tabs, last updated date, and mobile TOC toggle", () => {
    render(<LegalPage docId="terms" />);

    expect(screen.getByRole("heading", { level: 1, name: "Terms of Service" })).toBeDefined();
    expect(screen.getByText("Last updated: December 25, 2026")).toBeDefined();
    expect(screen.queryByText("Draft for legal review")).toBeNull();

    const docNav = screen.getByRole("navigation", { name: "Legal documents" });
    expect(within(docNav).getByRole("link", { name: "Terms" }).getAttribute("aria-current")).toBe(
      "page"
    );
    expect(within(docNav).getByRole("link", { name: "Privacy" }).getAttribute("href")).toBe(
      "/legal/privacy"
    );
    expect(within(docNav).getByRole("link", { name: "Refunds" }).getAttribute("href")).toBe(
      "/legal/refunds"
    );

    const tocButton = screen.getByRole("button", { name: /On this page/ });
    expect(tocButton.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(tocButton);
    expect(tocButton.getAttribute("aria-expanded")).toBe("true");
  });

  it("renders Privacy Policy with all 11 sub-processors and the hosted-route encryption note", () => {
    render(<LegalPage docId="privacy" />);

    expect(screen.getByRole("heading", { level: 1, name: "Privacy Policy" })).toBeDefined();
    const table = screen.getByRole("table");
    for (const processor of [
      "Cloudflare",
      "Neon",
      "Stripe",
      "RevenueCat",
      "Resend",
      "Apple",
      "Google",
      "GitHub",
      "Vercel",
      "Sentry",
      "Better Stack",
    ]) {
      expect(within(table).getByText(processor)).toBeDefined();
    }
    expect(within(table).getAllByRole("row")).toHaveLength(12);
    expect(screen.getByText(/encrypted end to end/)).toBeDefined();
    expect(screen.getByText(/analytics scripts are never loaded/)).toBeDefined();
  });

  it.each(["en", "pt-BR"] as const)(
    "distinguishes public site measurements from cloud sign-in in %s",
    locale => {
      const { rerender } = render(
        <LocaleProvider locale={locale}>
          <LegalPage docId="privacy" locale={locale} />
        </LocaleProvider>
      );
      expect(screen.getByRole("link", { name: "Vercel Web Analytics" }).getAttribute("href")).toBe(
        "https://vercel.com/docs/analytics/privacy-policy"
      );
      expect(screen.getByRole("link", { name: "Speed Insights" }).getAttribute("href")).toBe(
        "https://vercel.com/docs/speed-insights/privacy-policy"
      );
      expect(within(screen.getByRole("table")).getByText("Vercel")).toBeDefined();

      rerender(
        <LocaleProvider locale={locale}>
          <LegalPage docId="terms" locale={locale} />
        </LocaleProvider>
      );
      const terms = screen.getByRole("region", {
        name: locale === "en" ? /liability/i : /responsabilidade/i,
      });
      expect(terms.textContent).toContain("offline");
      expect(terms.textContent).not.toContain("status.compozy.com");
    }
  );

  it("offers a hosted-route abuse reporting link from acceptable use in the Terms", () => {
    const { rerender } = render(<LegalPage docId="terms" />);

    const acceptableUse = screen.getByRole("region", { name: "Acceptable use and suspension" });
    const reportLink = within(acceptableUse).getByRole("link", {
      name: "Report hosted-route abuse",
    });
    expect(reportLink.getAttribute("href")).toBe("/abuse");

    rerender(<LegalPage docId="abuse" />);
    expect(screen.getByRole("link", { name: "abuse@compozy.com" }).getAttribute("href")).toBe(
      "mailto:abuse@compozy.com"
    );
  });

  it("renders Refund Policy with the 14-day refund window and account-deletion rules", () => {
    const { unmount } = render(<LegalPage docId="refunds" />);

    expect(screen.getByRole("heading", { level: 1, name: "Refund Policy" })).toBeDefined();
    expect(screen.getByText(/full refund on request within 14 days/)).toBeDefined();
    expect(screen.getByText(/An active Pro subscription never blocks you/)).toBeDefined();
    expect(
      screen.getByRole("link", { name: "reportaproblem.apple.com" }).getAttribute("href")
    ).toBe("https://reportaproblem.apple.com");
    unmount();

    render(
      <LocaleProvider locale="pt-BR">
        <LegalPage docId="refunds" locale="pt-BR" />
      </LocaleProvider>
    );
    expect(
      screen.getByRole("link", { name: "reportaproblem.apple.com" }).getAttribute("href")
    ).toBe("https://reportaproblem.apple.com");
  });

  it.each(["en", "pt-BR"] as const)(
    "renders a semantic breadcrumb with a Home link and publishes SEO metadata fields in %s",
    locale => {
      render(
        <LocaleProvider locale={locale}>
          <LegalPage docId="privacy" locale={locale} />
        </LocaleProvider>
      );
      const breadcrumb = screen.getByRole("navigation", {
        name: locale === "en" ? "Breadcrumb" : "Caminho da página",
      });
      expect(breadcrumb.querySelector("ol")).not.toBeNull();
      expect(
        within(breadcrumb)
          .getByRole("link", { name: locale === "en" ? "Home" : "Início" })
          .getAttribute("href")
      ).toBe(locale === "en" ? "/" : "/pt-BR/");

      const docs = [...Object.values(legalDocuments(locale)), abuseReport(locale)];
      for (const doc of docs) {
        expect(doc.metaTitle.length).toBeGreaterThanOrEqual(45);
        expect(doc.metaTitle.length).toBeLessThanOrEqual(60);
        expect(doc.metaDescription.length).toBeGreaterThanOrEqual(145);
        expect(doc.metaDescription.length).toBeLessThanOrEqual(160);
      }
    }
  );
});
