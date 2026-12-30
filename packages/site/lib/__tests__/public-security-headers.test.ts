import { AsyncLocalStorage } from "node:async_hooks";
import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";
import { absoluteUrl } from "../site-config";

let headersOf: (path: string) => Promise<Headers>;

function cspDirectives(value: string): Map<string, string[]> {
  return new Map(
    value
      .split(";")
      .map(part => part.trim())
      .filter(Boolean)
      .map(part => {
        const [directive, ...tokens] = part.split(/\s+/);
        return [directive ?? "", tokens];
      })
  );
}

describe("public security headers", () => {
  beforeAll(async () => {
    // Next.js reads this global when the routing helper loads.
    vi.stubGlobal("AsyncLocalStorage", AsyncLocalStorage);
    const { unstable_getResponseFromNextConfig } = await import("next/experimental/testing/server");
    const { default: nextConfig } = await import("../../next.config.mjs");
    headersOf = async path =>
      (await unstable_getResponseFromNextConfig({ url: absoluteUrl(path), nextConfig })).headers;
  });

  afterAll(() => {
    vi.unstubAllGlobals();
  });

  it.each(["/", "/docs/api/sessions/", "/pt-BR/changelog/v0.8.17", "/install.sh"])(
    "sends the strict policy with %s",
    async path => {
      const headers = await headersOf(path);
      const csp = cspDirectives(headers.get("Content-Security-Policy") ?? "");
      expect(csp.get("default-src")).toEqual(["'self'"]);
      expect(csp.get("base-uri")).toEqual(["'self'"]);
      expect(csp.get("object-src")).toEqual(["'none'"]);
      expect(csp.get("frame-ancestors")).toEqual(["'none'"]);
      expect(csp.get("form-action")).toEqual(["'self'"]);
      expect(csp.get("font-src")).toEqual(["'self'"]);
      expect(csp.get("connect-src")).toEqual(["'self'"]);
      expect(csp.get("img-src")).toEqual([
        "'self'",
        "data:",
        "blob:",
        // Marketplace icons, blog authors and release contributors.
        "https://raw.githubusercontent.com",
        "https://github.com",
        "https://avatars.githubusercontent.com",
      ]);
      expect(csp.get("media-src")).toEqual(["'self'", "data:"]);
      expect(csp.get("script-src")).toEqual(["'self'", "'unsafe-inline'"]);
      expect(csp.get("style-src")).toEqual(["'self'", "'unsafe-inline'"]);

      expect(headers.get("Strict-Transport-Security")).toBe("max-age=63072000");
      expect(headers.get("Content-Language")).toBe(path.startsWith("/pt-BR/") ? "pt-BR" : "en");
      expect(headers.get("X-Robots-Tag")).toBe(path === "/install.sh" ? "noindex" : null);
      expect(headers.get("Referrer-Policy")).toBe("strict-origin-when-cross-origin");
      expect(headers.get("X-Content-Type-Options")).toBe("nosniff");
      expect(headers.get("X-Frame-Options")).toBe("DENY");
      expect(headers.get("Permissions-Policy")).toBe(
        "camera=(), microphone=(), geolocation=(), payment=(), usb=()"
      );
    }
  );

  it.each(["/api/search", "/api/changelog-search", "/api/github-stars"])(
    "blocks indexing of internal API route %s",
    async path => {
      const headers = await headersOf(path);
      expect(headers.get("X-Robots-Tag")).toBe("noindex, nofollow");
      expect(headers.get("Strict-Transport-Security")).toBe("max-age=63072000");
    }
  );
});
