import { describe, expect, it } from "vitest";
import {
  BLOG_TITLE_SIZES,
  DOCS_TITLE_SIZES,
  formatBlogDate,
  formatOGFooterUrl,
  OG_CACHE_CONTROL,
  OG_RESPONSE_HEADERS,
  PAGE_TITLE_SIZES,
  titleFontSize,
  truncate,
  truncatePath,
} from "../tokens";

describe("OG token helpers", () => {
  it("keeps truncated strings within the requested max length", () => {
    expect(truncate("abcdefghij", 8)).toBe("abcde...");
    expect(truncate("short", 8)).toBe("short");
  });

  it("handles very small max lengths without overflowing the limit", () => {
    expect(truncate("abcdef", 3)).toBe("...");
    expect(truncate("abcdef", 2)).toBe("..");
    expect(truncate("abcdef", 1)).toBe(".");
    expect(truncate("abcdef", 0)).toBe("");
  });

  it("exposes shared Cache-Control response headers for static OG images", () => {
    expect(OG_CACHE_CONTROL).toBe(
      "public, max-age=86400, s-maxage=604800, stale-while-revalidate=86400"
    );
    expect(OG_RESPONSE_HEADERS).toEqual({
      "Cache-Control": OG_CACHE_CONTROL,
    });
  });

  it("scales OG heading font sizes down cleanly for medium and long titles", () => {
    expect(titleFontSize("Introducing CompozyOS", BLOG_TITLE_SIZES)).toBe("76px");
    expect(titleFontSize("A".repeat(55), BLOG_TITLE_SIZES)).toBe("56px");
    expect(titleFontSize("A".repeat(96), BLOG_TITLE_SIZES)).toBe("46px");

    expect(titleFontSize("Sessions", DOCS_TITLE_SIZES)).toBe("72px");
    expect(titleFontSize("A".repeat(54), DOCS_TITLE_SIZES)).toBe("56px");
    expect(titleFontSize("A".repeat(80), DOCS_TITLE_SIZES)).toBe("46px");

    expect(titleFontSize("Pricing", PAGE_TITLE_SIZES)).toBe("72px");
    expect(titleFontSize("A".repeat(48), PAGE_TITLE_SIZES)).toBe("56px");
    expect(titleFontSize("A".repeat(75), PAGE_TITLE_SIZES)).toBe("46px");
  });

  it("middle-truncates long slash paths while preserving the leaf segment", () => {
    expect(truncatePath("docs/sessions/lifecycle", 44)).toBe("docs/sessions/lifecycle");
    expect(truncatePath("pt-BR/docs/sessions", 32)).toBe("pt-BR/docs/sessions");

    const cliPath = truncatePath("pt-BR/docs/cli/agent/instance/skill-auto-approve/off", 32);
    expect(cliPath).toBe("pt-BR/.../skill-auto-approve/off");
    expect(cliPath.length).toBeLessThanOrEqual(32);

    const longLeaf = truncatePath("pt-BR/docs/extensions/transcript-components-vocabulary", 38);
    expect(longLeaf).toBe(".../transcript-components-vocabulary");
    expect(longLeaf.length).toBeLessThanOrEqual(38);

    const clippedLeaf = truncatePath("pt-BR/docs/extensions/transcript-components-vocabulary", 32);
    expect(clippedLeaf.length).toBeLessThanOrEqual(32);
    expect(clippedLeaf.endsWith("...")).toBe(true);

    expect(truncatePath("docs/a/b", 3)).toBe("...");
    expect(truncatePath("docs/a/b", 0)).toBe("");
    expect(truncatePath(undefined, 32)).toBe("");
  });

  it("formats localized OG footer URLs without duplicating locale prefixes", () => {
    expect(formatOGFooterUrl("/pricing/", "en")).toBe("compozy.com/pricing/");
    expect(formatOGFooterUrl("/pricing/", "pt-BR")).toBe("compozy.com/pt-BR/pricing/");
    expect(formatOGFooterUrl("/pt-BR/pricing/", "pt-BR")).toBe("compozy.com/pt-BR/pricing/");
    expect(formatOGFooterUrl("/en/pricing/", "en")).toBe("compozy.com/pricing/");
    expect(formatOGFooterUrl("/", "en")).toBe("compozy.com");
    expect(formatOGFooterUrl("/", "pt-BR")).toBe("compozy.com/pt-BR/");

    const longUrl = formatOGFooterUrl(
      "/marketplace/unreal-engine-skills-for-claude-code-and-codex/",
      "pt-BR",
      44
    );
    expect(longUrl.length).toBeLessThanOrEqual(44);
  });

  it("formats valid blog dates in UTC and ignores empty or invalid values", () => {
    expect(formatBlogDate("2026-04-29", "en")).toBe("APR 29, 2026");
    expect(formatBlogDate("2026-04-29", "pt-BR")).toContain("2026");
    expect(formatBlogDate(undefined)).toBe("");
    expect(formatBlogDate("not-a-date")).toBe("");
  });
});
