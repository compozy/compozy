import type { Locale } from "@compozy/i18n";
import { LocaleProvider } from "@compozy/i18n/react";
import { render } from "@testing-library/react";
import { renderToString } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { AntigravityLogo } from "../antigravity";
import { ClaudeLogo } from "../claude";
import { CopilotLogo } from "../copilot";
import { CursorLogo } from "../cursor";
import { GeminiLogo } from "../gemini";
import { GithubLogo } from "../github";
import { GoogleLogo } from "../google";
import { LinearLogo } from "../linear";
import { OpenAILogo } from "../openai";
import { PiLogo } from "../pi";
import { SlackLogo } from "../slack";

function getIds(container: HTMLElement, selector: string) {
  return Array.from(container.querySelectorAll<SVGElement>(selector), element => element.id);
}

describe("localized logo titles", () => {
  it("renders SVG titles in the route locale for each server render", () => {
    const logos = (
      <>
        <GithubLogo />
        <GithubLogo variant="wordmark" />
        <GithubLogo variant="lockup" />
        <LinearLogo />
        <LinearLogo variant="icon" />
        <LinearLogo variant="wordmark" />
        <CursorLogo />
        <PiLogo />
        <SlackLogo />
      </>
    );
    function titles(locale: Locale) {
      const markup = renderToString(<LocaleProvider locale={locale}>{logos}</LocaleProvider>);
      const page = new DOMParser().parseFromString(markup, "text/html");
      return Array.from(page.querySelectorAll("svg > title"), title => title.textContent);
    }

    expect(titles("pt-BR")).toEqual([
      "GitHub Invertocat",
      "Nome do GitHub",
      "Símbolo e nome do GitHub",
      "Logotipo do Linear",
      "Ícone do Linear",
      "Nome do Linear",
      "Logotipo do Cursor",
      "Logotipo do Pi",
      "Logotipo do Slack",
    ]);
    expect(titles("en")).toEqual([
      "GitHub Invertocat",
      "GitHub Wordmark",
      "GitHub Lockup",
      "Linear Logo",
      "Linear Icon",
      "Linear Wordmark",
      "Cursor Logo",
      "Pi Logo",
      "Slack Logo",
    ]);
  });
});

describe("AntigravityLogo", () => {
  it("preserves the official registry geometry with theme-aware ink", () => {
    const { container } = render(<AntigravityLogo className="size-6" />);

    const svg = container.querySelector("svg");
    expect(svg?.getAttribute("viewBox")).toBe("0 0 16 16");
    expect(svg?.getAttribute("class")).toContain("size-6");
    expect(svg?.querySelector("title")).toHaveTextContent("Antigravity");
    expect(svg?.querySelector("path")?.getAttribute("fill")).toBe("currentColor");
  });
});

describe("CopilotLogo", () => {
  it("renders the registry mark with theme-aware ink", () => {
    const { container } = render(<CopilotLogo className="size-6" />);

    const svg = container.querySelector("svg");
    expect(svg?.getAttribute("viewBox")).toBe("0 0 16 16");
    expect(svg?.getAttribute("class")).toContain("size-6");
    expect(svg?.querySelector("title")).toHaveTextContent("GitHub Copilot");
    const paths = Array.from(svg?.querySelectorAll("path") ?? []);
    expect(paths).toHaveLength(3);
    expect(paths.every(path => path.getAttribute("fill") === "currentColor")).toBe(true);
  });
});

describe("ClaudeLogo", () => {
  it("applies the provided className", () => {
    const { container } = render(<ClaudeLogo className="size-6" />);

    expect(container.querySelector("svg")?.getAttribute("class")).toContain("size-6");
  });
});

describe("GeminiLogo", () => {
  it("namespaces SVG defs per render", () => {
    const { container } = render(
      <>
        <GeminiLogo />
        <GeminiLogo />
      </>
    );

    const ids = getIds(container, "mask[id], filter[id]");
    const maskRefs = Array.from(container.querySelectorAll<SVGGElement>("g[mask]"), element =>
      element.getAttribute("mask")
    );

    expect(ids.length).toBeGreaterThan(0);
    expect(new Set(ids).size).toBe(ids.length);
    expect(new Set(maskRefs).size).toBe(maskRefs.length);
  });
});

describe("GithubLogo", () => {
  it("serializes every variant with hydration-stable SVG paths", () => {
    for (const variant of ["invertocat", "wordmark", "lockup"] as const) {
      const markup = renderToString(<GithubLogo variant={variant} />);
      const paths = Array.from(markup.matchAll(/\sd="([^"]+)"/g), match => match[1]);

      expect(paths.length, variant).toBeGreaterThan(0);
      for (const path of paths) expect(path, variant).not.toMatch(/[\n\r\t]|\s{2,}/);
    }
  });
});

describe("GoogleLogo", () => {
  it("renders the four-color brand mark with hydration-stable paths and forwarded props", () => {
    const { container } = render(
      <GoogleLogo aria-hidden="true" className="size-4" data-testid="google-logo" />
    );

    const svg = container.querySelector("svg");
    expect(svg?.getAttribute("viewBox")).toBe("0 0 24 24");
    expect(svg?.getAttribute("class")).toContain("size-4");
    expect(svg).toHaveAttribute("aria-hidden", "true");
    expect(svg).toHaveAttribute("data-testid", "google-logo");
    expect(svg?.querySelector("title")).toHaveTextContent("Google");

    const fills = Array.from(svg?.querySelectorAll("path") ?? [], path =>
      path.getAttribute("fill")
    );
    expect(fills).toEqual(["#4285F4", "#34A853", "#FBBC05", "#EA4335"]);

    const markup = renderToString(<GoogleLogo />);
    const paths = Array.from(markup.matchAll(/\sd="([^"]+)"/g), match => match[1]);
    expect(paths).toHaveLength(4);
    for (const path of paths) expect(path).not.toMatch(/[\n\r\t]|\s{2,}/);
  });
});

describe("LinearLogo", () => {
  it("forwards decorative SVG props to every variant", () => {
    for (const variant of ["icon", "logo", "wordmark"] as const) {
      const { container, unmount } = render(
        <LinearLogo variant={variant} aria-hidden="true" data-testid={`linear-${variant}`} />
      );

      const svg = container.querySelector("svg");
      expect(svg).toHaveAttribute("aria-hidden", "true");
      expect(svg).toHaveAttribute("data-testid", `linear-${variant}`);
      unmount();
    }
  });

  it("namespaces icon defs per render", () => {
    const { container } = render(
      <>
        <LinearLogo variant="icon" />
        <LinearLogo variant="icon" />
      </>
    );

    const ids = getIds(container, "linearGradient[id], radialGradient[id], filter[id]");

    expect(ids.length).toBeGreaterThan(0);
    expect(new Set(ids).size).toBe(ids.length);
  });
});

describe("OpenAILogo", () => {
  it("forwards decorative SVG props to every variant", () => {
    for (const variant of ["icon", "wordmark"] as const) {
      const { container, unmount } = render(
        <OpenAILogo variant={variant} aria-hidden="true" data-testid={`openai-${variant}`} />
      );

      const svg = container.querySelector("svg");
      expect(svg).toHaveAttribute("aria-hidden", "true");
      expect(svg).toHaveAttribute("data-testid", `openai-${variant}`);
      unmount();
    }
  });
});
