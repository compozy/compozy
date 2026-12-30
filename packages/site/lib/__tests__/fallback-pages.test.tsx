import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import ErrorPage from "@/app/[locale]/error";
import { generateMetadata as generateMissingMetadata } from "@/app/[locale]/[...missing]/page";
import NotFound from "@/app/[locale]/not-found";

vi.mock("next/navigation", () => ({
  notFound: vi.fn(),
  usePathname: () => "/missing",
}));

vi.mock("@/components/site/github-stars-api", () => ({
  loadGithubStars: vi.fn().mockResolvedValue(null),
}));

vi.mock("next/link", () => ({
  default: ({
    href,
    children,
    className,
  }: {
    href: string;
    children: React.ReactNode;
    className?: string;
  }) => (
    <a href={href} className={className}>
      {children}
    </a>
  ),
}));

describe("fallback pages", () => {
  it("routes missing pages back to home, docs, download, and marketplace", () => {
    render(<NotFound />);

    expect(screen.getByRole("heading", { level: 1, name: "This page is not here." })).toBeDefined();
    expect(screen.getByRole("link", { name: "Back to home" }).getAttribute("href")).toBe("/");
    expect(screen.getByRole("link", { name: "Read the docs" }).getAttribute("href")).toBe("/docs");

    const recovery = screen.getByRole("navigation", { name: "Other pages" });
    expect(within(recovery).getByRole("link", { name: "Download" }).getAttribute("href")).toBe(
      "/download"
    );
    expect(within(recovery).getByRole("link", { name: "Marketplace" }).getAttribute("href")).toBe(
      "/marketplace"
    );
  });

  it("lets operators retry recoverable render failures without exposing raw errors", () => {
    const retry = vi.fn();
    const error = new Error("postgres://user:password@example.invalid") as Error & {
      digest?: string;
    };
    error.digest = "digest-123";

    render(<ErrorPage error={error} retry={retry} />);

    expect(screen.getByText("Page error")).toBeDefined();
    expect(screen.getByRole("heading", { name: "This page didn't load." })).toBeDefined();
    expect(screen.getByText(/send the code below and the page address/)).toBeDefined();
    expect(screen.getByText("Error code digest-123")).toBeDefined();
    expect(screen.queryByText(/postgres:\/\/user:password/)).toBeNull();

    const recovery = screen.getByRole("navigation", { name: "Other pages" });
    expect(within(recovery).getByRole("link", { name: "Read the docs" }).getAttribute("href")).toBe(
      "/docs"
    );
    expect(within(recovery).getByRole("link", { name: "Download" }).getAttribute("href")).toBe(
      "/download"
    );
    expect(within(recovery).getByRole("link", { name: "Marketplace" }).getAttribute("href")).toBe(
      "/marketplace"
    );

    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(retry).toHaveBeenCalledTimes(1);
  });

  it("uses a stable fallback detail when the runtime does not provide a digest", () => {
    render(<ErrorPage error={new Error("render failed")} retry={vi.fn()} />);

    expect(screen.getByText("No error code")).toBeDefined();
    expect(screen.queryByText("render failed")).toBeNull();
  });

  it("marks missing routes noindex without inheriting homepage alternates", async () => {
    const enMeta = await generateMissingMetadata({
      params: Promise.resolve({ locale: "en" }),
    });
    expect(enMeta.title).toBe("Page not found");
    expect(enMeta.robots).toEqual({ index: false, follow: true });
    expect(enMeta.alternates).toEqual({});

    const ptMeta = await generateMissingMetadata({
      params: Promise.resolve({ locale: "pt-BR" }),
    });
    expect(ptMeta.title).toBe("Página não encontrada");
    expect(ptMeta.robots).toEqual({ index: false, follow: true });
    expect(ptMeta.alternates).toEqual({});

    const unknownMeta = await generateMissingMetadata({
      params: Promise.resolve({ locale: "unknown" }),
    });
    expect(unknownMeta.title).toBe("Page not found");
    expect(unknownMeta.robots).toEqual({ index: false, follow: true });
    expect(unknownMeta.alternates).toEqual({});
  });
});
